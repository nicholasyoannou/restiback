package platform

import (
	"encoding/xml"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"os/user"
	"path/filepath"
	"strings"
	"sync"
	"syscall"
	"time"
	"unicode/utf16"
	"unsafe"

	"git.sr.ht/~jackmordaunt/go-toast/v2"
	"golang.org/x/sys/windows"
	"golang.org/x/sys/windows/registry"
)

// SSHBinary is Windows' own OpenSSH client.
func SSHBinary() string {
	return filepath.Join(os.Getenv("SystemRoot"), "System32", "OpenSSH", "ssh.exe")
}

// Background runs a command without a window and below normal priority.
func Background(cmd *exec.Cmd) {
	cmd.SysProcAttr = &syscall.SysProcAttr{HideWindow: true, CreationFlags: windows.CREATE_NO_WINDOW | windows.BELOW_NORMAL_PRIORITY_CLASS}
}

// children ends all its processes when this process ends, however that happens.
var children = sync.OnceValues(func() (windows.Handle, error) {
	job, err := windows.CreateJobObject(nil, nil)
	if err != nil {
		return 0, err
	}
	info := windows.JOBOBJECT_EXTENDED_LIMIT_INFORMATION{BasicLimitInformation: windows.JOBOBJECT_BASIC_LIMIT_INFORMATION{LimitFlags: windows.JOB_OBJECT_LIMIT_KILL_ON_JOB_CLOSE}}
	_, err = windows.SetInformationJobObject(job, windows.JobObjectExtendedLimitInformation, uintptr(unsafe.Pointer(&info)), uint32(unsafe.Sizeof(info)))
	return job, err
})

// Start starts a command that must not outlive this process.
func Start(cmd *exec.Cmd) error {
	job, err := children()
	if err != nil {
		return err
	}
	if err := cmd.Start(); err != nil {
		return err
	}
	h, err := windows.OpenProcess(windows.PROCESS_SET_QUOTA|windows.PROCESS_TERMINATE, false, uint32(cmd.Process.Pid))
	if err != nil {
		return nil // already finished
	}
	defer windows.CloseHandle(h)
	windows.AssignProcessToJobObject(job, h) // fails only when it finished in between
	return nil
}

// Detach starts a command that keeps running after this process ends, and returns its process ID.
func Detach(cmd *exec.Cmd) (int, error) {
	cmd.SysProcAttr = &syscall.SysProcAttr{HideWindow: true, CreationFlags: windows.CREATE_NO_WINDOW | windows.CREATE_NEW_PROCESS_GROUP}
	if err := cmd.Start(); err != nil {
		return 0, err
	}
	pid := cmd.Process.Pid
	return pid, cmd.Process.Release()
}

// ProcessRunning reports whether a process exists and runs the given program.
func ProcessRunning(pid int, program string) bool {
	if pid <= 0 {
		return false
	}
	h, err := windows.OpenProcess(windows.PROCESS_QUERY_LIMITED_INFORMATION, false, uint32(pid))
	if err != nil {
		return false
	}
	defer windows.CloseHandle(h)
	var code uint32
	const stillActive = 259
	if windows.GetExitCodeProcess(h, &code) != nil || code != stillActive {
		return false
	}
	buf := make([]uint16, windows.MAX_LONG_PATH)
	n := uint32(len(buf))
	if windows.QueryFullProcessImageName(h, 0, &buf[0], &n) != nil {
		return false
	}
	return strings.EqualFold(filepath.Base(windows.UTF16ToString(buf[:n])), filepath.Base(program))
}

var getSystemPowerStatus = windows.NewLazySystemDLL("kernel32.dll").NewProc("GetSystemPowerStatus")

// OnBattery reports whether the PC is running without mains power.
func OnBattery() bool {
	var s struct {
		ACLine, Battery, Percent, System byte
		Life, FullLife                   uint32
	}
	ok, _, _ := getSystemPowerStatus.Call(uintptr(unsafe.Pointer(&s)))
	return ok != 0 && s.ACLine == 0
}

// DiskSpace returns the free and total bytes of the disk holding a path.
func DiskSpace(path string) (free, total uint64, err error) {
	for {
		if _, err := os.Stat(path); err == nil || filepath.Dir(path) == path {
			break
		}
		path = filepath.Dir(path)
	}
	p, err := windows.UTF16PtrFromString(path)
	if err != nil {
		return 0, 0, err
	}
	err = windows.GetDiskFreeSpaceEx(p, &free, &total, nil)
	return free, total, err
}

// FreeDriveLetters lists unused drive letters, such as "R:".
func FreeDriveLetters() []string {
	used, err := windows.GetLogicalDrives()
	if err != nil {
		return nil
	}
	free := []string{}
	for c := 'D'; c <= 'Z'; c++ {
		if used&(1<<uint(c-'A')) == 0 {
			free = append(free, string(c)+":")
		}
	}
	return free
}

// Protect lets only the current user use a file. OpenSSH refuses private keys that others can read.
// It replaces the whole permission list, because entries added by other programs would otherwise stay.
func Protect(file string) error {
	me, err := windows.GetCurrentProcessToken().GetTokenUser()
	if err != nil {
		return err
	}
	list, err := windows.ACLFromEntries([]windows.EXPLICIT_ACCESS{{
		AccessPermissions: windows.GENERIC_ALL,
		AccessMode:        windows.SET_ACCESS,
		Trustee:           windows.TRUSTEE{TrusteeForm: windows.TRUSTEE_IS_SID, TrusteeType: windows.TRUSTEE_IS_USER, TrusteeValue: windows.TrusteeValueFromSID(me.User.Sid)},
	}}, nil)
	if err != nil {
		return err
	}
	if err := windows.SetNamedSecurityInfo(file, windows.SE_FILE_OBJECT, windows.DACL_SECURITY_INFORMATION|windows.PROTECTED_DACL_SECURITY_INFORMATION, nil, nil, list, nil); err != nil {
		return fmt.Errorf("could not protect %s: %w", file, err)
	}
	return nil
}

// RenameFolder renames a folder. Windows refuses while any file inside is open, which gives ErrInUse.
func RenameFolder(from, to string) error {
	err := os.Rename(from, to)
	if errors.Is(err, windows.ERROR_ACCESS_DENIED) || errors.Is(err, windows.ERROR_SHARING_VIOLATION) {
		return ErrInUse
	}
	return err
}

// ProtectedFolder reports whether a folder belongs to Windows or is a whole user profile or drive.
func ProtectedFolder(path string) bool {
	path = filepath.Clean(path)
	if filepath.Dir(path) == path {
		return true
	}
	if temp := filepath.Clean(os.TempDir()); Inside(path, temp) && !Inside(temp, path) {
		return false // lies inside AppData, but nothing there belongs to a program
	}
	home, _ := os.UserHomeDir()
	for _, p := range []string{os.Getenv("SystemRoot"), os.Getenv("ProgramFiles"), os.Getenv("ProgramFiles(x86)"), os.Getenv("ProgramData"), os.Getenv("APPDATA"), os.Getenv("LOCALAPPDATA")} {
		if p != "" && (Inside(path, p) || Inside(p, path)) {
			return true
		}
	}
	return home != "" && Inside(home, path)
}

// Inside reports whether path is parent or lies within it.
func Inside(path, parent string) bool {
	path, parent = strings.ToLower(filepath.Clean(path)), strings.ToLower(filepath.Clean(parent))
	return path == parent || strings.HasPrefix(path, strings.TrimSuffix(parent, `\`)+`\`)
}

// WinFspInstalled reports whether the driver that cloud drives need is present.
func WinFspInstalled() bool {
	_, err := os.Stat(filepath.Join(os.Getenv("ProgramFiles(x86)"), "WinFsp", "bin"))
	return err == nil
}

// InstallMSI opens an installer and waits for it. Windows asks the user to confirm.
func InstallMSI(file string) error {
	err := exec.Command("msiexec", "/i", file, "/passive", "/norestart").Run()
	var exit *exec.ExitError
	if errors.As(err, &exit) && exit.ExitCode() == 3010 { // done, restart advised
		return nil
	}
	return err
}

// Notify shows a Windows notification.
func Notify(title, body string) error {
	if err := toast.SetAppData(toast.AppData{AppID: "Restiback", GUID: "{6E1C1C39-6D5E-4C0B-9A57-7B0B6A0C52F1}"}); err != nil {
		return err
	}
	safe := func(s string) string { return strings.ReplaceAll(s, "]]>", "]] >") } // the library puts text in CDATA
	n := toast.Notification{AppID: "Restiback", Title: safe(title), Body: safe(body)}
	return n.Push()
}

// ScheduleName is the entry in Windows Task Scheduler.
func scheduleName() string {
	if n := os.Getenv("RESTIBACK_TASK"); n != "" { // used by tests
		return n
	}
	return "Restiback"
}

// Tasks normally run at priority 7, which also gives them low disk priority. Any other program using the disk then
// slows a backup to a crawl: 30 to 150 small files a second instead of over 1000. Restic still gets a low CPU priority.
const taskPriority = "<Priority>6</Priority>"

// Schedule makes Windows run "program tick" every 15 minutes, with no window and no program left running.
func Schedule(program string) error {
	u, err := user.Current()
	if err != nil {
		return err
	}
	esc := func(s string) string {
		var b strings.Builder
		xml.EscapeText(&b, []byte(s))
		return b.String()
	}
	doc := `<?xml version="1.0" encoding="UTF-16"?>
<Task version="1.3" xmlns="http://schemas.microsoft.com/windows/2004/02/mit/task">
  <RegistrationInfo><Description>Runs Restiback backups when they are due.</Description></RegistrationInfo>
  <Triggers><TimeTrigger><Repetition><Interval>PT15M</Interval></Repetition><StartBoundary>` + time.Now().Add(time.Minute).Format("2006-01-02T15:04:05") + `</StartBoundary></TimeTrigger></Triggers>
  <Principals><Principal id="Author"><UserId>` + esc(u.Uid) + `</UserId><LogonType>InteractiveToken</LogonType></Principal></Principals>
  <Settings>
    <MultipleInstancesPolicy>IgnoreNew</MultipleInstancesPolicy>
    <DisallowStartIfOnBatteries>false</DisallowStartIfOnBatteries>
    <StopIfGoingOnBatteries>false</StopIfGoingOnBatteries>
    <StartWhenAvailable>true</StartWhenAvailable>
    <ExecutionTimeLimit>PT0S</ExecutionTimeLimit>
    ` + taskPriority + `
  </Settings>
  <Actions Context="Author"><Exec><Command>` + esc(program) + `</Command><Arguments>tick</Arguments></Exec></Actions>
</Task>`
	file, err := os.CreateTemp("", "restiback-*.xml")
	if err != nil {
		return err
	}
	defer os.Remove(file.Name())
	b := []byte{0xFF, 0xFE}
	for _, c := range utf16.Encode([]rune(doc)) {
		b = append(b, byte(c), byte(c>>8))
	}
	file.Write(b)
	if err := file.Close(); err != nil {
		return err
	}
	return schtasks("/Create", "/TN", scheduleName(), "/XML", file.Name(), "/F")
}

// Unschedule removes the entry made by Schedule.
func Unschedule() error { return schtasks("/Delete", "/TN", scheduleName(), "/F") }

// Scheduled reports whether Schedule is in effect for this program.
func Scheduled(program string) bool {
	cmd := exec.Command("schtasks", "/Query", "/TN", scheduleName(), "/XML")
	Background(cmd)
	out, err := cmd.Output()
	return err == nil && strings.Contains(string(out), "<Command>"+program+"</Command>") && strings.Contains(string(out), taskPriority)
}

func schtasks(args ...string) error {
	cmd := exec.Command("schtasks", args...)
	Background(cmd)
	if out, err := cmd.CombinedOutput(); err != nil {
		return fmt.Errorf("Windows Task Scheduler refused: %s", strings.TrimSpace(string(out)))
	}
	return nil
}

const startupKey = `Software\Microsoft\Windows\CurrentVersion\Run`

// StartsWithWindows reports whether there is a startup entry with this name, for any copy of the program.
func StartsWithWindows(name string) bool {
	k, err := registry.OpenKey(registry.CURRENT_USER, startupKey, registry.QUERY_VALUE)
	if err != nil {
		return false
	}
	defer k.Close()
	_, _, err = k.GetStringValue(name)
	return err == nil
}

// RemoveFromStartup removes that entry.
func RemoveFromStartup(name string) {
	if k, err := registry.OpenKey(registry.CURRENT_USER, startupKey, registry.SET_VALUE); err == nil {
		k.DeleteValue(name)
		k.Close()
	}
}

// StopOthers ends every other running copy of this program and waits until they are gone.
func StopOthers() error {
	self, err := os.Executable()
	if err != nil {
		return err
	}
	list, err := windows.CreateToolhelp32Snapshot(windows.TH32CS_SNAPPROCESS, 0)
	if err != nil {
		return err
	}
	defer windows.CloseHandle(list)
	e := windows.ProcessEntry32{Size: uint32(unsafe.Sizeof(windows.ProcessEntry32{}))}
	for err = windows.Process32First(list, &e); err == nil; err = windows.Process32Next(list, &e) {
		if int(e.ProcessID) == os.Getpid() || !strings.EqualFold(windows.UTF16ToString(e.ExeFile[:]), filepath.Base(self)) {
			continue
		}
		h, err := windows.OpenProcess(windows.PROCESS_TERMINATE|windows.SYNCHRONIZE, false, e.ProcessID)
		if err != nil {
			continue // another user's, or already gone
		}
		windows.TerminateProcess(h, 0)
		windows.WaitForSingleObject(h, 10_000)
		windows.CloseHandle(h)
	}
	return nil
}

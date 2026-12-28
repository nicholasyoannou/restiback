// Package cloud connects folders in the storage as drives, using rclone and WinFsp.
package cloud

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"net/http"
	"os"
	"os/exec"
	"path"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/nicholasyoannou/restiback/internal/platform"
	"github.com/nicholasyoannou/restiback/internal/sshsetup"
	"github.com/nicholasyoannou/restiback/internal/store"
	"github.com/nicholasyoannou/restiback/internal/tools"
)

// session describes a running rclone, so any Restiback process can talk to it.
type session struct {
	PID     int    `json:"pid"`
	Program string `json:"program"`
	Address string `json:"address"`
	User    string `json:"user"`
	Pass    string `json:"pass"`
}

// Status is the state of a drive.
type Status struct {
	Connected bool   `json:"connected"`
	Uploading int    `json:"uploading"` // files not yet in the storage
	Error     string `json:"error"`
}

func file(id, ext string) string { return filepath.Join(store.Dir(), "drives", id+ext) }

func load(id string) (session, bool) {
	var s session
	b, err := os.ReadFile(file(id, ".json"))
	if err != nil || json.Unmarshal(b, &s) != nil {
		return s, false
	}
	return s, platform.ProcessRunning(s.PID, s.Program)
}

// CreateFolder makes the folder in the storage that a new drive will show.
func CreateFolder(s store.SSH, dir string) error {
	c, err := sshsetup.Dial(s)
	if err != nil {
		return err
	}
	defer c.Close()
	return c.MkdirAll(dir)
}

// Connect shows a folder in the storage as a drive.
func Connect(ctx context.Context, c store.Config, d store.CloudDrive) error {
	if c.Storage == nil || c.Storage.SSH == nil {
		return errors.New("cloud drives need a Storage Box or another SFTP server")
	}
	if !platform.WinFspInstalled() {
		return errors.New("install the drive helper first")
	}
	if _, running := load(d.ID); running {
		return nil
	}
	program, err := tools.Get(ctx, "rclone")
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Join(store.Dir(), "drives"), 0o700); err != nil {
		return err
	}
	address, err := freeAddress()
	if err != nil {
		return err
	}
	s := session{Program: program, Address: address, User: store.NewID(), Pass: store.NewID() + store.NewID() + store.NewID()}
	cache := filepath.Join(store.Dir(), "drive-cache")
	if c.Settings.CacheDir != "" {
		cache = filepath.Join(c.Settings.CacheDir, "drives")
	}
	log := file(d.ID, ".log")
	os.Remove(log)
	cmd := exec.Command(program, "mount", "box:"+d.RemotePath, d.Letter,
		"--volname", d.Name, "--config", os.DevNull, "--vfs-cache-mode", "full",
		"--vfs-cache-max-size", fmt.Sprintf("%dG", max(1, c.Settings.DriveCacheGB)), "--vfs-cache-max-age", "720h",
		"--vfs-cache-min-free-space", "5G", "--cache-dir", filepath.Join(cache, d.ID),
		"--log-file", log, "--log-level", "NOTICE", "--rc", "--rc-addr", address)
	ssh := c.Storage.SSH
	// Through the environment, so nothing secret or oddly named ends up on the command line.
	cmd.Env = append(os.Environ(), "RCLONE_RC_USER="+s.User, "RCLONE_RC_PASS="+s.Pass,
		"RCLONE_CONFIG_BOX_TYPE=sftp", "RCLONE_CONFIG_BOX_HOST="+ssh.Host, "RCLONE_CONFIG_BOX_PORT="+strconv.Itoa(ssh.Port),
		"RCLONE_CONFIG_BOX_USER="+ssh.User, "RCLONE_CONFIG_BOX_KEY_FILE="+ssh.KeyFile, "RCLONE_CONFIG_BOX_KNOWN_HOSTS_FILE="+ssh.KnownHosts,
		"RCLONE_CONFIG_BOX_SHELL_TYPE=none", "RCLONE_CONFIG_BOX_IDLE_TIMEOUT=0")
	if s.PID, err = platform.Detach(cmd); err != nil {
		return err
	}
	b, _ := json.Marshal(s)
	if err := os.WriteFile(file(d.ID, ".json"), b, 0o600); err != nil {
		return err
	}
	for start := time.Now(); time.Since(start) < 40*time.Second; time.Sleep(300 * time.Millisecond) {
		if _, err := os.Stat(d.Letter + `\`); err == nil {
			return nil
		}
		if !platform.ProcessRunning(s.PID, program) {
			break
		}
	}
	Disconnect(d)
	return fmt.Errorf("the drive did not connect: %s", lastLine(log))
}

func lastLine(log string) string {
	b, _ := os.ReadFile(log)
	lines := strings.Split(strings.TrimSpace(string(b)), "\n")
	return lines[len(lines)-1]
}

func freeAddress() (string, error) {
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		return "", err
	}
	defer l.Close()
	return l.Addr().String(), nil
}

func (s session) call(command string, into any) error {
	req, err := http.NewRequest(http.MethodPost, "http://"+path.Join(s.Address, command), bytes.NewReader([]byte("{}")))
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "application/json")
	req.SetBasicAuth(s.User, s.Pass)
	resp, err := (&http.Client{Timeout: 5 * time.Second}).Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return errors.New(resp.Status)
	}
	if into == nil {
		return nil
	}
	return json.NewDecoder(resp.Body).Decode(into)
}

// State asks a drive how it is doing.
func State(d store.CloudDrive) Status {
	s, running := load(d.ID)
	if !running {
		return Status{}
	}
	var v struct {
		Disk struct {
			Queued   int `json:"uploadsQueued"`
			Progress int `json:"uploadsInProgress"`
			Errored  int `json:"erroredFiles"`
		} `json:"diskCache"`
	}
	st := Status{Connected: true}
	if err := s.call("vfs/stats", &v); err != nil {
		st.Error = "The drive is not answering"
		return st
	}
	st.Uploading = v.Disk.Queued + v.Disk.Progress
	if v.Disk.Errored > 0 {
		st.Error = fmt.Sprintf("%d files could not be uploaded yet", v.Disk.Errored)
	}
	return st
}

// ErrUploading means a drive still holds files that are not in the storage yet.
var ErrUploading = errors.New("some files are still uploading. Wait for them to finish, then disconnect")

// Disconnect removes a drive, unless files are still on their way to the storage.
func Disconnect(d store.CloudDrive) error {
	s, running := load(d.ID)
	if !running {
		os.Remove(file(d.ID, ".json"))
		return nil
	}
	if State(d).Uploading > 0 {
		return ErrUploading
	}
	s.call("core/quit", nil)
	for start := time.Now(); platform.ProcessRunning(s.PID, s.Program); time.Sleep(200 * time.Millisecond) {
		if time.Since(start) > 20*time.Second {
			return errors.New("the drive is still in use. Close the files and folders on it, then try again")
		}
	}
	return os.Remove(file(d.ID, ".json"))
}

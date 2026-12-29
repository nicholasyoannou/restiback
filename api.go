package main

import (
	"context"
	"errors"
	"fmt"
	"html/template"
	"os"
	"os/exec"
	"path"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/wailsapp/wails/v3/pkg/application"

	"github.com/nicholasyoannou/restiback/internal/cloud"
	"github.com/nicholasyoannou/restiback/internal/engine"
	"github.com/nicholasyoannou/restiback/internal/platform"
	"github.com/nicholasyoannou/restiback/internal/restic"
	"github.com/nicholasyoannou/restiback/internal/space"
	"github.com/nicholasyoannou/restiback/internal/sshsetup"
	"github.com/nicholasyoannou/restiback/internal/store"
	"github.com/nicholasyoannou/restiback/internal/tools"
	"github.com/nicholasyoannou/restiback/internal/update"
)

// API is everything the window can ask for.
type API struct {
	mu      sync.Mutex
	pending *pending
	scan    ScanState
	removal Removal
	free    uint64
	total   uint64
	checked time.Time
}

// plain turns errors into words before they reach the window.
func plain(err error) error {
	if err == nil {
		return nil
	}
	return errors.New(engine.Explain(err))
}

// FolderView is a backed-up folder with its current state.
type FolderView struct {
	store.Folder
	Last     *store.Run `json:"last"`
	LastGood *time.Time `json:"lastGood"`
	Next     *time.Time `json:"next"`
	Missing  bool       `json:"missing"`

	Linked []store.Linked `json:"linked"` // folders elsewhere that it links to and that are not backed up
}

// DriveView is a cloud drive with its current state.
type DriveView struct {
	store.CloudDrive
	Status cloud.Status `json:"status"`
}

// Overview is the state the window shows.
type Overview struct {
	Storage         *store.Storage `json:"storage"`
	StorageFree     uint64         `json:"storageFree"`
	StorageTotal    uint64         `json:"storageTotal"`
	Folders         []FolderView   `json:"folders"`
	Drives          []DriveView    `json:"drives"`
	Settings        store.Settings `json:"settings"`
	Active          []store.Run    `json:"active"`
	Recent          []store.Run    `json:"recent"`
	LastRestoreTest *time.Time     `json:"lastRestoreTest"`
	DriveHelper     bool           `json:"driveHelper"`
	Rebuildable     []string       `json:"rebuildable"`
	Version         string         `json:"version"`
	Update          *store.Release `json:"update"`    // a newer version the user has not skipped
	CanUpdate       bool           `json:"canUpdate"` // false for copies built by hand
}

func timeOrNil(t time.Time) *time.Time {
	if t.IsZero() {
		return nil
	}
	return &t
}

// Overview returns the current state.
func (a *API) Overview() (Overview, error) {
	c, err := store.Load()
	if err != nil {
		return Overview{}, err
	}
	engine.MarkInterrupted()
	runs, err := store.Runs(0)
	if err != nil {
		return Overview{}, err
	}
	now := time.Now()
	o := Overview{Storage: c.Storage, Settings: c.Settings, Folders: []FolderView{}, Drives: []DriveView{}, Active: []store.Run{}, Recent: []store.Run{},
		LastRestoreTest: timeOrNil(c.State.LastRestoreTest), DriveHelper: platform.WinFspInstalled(), Rebuildable: engine.Rebuildable, Version: version, Update: offered(c), CanUpdate: update.Repository != ""}
	for _, f := range c.Folders {
		v := FolderView{Folder: f, LastGood: timeOrNil(engine.LastGood(f.ID, runs)), Next: timeOrNil(engine.Next(f.Schedule, now)), Linked: engine.NotSaved(f, runs, c)}
		for i := range runs {
			if runs[i].Kind == store.KindBackup && runs[i].FolderID == f.ID {
				v.Last = &runs[i]
				break
			}
		}
		_, err := os.Stat(f.Path)
		v.Missing = err != nil
		o.Folders = append(o.Folders, v)
	}
	for _, d := range c.Drives {
		o.Drives = append(o.Drives, DriveView{d, cloud.State(d)})
	}
	for _, r := range runs {
		if r.Active() {
			o.Active = append(o.Active, r)
		} else if len(o.Recent) < 100 {
			o.Recent = append(o.Recent, r)
		}
	}
	o.StorageFree, o.StorageTotal = a.storageSpace(c)
	return o, nil
}

// storageSpace returns the last known numbers and refreshes them in the background.
func (a *API) storageSpace(c store.Config) (free, total uint64) {
	a.mu.Lock()
	defer a.mu.Unlock()
	if c.Storage != nil && time.Since(a.checked) > 10*time.Minute {
		a.checked = time.Now()
		go func() {
			var free, total uint64
			switch {
			case c.Storage.SSH != nil:
				conn, err := sshsetup.Dial(*c.Storage.SSH)
				if err != nil {
					return
				}
				defer conn.Close()
				_, dir, _ := strings.Cut(strings.TrimPrefix(c.Storage.Address, "sftp:"), ":")
				free, total = conn.Space(dir)
			case c.Storage.Kind == "local":
				free, total, _ = platform.DiskSpace(c.Storage.Address)
			}
			a.mu.Lock()
			a.free, a.total = free, total
			a.mu.Unlock()
			changed()
		}()
	}
	return a.free, a.total
}

// PickFolder opens Windows' folder chooser. It returns "" when the user cancels.
func (a *API) PickFolder(title string) (string, error) {
	p, err := application.Get().Dialog.OpenFile().CanChooseDirectories(true).CanChooseFiles(false).CanCreateDirectories(true).SetTitle(title).PromptForSingleSelection()
	if err != nil && strings.Contains(strings.ToLower(err.Error()), "cancel") {
		return "", nil
	}
	return p, err
}

// StorageCheck says what was found at a storage.
type StorageCheck struct {
	Exists bool   `json:"exists"` // there already is a backup, so ask for its password
	Name   string `json:"name"`
}

// CheckStorage connects to a storage. It downloads restic first when needed.
func (a *API) CheckStorage(q StorageRequest) (StorageCheck, error) {
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Minute)
	defer cancel()
	if _, err := tools.Get(ctx, "restic"); err != nil {
		return StorageCheck{}, plain(err)
	}
	s, err := prepare(q)
	if err != nil {
		return StorageCheck{}, plain(err)
	}
	key := ""
	if q.Kind == "s3" {
		key = q.Secret
	}
	exists, err := hasBackup(ctx, s, key)
	if err != nil {
		return StorageCheck{}, plain(err)
	}
	a.mu.Lock()
	a.pending = &pending{s, key, exists}
	a.mu.Unlock()
	return StorageCheck{exists, s.Name}, nil
}

// UseStorage finishes what CheckStorage started, with the backup password.
func (a *API) UseStorage(password string) error {
	a.mu.Lock()
	p := a.pending
	a.mu.Unlock()
	if p == nil {
		return errors.New("check the storage first")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Minute)
	defer cancel()
	if err := useStorage(ctx, p.storage, p.s3key, password, !p.exists); err != nil {
		return plain(err)
	}
	a.mu.Lock()
	a.pending, a.checked = nil, time.Time{}
	a.mu.Unlock()
	setAutostart(true)
	changed()
	return nil
}

var timePattern = regexp.MustCompile(`^([01]\d|2[0-3]):[0-5]\d$`)

// SaveFolder adds a folder, or changes it when the ID is already known.
func (a *API) SaveFolder(f store.Folder) (string, error) {
	f.Path = filepath.Clean(strings.TrimSpace(f.Path))
	if info, err := os.Stat(f.Path); !filepath.IsAbs(f.Path) || (err != nil && f.ID == "") || (err == nil && !info.IsDir()) {
		return "", errors.New("choose a folder on this PC")
	}
	if f.Name = strings.TrimSpace(f.Name); f.Name == "" {
		f.Name = filepath.Base(f.Path)
	}
	if f.ID == "" {
		f.Path = engine.RealFolder(f.Path) // of a link, restic would save only the link
	}
	switch f.Schedule.Every {
	case "hourly", "manual":
	case "daily", "weekly":
		if !timePattern.MatchString(f.Schedule.At) || f.Schedule.Weekday < 0 || f.Schedule.Weekday > 6 {
			return "", errors.New("choose a time")
		}
	default:
		return "", errors.New("choose how often to back up")
	}
	skip := []string{}
	for _, s := range f.Skip {
		if s = strings.TrimSpace(s); s != "" {
			skip = append(skip, s)
		}
	}
	f.Skip = skip
	err := store.Update(func(c *store.Config) error {
		if c.Storage != nil && c.Storage.Kind == "local" && platform.Inside(c.Storage.Address, f.Path) {
			return errors.New("your backups are stored inside this folder. Choose another one")
		}
		at := -1
		for i, o := range c.Folders {
			if o.ID == f.ID {
				at = i
			} else if platform.Inside(f.Path, o.Path) && platform.Inside(o.Path, f.Path) {
				return errors.New("this folder is already backed up")
			}
		}
		switch {
		case at >= 0:
			f.Path = c.Folders[at].Path // versions belong to a path, so it cannot change
			c.Folders[at] = f
		case f.ID != "":
			return errors.New("this folder is no longer in Restiback")
		default:
			f.ID = store.NewID()
			c.Folders = append(c.Folders, f)
		}
		return nil
	})
	changed()
	return f.ID, err
}

// LeaveOut stops the warning that a linked folder is not backed up.
func (a *API) LeaveOut(id, linked string) error {
	defer changed()
	return store.Update(func(c *store.Config) error {
		for i := range c.Folders {
			if c.Folders[i].ID == id {
				c.Folders[i].LeftOut = append(c.Folders[i].LeftOut, linked)
			}
		}
		return nil
	})
}

// RemoveFolder stops backing up a folder. Its saved versions stay in the storage.
func (a *API) RemoveFolder(id string) error {
	defer changed()
	return store.Update(func(c *store.Config) error {
		for i, f := range c.Folders {
			if f.ID == id {
				c.Folders = append(c.Folders[:i], c.Folders[i+1:]...)
				break
			}
		}
		return nil
	})
}

// start hands a job to its own process.
func start(run *store.Run) (string, error) {
	if err := run.Save(); err != nil {
		return "", err
	}
	self, err := os.Executable()
	if err != nil {
		return "", err
	}
	if _, err := platform.Detach(exec.Command(self, "job", run.ID)); err != nil {
		return "", err
	}
	changed()
	return run.ID, nil
}

// BackupNow backs up one folder.
func (a *API) BackupNow(id string) (string, error) {
	c, err := store.Load()
	if err != nil {
		return "", err
	}
	f, ok := c.FolderByID(id)
	if !ok {
		return "", errors.New("this folder is no longer in Restiback")
	}
	runs, err := store.Runs(50)
	if err != nil {
		return "", err
	}
	for _, r := range runs {
		if r.Active() && r.Kind == store.KindBackup && r.FolderID == id {
			return r.ID, nil
		}
	}
	run := store.NewRun(store.KindBackup, f.Name)
	run.FolderID = f.ID
	return start(run)
}

// Cancel stops a waiting or running job.
func (a *API) Cancel(id string) error { return store.RequestCancel(id) }

// TestRestore checks now that saved files can be restored.
func (a *API) TestRestore() (string, error) {
	return start(store.NewRun(store.KindRestoreTest, "Restore test"))
}

func query() (context.Context, context.CancelFunc) {
	return context.WithTimeout(context.Background(), 5*time.Minute)
}

// Versions lists the saved states of a folder.
func (a *API) Versions(id string) ([]engine.Version, error) {
	c, err := store.Load()
	if err != nil {
		return nil, err
	}
	f, ok := c.FolderByID(id)
	if !ok {
		return nil, errors.New("this folder is no longer in Restiback")
	}
	ctx, cancel := query()
	defer cancel()
	v, err := engine.Versions(ctx, c, f)
	return v, plain(err)
}

// Browse lists a folder inside a version.
func (a *API) Browse(snapshot, dir string) ([]restic.Node, error) {
	c, err := store.Load()
	if err != nil {
		return nil, err
	}
	ctx, cancel := query()
	defer cancel()
	n, err := engine.Browse(ctx, c, snapshot, dir)
	return n, plain(err)
}

// Search finds files by name, in one version or in all of them.
func (a *API) Search(snapshot, text string) ([]engine.Found, error) {
	c, err := store.Load()
	if err != nil {
		return nil, err
	}
	ctx, cancel := query()
	defer cancel()
	f, err := engine.Search(ctx, c, snapshot, text)
	return f, plain(err)
}

// Compare lists what changed between two versions.
func (a *API) Compare(older, newer string) (engine.Changes, error) {
	c, err := store.Load()
	if err != nil {
		return engine.Changes{}, err
	}
	ctx, cancel := query()
	defer cancel()
	d, err := engine.Compare(ctx, c, older, newer)
	return d, plain(err)
}

// Restore brings back a file or folder, to its original place or into another folder. It never overwrites.
func (a *API) Restore(snapshot, item string, isFile bool, into string) (string, error) {
	target := restic.LocalPath(item)
	if into != "" {
		if !filepath.IsAbs(into) {
			return "", errors.New("choose a folder on this PC")
		}
		target = filepath.Join(into, path.Base(item))
	}
	run := store.NewRun(store.KindRestore, path.Base(item))
	run.Job = store.Job{Snapshot: snapshot, Path: item, IsFile: isFile, Target: target}
	return start(run)
}

// Offload saves a folder for good, checks the copy and removes the folder from this PC.
func (a *API) Offload(dir string, saveRebuildable bool) (string, error) {
	c, err := store.Load()
	if err != nil {
		return "", err
	}
	if err := engine.CheckOffload(c, dir); err != nil {
		return "", plain(err)
	}
	runs, err := store.Runs(0)
	if err != nil {
		return "", err
	}
	for _, r := range runs {
		if r.Active() && r.Kind == store.KindOffload && strings.EqualFold(r.Job.Path, dir) {
			return r.ID, nil // clicked twice
		}
	}
	run := store.NewRun(store.KindOffload, filepath.Base(dir))
	run.Job = store.Job{Path: dir, SaveRebuildable: saveRebuildable}
	return start(run)
}

// Offloaded lists the folders that live only in the storage.
func (a *API) Offloaded() ([]engine.OffloadedItem, error) {
	c, err := store.Load()
	if err != nil {
		return nil, err
	}
	ctx, cancel := query()
	defer cancel()
	l, err := engine.Offloaded(ctx, c)
	return l, plain(err)
}

// ScanState is the progress and result of a space scan.
type ScanState struct {
	Running bool          `json:"running"`
	Done    int           `json:"done"`
	Total   int           `json:"total"`
	Report  *space.Report `json:"report"`
}

// Scan starts measuring the projects in the backed-up folders.
func (a *API) Scan() error {
	c, err := store.Load()
	if err != nil {
		return err
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.scan.Running {
		return nil
	}
	a.scan = ScanState{Running: true, Report: a.scan.Report}
	dirs := []string{}
	for _, f := range c.Folders {
		dirs = append(dirs, f.Path)
	}
	go func() {
		r := space.Scan(dirs, func(done, total int) {
			a.mu.Lock()
			a.scan.Done, a.scan.Total = done, total
			a.mu.Unlock()
		})
		a.mu.Lock()
		a.scan = ScanState{Report: &r}
		a.mu.Unlock()
		changed()
	}()
	return nil
}

// ScanState returns the current scan.
func (a *API) ScanState() ScanState {
	a.mu.Lock()
	defer a.mu.Unlock()
	return a.scan
}

// Removal is the deletion of rebuildable folders that goes on in the background.
type Removal struct {
	Total int64 `json:"total"`
	Done  int64 `json:"done"`
}

// Removal returns how far the deletion is. Both are 0 when there is none.
func (a *API) Removal() Removal {
	a.mu.Lock()
	defer a.mu.Unlock()
	return a.removal
}

// DeleteRebuildable takes rebuildable folders found by the last scan out of the way at once, and deletes them in the
// background. It returns what could not be deleted.
func (a *API) DeleteRebuildable(paths []string) []string {
	problems, aside := []string{}, []string{}
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.scan.Report == nil {
		return []string{"measure again first"}
	}
	kept := []space.Junk{}
	for _, j := range a.scan.Report.Junk {
		if !slices.Contains(paths, j.Path) {
			kept = append(kept, j)
			continue
		}
		to, err := space.SetAside(j.Path)
		if err != nil {
			problems, kept = append(problems, err.Error()), append(kept, j)
			continue
		}
		aside = append(aside, to)
		a.removal.Total += j.Bytes
	}
	a.scan.Report.Junk = kept
	go func() {
		for _, dir := range aside {
			err := platform.RemoveTree(dir, func(n int64) {
				a.mu.Lock()
				a.removal.Done += n
				a.mu.Unlock()
			})
			if err != nil {
				platform.Notify("Could not delete everything", dir+": "+err.Error())
			}
		}
		a.mu.Lock()
		if a.removal.Done >= a.removal.Total {
			a.removal = Removal{}
		}
		a.mu.Unlock()
		changed()
	}()
	return problems
}

// FreeDriveLetters lists letters a new drive can use.
func (a *API) FreeDriveLetters() []string { return platform.FreeDriveLetters() }

// InstallDriveHelper installs WinFsp. Windows asks for permission.
func (a *API) InstallDriveHelper() error {
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Minute)
	defer cancel()
	defer changed()
	return plain(tools.InstallDriveHelper(ctx))
}

var driveName = regexp.MustCompile(`^[\p{L}\p{N}][\p{L}\p{N} _-]{0,30}$`)

// AddDrive creates a folder in the storage and connects it as a drive.
func (a *API) AddDrive(name, letter string) error {
	name = strings.TrimSpace(name)
	if !driveName.MatchString(name) {
		return errors.New("use a short name with letters, numbers and spaces")
	}
	c, err := store.Load()
	if err != nil {
		return err
	}
	if c.Storage == nil || c.Storage.SSH == nil {
		return errors.New("cloud drives need a Storage Box or another SFTP server")
	}
	free := false
	for _, l := range platform.FreeDriveLetters() {
		free = free || l == letter
	}
	for _, d := range c.Drives {
		if d.Letter == letter || strings.EqualFold(d.Name, name) {
			return errors.New("another drive already has this name or letter")
		}
	}
	if !free {
		return errors.New("this drive letter is in use")
	}
	_, repo, _ := strings.Cut(strings.TrimPrefix(c.Storage.Address, "sftp:"), ":")
	d := store.CloudDrive{ID: store.NewID(), Name: name, Letter: letter, AutoConnect: true, RemotePath: path.Join(path.Dir(repo), "restiback-drives", name)}
	if err := cloud.CreateFolder(*c.Storage.SSH, d.RemotePath); err != nil {
		return plain(err)
	}
	if err := connectDrive(c, d); err != nil {
		return plain(err)
	}
	defer changed()
	return store.Update(func(c *store.Config) error { c.Drives = append(c.Drives, d); return nil })
}

func connectDrive(c store.Config, d store.CloudDrive) error {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Minute)
	defer cancel()
	return cloud.Connect(ctx, c, d)
}

// SetDrive connects or disconnects a drive, and remembers that choice for the next start.
func (a *API) SetDrive(id string, on bool) error {
	return a.changeDrive(id, func(c store.Config, d store.CloudDrive) error {
		if on {
			return connectDrive(c, d)
		}
		return cloud.Disconnect(d)
	}, func(c *store.Config, i int) { c.Drives[i].AutoConnect = on })
}

// RemoveDrive disconnects a drive and forgets it. Its files stay in the storage.
func (a *API) RemoveDrive(id string) error {
	return a.changeDrive(id, func(_ store.Config, d store.CloudDrive) error { return cloud.Disconnect(d) },
		func(c *store.Config, i int) { c.Drives = append(c.Drives[:i], c.Drives[i+1:]...) })
}

func (a *API) changeDrive(id string, act func(store.Config, store.CloudDrive) error, save func(*store.Config, int)) error {
	c, err := store.Load()
	if err != nil {
		return err
	}
	for _, d := range c.Drives {
		if d.ID != id {
			continue
		}
		if err := act(c, d); err != nil {
			return plain(err)
		}
		defer changed()
		return store.Update(func(c *store.Config) error {
			for i := range c.Drives {
				if c.Drives[i].ID == id {
					save(c, i)
					break
				}
			}
			return nil
		})
	}
	return errors.New("this drive is no longer in Restiback")
}

// SaveSettings changes the settings that apply to every folder.
func (a *API) SaveSettings(s store.Settings) error {
	if s.KeepDaily < 1 || s.KeepWeekly < 1 || s.KeepMonthly < 1 {
		return errors.New("keep at least 1 daily, weekly and monthly version")
	}
	if s.UploadLimitKB < 0 || s.StaleDays < 0 || s.DriveCacheGB < 1 {
		return errors.New("use positive numbers")
	}
	if s.AlertURL = strings.TrimSpace(s.AlertURL); s.AlertURL != "" && !strings.HasPrefix(s.AlertURL, "https://") {
		return errors.New("the alert address should start with https://")
	}
	if s.CacheDir != "" && !filepath.IsAbs(s.CacheDir) {
		return errors.New("choose a cache folder on this PC")
	}
	defer changed()
	return store.Update(func(c *store.Config) error { c.Settings = s; return nil })
}

// Autostart reports whether the tray icon appears when Windows starts.
func (a *API) Autostart() bool {
	on, err := application.Get().Autostart.IsEnabled()
	return err == nil && on
}

// SetAutostart turns that on or off. Scheduled backups run either way.
func (a *API) SetAutostart(on bool) error { return setAutostart(on) }

// Open shows a file or folder in File Explorer.
func (a *API) Open(p string) error {
	if _, err := os.Stat(p); err != nil {
		return errors.New("this folder is not on this PC")
	}
	return application.Get().Env.OpenFileManager(p, false)
}

var sheet = template.Must(template.New("sheet").Parse(`<!doctype html><html lang="en"><meta charset="utf-8"><title>Restiback recovery sheet</title>
<style>body{font:16px/1.6 system-ui,sans-serif;max-width:42rem;margin:3rem auto;padding:0 1rem}code{background:#eee;padding:.1em .3em;overflow-wrap:anywhere}.fill{border-bottom:1px solid #000;height:2.2rem}</style>
<h1>Recovery sheet</h1>
<p>Use this if your PC is lost or broken. Made on {{.Date}}.</p>
<h2>What you need</h2>
<ol><li>The backup password. Without it, nobody can open the backups. Write it here by hand:<div class="fill"></div></li>
<li>Your login for {{.Name}}.</li></ol>
<h2>With Restiback</h2>
<ol><li>Install Restiback on the new PC.</li><li>Choose the same storage and log in. Restiback finds the existing backup.</li><li>Enter the backup password, then open Restore.</li></ol>
<h2>Without Restiback</h2>
<p>The backup is a normal restic repository. Install restic from restic.net, then run:</p>
<p><code>restic -r "{{.Address}}" snapshots</code></p>
<p><code>restic -r "{{.Address}}" restore latest --target restored</code></p>
{{if .Port}}<p>The server uses port {{.Port}}. Put it in the address like this: <code>sftp://{{.User}}@{{.Host}}:{{.Port}}/{{.Path}}</code></p>{{end}}
<h2>Folders in this backup</h2><ul>{{range .Folders}}<li>{{.Path}}</li>{{end}}</ul></html>`))

// RecoverySheet saves a page that explains how to get everything back, and opens it for printing.
func (a *API) RecoverySheet() error {
	c, err := store.Load()
	if err != nil {
		return err
	}
	if c.Storage == nil {
		return engine.ErrNotSetUp
	}
	data := map[string]any{"Date": time.Now().Format("2 January 2006"), "Name": c.Storage.Name, "Address": c.Storage.Address, "Folders": c.Folders}
	if s := c.Storage.SSH; s != nil {
		_, dir, _ := strings.Cut(strings.TrimPrefix(c.Storage.Address, "sftp:"), ":")
		data["Port"], data["User"], data["Host"], data["Path"] = s.Port, s.User, s.Host, dir
	}
	name := filepath.Join(store.Dir(), "recovery-sheet.html")
	f, err := os.Create(name)
	if err != nil {
		return err
	}
	if err := errors.Join(sheet.Execute(f, data), f.Close()); err != nil {
		return err
	}
	return application.Get().Browser.OpenFile(name)
}

// TestAlert sends a trial message.
func (a *API) TestAlert() error {
	if err := platform.Notify("Restiback", "This is what a warning looks like."); err != nil {
		return fmt.Errorf("Windows did not show the notification: %w", err)
	}
	return nil
}

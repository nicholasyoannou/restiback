// Package store keeps settings and run history as JSON files in one folder.
package store

import (
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"github.com/gofrs/flock"

	"github.com/nicholasyoannou/restiback/internal/platform"
)

// Dir is the folder for settings, history, keys and downloaded tools.
func Dir() string {
	if d := os.Getenv("RESTIBACK_HOME"); d != "" {
		return d
	}
	home, err := os.UserHomeDir()
	if err != nil {
		home = "."
	}
	return filepath.Join(home, ".restiback")
}

func path(parts ...string) string { return filepath.Join(append([]string{Dir()}, parts...)...) }

// Config is everything the user has set up. Passwords are never in here; see platform.Secret.
type Config struct {
	Storage  *Storage      `json:"storage"`
	Folders  []Folder      `json:"folders"`
	Drives   []CloudDrive  `json:"drives"`
	Settings Settings      `json:"settings"`
	State    ScheduleState `json:"state"`
	Update   UpdateState   `json:"update"`

	TrayExplained bool `json:"trayExplained,omitempty"` // the user was told that closing the window leaves the tray icon
}

// Storage is where backups go.
type Storage struct {
	Kind    string            `json:"kind"` // "local", "sftp", "s3" or "custom"
	Name    string            `json:"name"`
	Address string            `json:"address"` // a restic repository address
	Env     map[string]string `json:"env,omitempty"`
	SSH     *SSH              `json:"ssh,omitempty"`
}

// SSH is how to reach an SFTP server without a password.
type SSH struct {
	Host       string `json:"host"`
	Port       int    `json:"port"`
	User       string `json:"user"`
	KeyFile    string `json:"keyFile"`
	KnownHosts string `json:"knownHosts"`
}

// Folder is a folder on this PC that is backed up.
type Folder struct {
	ID              string   `json:"id"`
	Name            string   `json:"name"`
	Path            string   `json:"path"`
	Schedule        Schedule `json:"schedule"`
	KeepForever     bool     `json:"keepForever"`
	SkipRebuildable bool     `json:"skipRebuildable"`
	Skip            []string `json:"skip"`
	LeftOut         []string `json:"leftOut,omitempty"` // linked folders elsewhere that the user does not want backed up
}

// Schedule says when a folder is backed up.
type Schedule struct {
	Every   string `json:"every"`   // "hourly", "daily", "weekly" or "manual"
	At      string `json:"at"`      // "12:00", for daily and weekly
	Weekday int    `json:"weekday"` // 0 is Sunday, for weekly
}

// CloudDrive is a folder that lives in the storage and shows up as a drive on this PC.
type CloudDrive struct {
	ID          string `json:"id"`
	Name        string `json:"name"`
	RemotePath  string `json:"remotePath"`
	Letter      string `json:"letter"` // "R:"
	AutoConnect bool   `json:"autoConnect"`
}

// Settings apply to every folder.
type Settings struct {
	KeepDaily     int    `json:"keepDaily"`
	KeepWeekly    int    `json:"keepWeekly"`
	KeepMonthly   int    `json:"keepMonthly"`
	OnlyOnPower   bool   `json:"onlyOnPower"`
	UploadLimitKB int    `json:"uploadLimitKB"` // per second, 0 is unlimited
	StaleDays     int    `json:"staleDays"`     // warn when no backup worked for this long
	AlertURL      string `json:"alertURL"`      // Healthchecks.io or Discord webhook
	CacheDir      string `json:"cacheDir"`
	DriveCacheGB  int    `json:"driveCacheGB"`
	CheckUpdates  bool   `json:"checkUpdates"`
}

// Release is a newer version of Restiback.
type Release struct {
	Version   string    `json:"version"`
	Notes     string    `json:"notes"`
	Page      string    `json:"page"`
	Published time.Time `json:"published"`
	URL       string    `json:"url"`
	SHA256    string    `json:"sha256"`
}

// UpdateState remembers what is known about newer versions.
type UpdateState struct {
	LastCheck time.Time `json:"lastCheck"`
	Release   *Release  `json:"release"`  // found by the last check
	Notified  string    `json:"notified"` // version the user got a notification about
	Skipped   string    `json:"skipped"`  // version the user does not want
}

// ScheduleState remembers when background work last ran.
type ScheduleState struct {
	LastCleanup     time.Time `json:"lastCleanup"`
	LastRestoreTest time.Time `json:"lastRestoreTest"`
	LastStaleAlert  time.Time `json:"lastStaleAlert"`
}

func defaults() Config {
	return Config{Settings: Settings{KeepDaily: 14, KeepWeekly: 8, KeepMonthly: 12, StaleDays: 3, DriveCacheGB: 10, CheckUpdates: true}}
}

// Load reads the settings, or returns the defaults when there are none yet.
func Load() (Config, error) {
	c := defaults()
	b, err := os.ReadFile(path("config.json"))
	if errors.Is(err, os.ErrNotExist) {
		return c, nil
	}
	if err != nil {
		return c, err
	}
	if err := json.Unmarshal(b, &c); err != nil {
		return c, fmt.Errorf("the settings file %s is damaged: %w", path("config.json"), err)
	}
	return c, nil
}

// Update changes the settings. The window and scheduled runs are separate processes, so it locks the file.
func Update(change func(*Config) error) error {
	if err := os.MkdirAll(Dir(), 0o700); err != nil {
		return err
	}
	lock := flock.New(path("config.lock"))
	if err := lock.Lock(); err != nil {
		return err
	}
	defer lock.Unlock()
	c, err := Load()
	if err != nil {
		return err
	}
	if err := change(&c); err != nil {
		return err
	}
	return writeJSON(path("config.json"), c)
}

// FolderByID finds a folder in the settings.
func (c Config) FolderByID(id string) (Folder, bool) {
	for _, f := range c.Folders {
		if f.ID == id {
			return f, true
		}
	}
	return Folder{}, false
}

// NewID returns a short random identifier.
func NewID() string {
	b := make([]byte, 5)
	rand.Read(b)
	return hex.EncodeToString(b)
}

// writeJSON replaces a file in one step, so a crash or a reader never sees half of it.
func writeJSON(file string, v any) error {
	b, err := json.MarshalIndent(v, "", "  ")
	if err != nil {
		return err
	}
	tmp := file + "." + NewID() + ".tmp"
	if err := os.WriteFile(tmp, b, 0o600); err != nil {
		return err
	}
	// Windows refuses the rename while another process is reading the old file.
	for try := 0; ; try++ {
		if err = os.Rename(tmp, file); err == nil {
			return nil
		}
		if try == 20 {
			os.Remove(tmp)
			return err
		}
		time.Sleep(25 * time.Millisecond)
	}
}

// Kinds of run.
const (
	KindBackup      = "backup"
	KindOffload     = "offload"
	KindRestore     = "restore"
	KindRestoreTest = "restoreTest"
	KindCleanup     = "cleanup"
)

// Statuses of a run.
const (
	StatusWaiting   = "waiting"
	StatusRunning   = "running"
	StatusOK        = "ok"
	StatusPartial   = "partial" // saved, but some files were skipped
	StatusFailed    = "failed"
	StatusCancelled = "cancelled"
)

// Run is one backup, restore or other job, while it runs and afterwards.
type Run struct {
	ID       string     `json:"id"`
	Kind     string     `json:"kind"`
	Name     string     `json:"name"`
	FolderID string     `json:"folderID"`
	Job      Job        `json:"job"`
	Started  time.Time  `json:"started"`
	Finished *time.Time `json:"finished"`
	Status   string     `json:"status"`
	Phase    string     `json:"phase"`
	Progress Progress   `json:"progress"`
	Result   Result     `json:"result"`
	Error    string     `json:"error"`  // in plain words
	Detail   string     `json:"detail"` // what restic said
	PID      int        `json:"pid"`

	Problems     []Problem `json:"problems"` // the first maxProblems
	ProblemCount int       `json:"problemCount"`

	Linked []Linked `json:"linked,omitempty"`
}

// Linked is a folder outside the backed-up ones that links in a backed-up folder lead to. What is in it was not saved.
type Linked struct {
	Path  string `json:"path"`
	Links int    `json:"links"`
	At    string `json:"at"` // the first of the links
}

// Job holds the inputs of an offload or restore.
type Job struct {
	Path            string `json:"path"`     // folder to offload, or path inside the snapshot to restore
	Snapshot        string `json:"snapshot"` // snapshot to restore from
	Target          string `json:"target"`   // where to restore to
	IsFile          bool   `json:"isFile"`
	SaveRebuildable bool   `json:"saveRebuildable"`
}

// Progress is what a running job shows.
type Progress struct {
	Percent     float64 `json:"percent"` // 0 to 1
	BytesDone   int64   `json:"bytesDone"`
	BytesTotal  int64   `json:"bytesTotal"`
	FilesDone   int64   `json:"filesDone"`
	FilesTotal  int64   `json:"filesTotal"`
	BytesPerSec int64   `json:"bytesPerSec"`
	FilesPerSec int64   `json:"filesPerSec"`
	SecondsLeft int64   `json:"secondsLeft"`
	Current     string  `json:"current"`
	Counting    bool    `json:"counting"` // the totals are still growing, so there is no percentage or time left yet
}

// Result is what a finished job did.
type Result struct {
	Snapshot     string `json:"snapshot"`
	FilesNew     int64  `json:"filesNew"`
	FilesChanged int64  `json:"filesChanged"`
	FilesTotal   int64  `json:"filesTotal"`
	BytesTotal   int64  `json:"bytesTotal"`
	BytesAdded   int64  `json:"bytesAdded"` // stored after compression
	BytesFreed   int64  `json:"bytesFreed"`
	Target       string `json:"target"`
}

// Problem is a file that could not be read or restored.
type Problem struct {
	Path    string `json:"path"`
	Message string `json:"message"`
}

const maxProblems = 200

// AddProblem records a problem file, keeping only the first ones in full.
func (r *Run) AddProblem(p Problem) {
	r.ProblemCount++
	if len(r.Problems) < maxProblems {
		r.Problems = append(r.Problems, p)
	}
}

// Active reports whether the run is waiting or running.
func (r Run) Active() bool { return r.Status == StatusWaiting || r.Status == StatusRunning }

// NewRun creates a run record, named so that files sort by time.
func NewRun(kind, name string) *Run {
	now := time.Now()
	return &Run{ID: now.UTC().Format("20060102-150405") + "-" + NewID(), Kind: kind, Name: name, Started: now, Status: StatusWaiting, Problems: []Problem{}}
}

// Save writes the run record.
func (r *Run) Save() error {
	if err := os.MkdirAll(path("runs"), 0o700); err != nil {
		return err
	}
	return writeJSON(path("runs", r.ID+".json"), r)
}

func validRunID(id string) bool {
	return id != "" && !strings.ContainsAny(id, `/\.:`)
}

// LoadRun reads one run record.
func LoadRun(id string) (*Run, error) {
	if !validRunID(id) {
		return nil, fmt.Errorf("bad run id %q", id)
	}
	b, err := os.ReadFile(path("runs", id+".json"))
	if err != nil {
		return nil, err
	}
	r := &Run{}
	return r, json.Unmarshal(b, r)
}

const maxRuns = 500

// Runs returns the newest runs first and drops the oldest beyond maxRuns.
func Runs(limit int) ([]Run, error) {
	files, err := filepath.Glob(path("runs", "*.json"))
	if err != nil {
		return nil, err
	}
	sort.Sort(sort.Reverse(sort.StringSlice(files)))
	for len(files) > maxRuns {
		os.Remove(files[len(files)-1])
		files = files[:len(files)-1]
	}
	runs := []Run{}
	for _, f := range files {
		if limit > 0 && len(runs) == limit {
			break
		}
		if r, err := LoadRun(strings.TrimSuffix(filepath.Base(f), ".json")); err == nil {
			runs = append(runs, *r)
		}
	}
	return runs, nil
}

// RequestCancel asks the process doing a run to stop.
func RequestCancel(id string) error {
	if !validRunID(id) {
		return fmt.Errorf("bad run id %q", id)
	}
	return os.WriteFile(path("runs", id+".cancel"), nil, 0o600)
}

// CancelRequested reports whether RequestCancel was called for a run.
func CancelRequested(id string) bool {
	_, err := os.Stat(path("runs", id+".cancel"))
	return err == nil
}

// ClearCancel removes the request once it is handled.
func ClearCancel(id string) { os.Remove(path("runs", id+".cancel")) }

// WorkLock lets only one backup, restore or clean-up run at a time.
func WorkLock() *flock.Flock {
	os.MkdirAll(Dir(), 0o700)
	return flock.New(path("work.lock"))
}

// WithSpeed fills in the average speed and the time left.
func (p Progress) WithSpeed(started time.Time) Progress {
	if s := time.Since(started).Seconds(); s >= 1 && p.BytesDone > 0 {
		p.BytesPerSec = int64(float64(p.BytesDone) / s)
		if p.BytesPerSec > 0 && p.BytesTotal > p.BytesDone {
			p.SecondsLeft = (p.BytesTotal - p.BytesDone) / p.BytesPerSec
		}
	}
	return p
}

// Command is the ssh command line restic uses to reach the server.
func (s SSH) Command() string {
	q := func(p string) string { return `"` + filepath.ToSlash(p) + `"` }
	return strings.Join([]string{q(platform.SSHBinary()), "-p", fmt.Sprint(s.Port), "-i", q(s.KeyFile),
		"-o", "IdentitiesOnly=yes", "-o", "BatchMode=yes", "-o", "StrictHostKeyChecking=yes",
		"-o", `'UserKnownHostsFile="` + filepath.ToSlash(s.KnownHosts) + `"'`,
		"-o", "ServerAliveInterval=60", "-o", "ServerAliveCountMax=240", s.User + "@" + s.Host, "-s", "sftp"}, " ")
}

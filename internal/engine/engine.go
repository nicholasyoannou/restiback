// Package engine does the actual work: backing up, offloading, restoring, testing and cleaning up.
package engine

import (
	"context"
	"errors"
	"fmt"
	"math"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/nicholasyoannou/restiback/internal/platform"
	"github.com/nicholasyoannou/restiback/internal/restic"
	"github.com/nicholasyoannou/restiback/internal/store"
	"github.com/nicholasyoannou/restiback/internal/tools"
)

// Tags on snapshots. Only folder snapshots can ever expire.
const (
	TagOffload   = "offload"
	folderPrefix = "folder:"
)

// FolderTag marks the snapshots of one folder.
func FolderTag(id string) string { return folderPrefix + id }

// Rebuildable lists folders and files that tools download or build again. Rust and some Python
// folders are recognised by the CACHEDIR.TAG file inside them, through restic's --exclude-caches.
var Rebuildable = []string{
	"node_modules", "bower_components", ".pnpm-store", ".yarn/cache", ".venv", "venv", "__pycache__", ".tox",
	".ipynb_checkpoints", "target/debug", "target/release", ".gradle", ".cargo/registry", ".next", ".nuxt",
	".svelte-kit", ".turbo", ".parcel-cache", ".terraform", "thumbs.db", "desktop.ini", ".DS_Store",
}

// ErrNotSetUp means the user has not chosen where backups go.
var ErrNotSetUp = errors.New("choose where your backups go first")

// Client prepares restic for the storage in the settings.
func Client(c store.Config) (*restic.Client, error) {
	if c.Storage == nil {
		return nil, ErrNotSetUp
	}
	bin, err := tools.Get(context.Background(), "restic") // downloads it again if it was removed
	if err != nil {
		return nil, err
	}
	password, err := platform.Secret(platform.SecretPassword)
	if err != nil {
		return nil, fmt.Errorf("could not read the backup password: %w", err)
	}
	if password == "" {
		return nil, errors.New("the backup password is not saved on this PC. Connect the storage again in Settings")
	}
	s3key := ""
	if c.Storage.Kind == "s3" {
		if s3key, err = platform.Secret(platform.SecretS3Key); err != nil {
			return nil, err
		}
	}
	return NewClient(bin, *c.Storage, password, s3key, c.Settings)
}

// NewClient prepares restic for a storage that may not be saved yet.
func NewClient(bin string, s store.Storage, password, s3key string, settings store.Settings) (*restic.Client, error) {
	r := &restic.Client{Bin: bin, Env: []string{"RESTIC_REPOSITORY=" + s.Address, "RESTIC_PASSWORD=" + password}}
	for k, v := range s.Env {
		r.Env = append(r.Env, k+"="+v)
	}
	if s3key != "" {
		r.Env = append(r.Env, "AWS_SECRET_ACCESS_KEY="+s3key)
	}
	if s.SSH != nil {
		r.Global = append(r.Global, restic.Option("sftp.command", s.SSH.Command())...)
	}
	if settings.CacheDir != "" {
		r.Env = append(r.Env, "RESTIC_CACHE_DIR="+settings.CacheDir)
	}
	if settings.UploadLimitKB > 0 {
		r.Global = append(r.Global, fmt.Sprintf("--limit-upload=%d", settings.UploadLimitKB))
	}
	return r, nil
}

// Do runs one job from start to finish in this process and records it. It returns the finished record.
func Do(run *store.Run) *store.Run {
	run.PID = os.Getpid()
	run.Save()
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	stopWatching := make(chan struct{})
	defer close(stopWatching)
	go func() {
		t := time.NewTicker(500 * time.Millisecond)
		defer t.Stop()
		for {
			select {
			case <-stopWatching:
				return
			case <-t.C:
				if store.CancelRequested(run.ID) {
					cancel()
					return
				}
			}
		}
	}()

	lock := store.WorkLock()
	_, err := lock.TryLockContext(ctx, time.Second)
	if err == nil {
		defer lock.Unlock()
		run.Status = store.StatusRunning
		run.Started = time.Now()
		run.Save()
		err = dispatch(ctx, run)
	}
	finish(run, err)
	return run
}

func dispatch(ctx context.Context, run *store.Run) error {
	c, err := store.Load()
	if err != nil {
		return err
	}
	r, err := Client(c)
	if err != nil {
		return err
	}
	w := &worker{cfg: c, restic: r, run: run}
	switch run.Kind {
	case store.KindBackup:
		err = w.backup(ctx)
	case store.KindOffload:
		err = w.offload(ctx)
	case store.KindRestore:
		err = w.restore(ctx)
	case store.KindRestoreTest:
		err = w.restoreTest(ctx)
	case store.KindCleanup:
		err = w.cleanup(ctx)
	default:
		err = fmt.Errorf("unknown job %q", run.Kind)
	}
	if ctx.Err() != nil {
		// restic was stopped mid-way. This removes only locks whose process is gone.
		clean, done := context.WithTimeout(context.Background(), 2*time.Minute)
		defer done()
		r.Output(clean, nil, "unlock")
		if err != nil {
			return ctx.Err() // whatever broke, broke because the user stopped it
		}
	}
	return err
}

func finish(run *store.Run, err error) {
	now := time.Now()
	run.Finished = &now
	run.Phase = ""
	run.Progress.Current = ""
	switch {
	case errors.Is(err, context.Canceled):
		run.Status = store.StatusCancelled
	case err != nil:
		run.Status = store.StatusFailed
		run.Error, run.Detail = Explain(err), err.Error()
	case run.ProblemCount > 0:
		run.Status = store.StatusPartial
	default:
		run.Status = store.StatusOK
	}
	run.Save()
	store.ClearCancel(run.ID)
}

// worker carries what one job needs.
type worker struct {
	cfg    store.Config
	restic *restic.Client
	run    *store.Run

	phaseStart time.Time
	lastSave   time.Time
	meter      meter
	since      time.Time    // files older than this need no reading ahead
	known      store.Result // totals of the last backup, close enough to show progress with
	tally      *tally       // set while restic is saving, which then does not count itself
}

func (w *worker) phase(name string) {
	if name != "Saving" {
		w.tally = nil
	}
	w.run.Phase = name
	w.run.Progress = store.Progress{}
	w.phaseStart, w.meter = time.Now(), meter{}
	w.run.Save()
}

// progress records progress, at most about once a second.
func (w *worker) progress(p store.Progress) {
	w.run.Progress = p
	if time.Since(w.lastSave) > 900*time.Millisecond {
		w.lastSave = time.Now()
		w.run.Save()
	}
}

// follow turns restic's messages into progress and problems.
func (w *worker) follow(m restic.Message) {
	switch m.Type {
	case "status":
		p := m.ToProgress()
		if t := w.tally; t != nil {
			t.savedFiles.Store(p.FilesDone)
			p.FilesTotal, p.BytesTotal, p.Counting = max(p.FilesDone, t.files.Load()), max(p.BytesDone, t.bytes.Load()), !t.done.Load()
		}
		if p.Current == "" {
			p.Current = w.run.Progress.Current // restic often has nothing to show between small files
		}
		w.progress(w.meter.add(p, time.Now()))
	case "error":
		w.run.AddProblem(store.Problem{Path: m.Item, Message: explainFile(m.Error.Message)})
	case "summary":
		if m.SnapshotID != "" {
			w.run.Result = store.Result{Snapshot: m.SnapshotID, FilesNew: m.FilesNew, FilesChanged: m.FilesChanged,
				FilesTotal: m.TotalFilesProcessed, BytesTotal: m.TotalBytesProcessed, BytesAdded: m.DataAddedPacked}
		}
	}
}

// SkipArgs are restic's options for leaving things out.
func SkipArgs(rebuildable bool, own []string) []string {
	args := []string{}
	if rebuildable {
		args = append(args, "--exclude-caches")
		for _, p := range Rebuildable {
			args = append(args, "--iexclude="+p)
		}
	}
	for _, p := range own {
		if p = strings.TrimSpace(p); p != "" {
			args = append(args, "--iexclude="+escape(p))
		}
	}
	return args
}

// escape keeps [ ] in folder names from being read as a wildcard. * and ? still work as wildcards.
func escape(p string) string { return strings.ReplaceAll(p, "[", "[[]") }

const retryLock = "--retry-lock=10m"

func (w *worker) backup(ctx context.Context) error {
	f, ok := w.cfg.FolderByID(w.run.FolderID)
	if !ok {
		return errors.New("this folder is no longer in Restiback")
	}
	runs, err := store.Runs(0)
	if err != nil {
		return err
	}
	// Restic opens only files that changed since the last backup, so only those are worth reading ahead.
	if last := lastGood(f.ID, runs); last != nil {
		w.since, w.known = last.Started, last.Result
	}
	return w.save(ctx, f.Path, FolderTag(f.ID), f.SkipRebuildable, f.Skip, nil)
}

// save backs up one folder, trying again when the connection drops.
func (w *worker) save(ctx context.Context, path, tag string, rebuildable bool, own []string, each func(restic.Message)) error {
	if info, err := os.Stat(path); err != nil || !info.IsDir() {
		return fmt.Errorf("%w: %s", errFolderMissing, path)
	}
	// A list file, because restic would read [ ] in a folder name as a wildcard.
	list := filepath.Join(store.Dir(), "runs", w.run.ID+".list")
	if err := os.WriteFile(list, []byte(path), 0o600); err != nil {
		return err
	}
	defer os.Remove(list)
	args := append([]string{"backup", "--files-from-verbatim", list, "--tag", tag, retryLock, "--no-scan", "--read-concurrency=16"}, SkipArgs(rebuildable, own)...)
	if each != nil {
		args = append(args, "--verbose=2")
	}
	t := &tally{}
	if w.known.FilesTotal > 0 {
		t.files.Store(w.known.FilesTotal)
		t.bytes.Store(w.known.BytesTotal)
		t.done.Store(true)
	}
	looking, stop := context.WithCancel(ctx)
	defer stop()
	looked := make(chan struct{})
	go func() {
		defer close(looked)
		lookAhead(looking, path, newSkipRules(rebuildable, own), w.since, t)
	}()
	for try := 1; ; try++ {
		w.phase("Saving")
		w.tally = t
		w.run.Problems, w.run.ProblemCount = []store.Problem{}, 0
		err := w.restic.Stream(ctx, func(m restic.Message) {
			w.follow(m)
			if each != nil {
				each(m)
			}
		}, args...)
		switch code := restic.Code(err); {
		case code == 0 || code == restic.CodeIncomplete:
			t.savedFiles.Store(math.MaxInt64) // nothing left to read, only links to find
			<-looked
			saved := []string{path}
			for _, f := range w.cfg.Folders {
				saved = append(saved, f.Path)
			}
			w.run.Linked = groupLinks(t.links, saved)
			return nil
		case ctx.Err() != nil:
			return ctx.Err()
		// A rerun carries on from what already arrived.
		case try == 5 || code != 1 || !looksLikeConnection(err.Error()):
			return err
		}
		w.phase("Connection lost, trying again soon")
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(time.Duration(try) * 30 * time.Second):
		}
	}
}

// program is the running executable, used to recognise other Restiback processes.
func program() string {
	p, err := os.Executable()
	if err != nil {
		return "restiback.exe"
	}
	return p
}

func pathExists(p string) bool {
	_, err := os.Lstat(p)
	return err == nil
}

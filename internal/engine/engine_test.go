package engine

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/zalando/go-keyring"

	"github.com/nicholasyoannou/restiback/internal/platform"
	"github.com/nicholasyoannou/restiback/internal/restic"
	"github.com/nicholasyoannou/restiback/internal/store"
	"github.com/nicholasyoannou/restiback/internal/tools"
)

// setUp makes a real local backup in a temporary folder and returns the folder to back up.
func setUp(t *testing.T) (folder store.Folder, root string) {
	t.Helper()
	if tools.Find("restic") == "" {
		t.Skip("restic is not installed")
	}
	keyring.MockInit()
	dir := t.TempDir()
	t.Setenv("RESTIBACK_HOME", filepath.Join(dir, "home"))
	t.Setenv("RESTIC_CACHE_DIR", filepath.Join(dir, "cache"))
	root = filepath.Join(dir, "my [work] & more")
	put(t, filepath.Join(root, "app", "main.txt"), "one")
	put(t, filepath.Join(root, "app", ".env"), "S=1")
	put(t, filepath.Join(root, "app", "node_modules", "m.js"), "x")
	put(t, filepath.Join(root, "app", "target", "debug", "a.o"), "x")
	put(t, filepath.Join(root, "app", "target", "notes.txt"), "mine")
	put(t, filepath.Join(root, "app", "big.bin"), strings.Repeat("0123456789abcdef", 200_000))
	put(t, filepath.Join(root, "other", "o.txt"), "other")
	folder = store.Folder{ID: "f1", Name: "Work", Path: root, SkipRebuildable: true, Schedule: store.Schedule{Every: "daily", At: "12:00"}}
	platform.SetSecret(platform.SecretPassword, "test-only")
	if err := store.Update(func(c *store.Config) error {
		c.Storage = &store.Storage{Kind: "local", Address: filepath.Join(dir, "repo")}
		c.Folders = []store.Folder{folder}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	c, _ := store.Load()
	r, err := Client(c)
	if err != nil {
		t.Fatal(err)
	}
	if err := r.Output(context.Background(), nil, "init"); err != nil {
		t.Fatal(err)
	}
	return folder, root
}

func put(t *testing.T, file, text string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(file), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(file, []byte(text), 0o644); err != nil {
		t.Fatal(err)
	}
}

func do(t *testing.T, kind string, job store.Job, want string) *store.Run {
	t.Helper()
	run := store.NewRun(kind, kind)
	run.FolderID, run.Job = "f1", job
	Do(run)
	if run.Status != want {
		t.Fatalf("%s ended %s, want %s: %s (%s) %v", kind, run.Status, want, run.Error, run.Detail, run.Problems)
	}
	return run
}

func exists(p string) bool { _, err := os.Lstat(p); return err == nil }

func text(t *testing.T, p string) string {
	t.Helper()
	b, err := os.ReadFile(p)
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

func TestBackupAndRestore(t *testing.T) {
	folder, root := setUp(t)
	first := do(t, store.KindBackup, store.Job{}, store.StatusOK)
	if first.Result.FilesTotal != 5 {
		t.Errorf("saved %d files, want 5 (without node_modules and target/debug)", first.Result.FilesTotal)
	}
	put(t, filepath.Join(root, "app", "main.txt"), "two!")
	do(t, store.KindBackup, store.Job{}, store.StatusOK)

	c, _ := store.Load()
	versions, err := Versions(context.Background(), c, folder)
	if err != nil || len(versions) != 2 {
		t.Fatalf("versions: %v %v", versions, err)
	}
	inside := restic.SnapPath(root)
	if list, err := Browse(context.Background(), c, versions[0].Snapshot, inside); err != nil || len(list) != 2 || list[0].Name != "app" {
		t.Errorf("browse: %+v %v", list, err)
	}
	if found, err := Search(context.Background(), c, "", "MAIN.t"); err != nil || len(found) != 1 || found[0].Snapshot != versions[0].Snapshot || found[0].Size != 4 {
		t.Errorf("search should return the newest version once: %+v %v", found, err)
	}
	if d, err := Compare(context.Background(), c, versions[1].Snapshot, versions[0].Snapshot); err != nil || d.Changed != 1 || d.Added+d.Removed != 0 {
		t.Errorf("compare: %+v %v", d, err)
	}
	file := do(t, store.KindRestore, store.Job{Snapshot: first.Result.Snapshot, Path: inside + "/app/main.txt", IsFile: true, Target: filepath.Join(root, "app", "main.txt")}, store.StatusOK)
	if text(t, file.Result.Target) != "one" || text(t, filepath.Join(root, "app", "main.txt")) != "two!" {
		t.Error("restoring a file must bring back the old text and leave the current file alone")
	}
	dir := do(t, store.KindRestore, store.Job{Snapshot: first.Result.Snapshot, Path: inside + "/app", Target: filepath.Join(root, "app")}, store.StatusOK)
	if dir.Result.Target != filepath.Join(root, "app (restored)") || text(t, filepath.Join(dir.Result.Target, ".env")) != "S=1" {
		t.Errorf("folder restored to %s", dir.Result.Target)
	}
	do(t, store.KindRestoreTest, store.Job{}, store.StatusOK)
	do(t, store.KindRestore, store.Job{Snapshot: first.Result.Snapshot, Path: inside + "/nope.txt", IsFile: true, Target: filepath.Join(root, "nope.txt")}, store.StatusFailed)
}

func TestOffloadAndBringBack(t *testing.T) {
	_, root := setUp(t)
	app := filepath.Join(root, "app")
	os.Chmod(filepath.Join(app, ".env"), 0o444) // git marks its files read-only
	run := do(t, store.KindOffload, store.Job{Path: app}, store.StatusOK)
	if exists(app) || exists(app+".restiback-removing") {
		t.Fatal("the folder is still on this PC")
	}
	if run.Result.BytesFreed < 3_200_000 {
		t.Errorf("freed %d bytes", run.Result.BytesFreed)
	}

	// Expiry must never touch an offloaded copy.
	do(t, store.KindBackup, store.Job{}, store.StatusOK)
	do(t, store.KindCleanup, store.Job{}, store.StatusOK)
	c, _ := store.Load()
	list, err := Offloaded(context.Background(), c)
	if err != nil || len(list) != 1 || list[0].Path != app {
		t.Fatalf("offloaded: %+v %v", list, err)
	}
	do(t, store.KindRestore, store.Job{Snapshot: list[0].Snapshot, Path: list[0].SnapPath, Target: app}, store.StatusOK)
	if text(t, filepath.Join(app, "main.txt")) != "one" || text(t, filepath.Join(app, "target", "notes.txt")) != "mine" {
		t.Error("the folder came back different")
	}
	if exists(filepath.Join(app, "node_modules")) {
		t.Error("rebuildable folders should have been left out")
	}
}

func TestOffloadKeepsFolderWhenNotSafe(t *testing.T) {
	_, root := setUp(t)
	app := filepath.Join(root, "app")

	open, err := os.Open(filepath.Join(app, "main.txt"))
	if err != nil {
		t.Fatal(err)
	}
	run := do(t, store.KindOffload, store.Job{Path: app}, store.StatusFailed)
	open.Close()
	if !exists(filepath.Join(app, "main.txt")) || !strings.Contains(run.Error, "using this folder") {
		t.Errorf("a folder in use must stay: %s", run.Error)
	}

	// A copy that differs from the PC, or a file that was never saved, must block removal.
	c, _ := store.Load()
	r, _ := Client(c)
	w := &worker{cfg: c, restic: r, run: store.NewRun(store.KindOffload, "x")}
	if err := w.save(context.Background(), app, TagOffload, nil, nil); err != nil {
		t.Fatal(err)
	}
	checked, err := w.compare(context.Background(), w.run.Result.Snapshot, app)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := unchanged(app, checked, nil); err != nil {
		t.Errorf("identical folder rejected: %v", err)
	}
	put(t, filepath.Join(app, "new.txt"), "late")
	if _, err := unchanged(app, checked, nil); err == nil {
		t.Error("a file added after saving was not noticed")
	}
	os.Remove(filepath.Join(app, "new.txt"))
	put(t, filepath.Join(app, "main.txt"), "ONE")
	if _, err := w.compare(context.Background(), w.run.Result.Snapshot, app); err == nil {
		t.Error("a changed file passed the comparison")
	}

	for _, p := range []string{`C:\`, os.Getenv("SystemRoot"), filepath.Dir(store.Dir()), "relative", filepath.Join(root, "missing")} {
		if CheckOffload(c, p) == nil {
			t.Errorf("offloading %q must be refused", p)
		}
	}
}

func TestExpiryAndKeepForever(t *testing.T) {
	_, root := setUp(t)
	count := func() int {
		c, _ := store.Load()
		v, err := Versions(context.Background(), c, c.Folders[0])
		if err != nil {
			t.Fatal(err)
		}
		return len(v)
	}
	for _, text := range []string{"one", "two", "three"} {
		put(t, filepath.Join(root, "app", "main.txt"), text)
		do(t, store.KindBackup, store.Job{}, store.StatusOK)
	}
	store.Update(func(c *store.Config) error { c.Folders[0].KeepForever = true; return nil })
	do(t, store.KindCleanup, store.Job{}, store.StatusOK)
	if n := count(); n != 3 {
		t.Fatalf("keep forever left %d versions, want 3", n)
	}
	store.Update(func(c *store.Config) error { c.Folders[0].KeepForever = false; return nil })
	do(t, store.KindCleanup, store.Job{}, store.StatusOK)
	if n := count(); n != 2 { // restic keeps the newest of the day and the very first one
		t.Fatalf("three backups on one day should thin out to 2, got %d", n)
	}
}

func TestLockedFileIsReported(t *testing.T) {
	_, root := setUp(t)
	unlock := lockFile(t, filepath.Join(root, "app", "main.txt"))
	run := do(t, store.KindBackup, store.Job{}, store.StatusPartial)
	unlock()
	if run.ProblemCount != 1 || run.Problems[0].Message != "In use by another program" || !strings.HasSuffix(run.Problems[0].Path, "main.txt") {
		t.Errorf("problems: %+v", run.Problems)
	}
}

func TestCancelAndErrors(t *testing.T) {
	setUp(t)
	run := store.NewRun(store.KindBackup, "x")
	run.FolderID = "f1"
	run.Save()
	store.RequestCancel(run.ID)
	lock := store.WorkLock() // holds the queue so the cancel arrives while waiting
	lock.Lock()
	Do(run)
	lock.Unlock()
	if run.Status != store.StatusCancelled {
		t.Errorf("status %s, want cancelled", run.Status)
	}
	platform.SetSecret(platform.SecretPassword, "wrong")
	if bad := do(t, store.KindBackup, store.Job{}, store.StatusFailed); bad.Error != "The backup password is wrong." {
		t.Errorf("error: %s", bad.Error)
	}
	if got := Explain(errors.New("ssh: connect to host x port 23: Connection timed out")); !strings.Contains(got, "connection") {
		t.Error(got)
	}
}

func TestDue(t *testing.T) {
	day := func(d, h, m int) time.Time { return time.Date(2026, 12, d, h, m, 0, 0, time.Local) } // the 28th is a Monday
	daily := store.Schedule{Every: "daily", At: "12:00"}
	weekly := store.Schedule{Every: "weekly", At: "09:30", Weekday: 0}
	run := func(at time.Time, status string) []store.Run {
		return []store.Run{{Kind: store.KindBackup, FolderID: "f", Started: at, Status: status}}
	}
	for _, c := range []struct {
		name string
		s    store.Schedule
		runs []store.Run
		now  time.Time
		want bool
	}{
		{"never ran", daily, nil, day(28, 8, 0), true},
		{"before today's time", daily, run(day(27, 12, 1), store.StatusOK), day(28, 11, 59), false},
		{"at today's time", daily, run(day(27, 12, 1), store.StatusOK), day(28, 12, 0), true},
		{"done today", daily, run(day(28, 12, 1), store.StatusOK), day(28, 20, 0), false},
		{"PC was off for days", daily, run(day(24, 12, 1), store.StatusOK), day(28, 9, 0), true},
		{"just failed", daily, run(day(28, 12, 0), store.StatusFailed), day(28, 12, 30), false},
		{"failed an hour ago", daily, run(day(28, 12, 0), store.StatusFailed), day(28, 13, 0), true},
		{"cancelled by the user", daily, run(day(28, 12, 0), store.StatusCancelled), day(28, 15, 0), false},
		{"weekly, wrong day", weekly, run(day(27, 9, 31), store.StatusOK), day(28, 10, 0), false},
		{"weekly, Sunday", weekly, run(day(20, 9, 31), store.StatusOK), day(27, 9, 30), true},
		{"hourly", store.Schedule{Every: "hourly"}, run(day(28, 9, 59), store.StatusOK), day(28, 10, 0), true},
		{"manual", store.Schedule{Every: "manual"}, nil, day(28, 10, 0), false},
	} {
		if got := due(store.Folder{ID: "f", Schedule: c.s}, c.runs, c.now); got != c.want {
			t.Errorf("%s: due = %v, want %v", c.name, got, c.want)
		}
	}
	if n := Next(daily, day(28, 13, 0)); !n.Equal(day(29, 12, 0)) {
		t.Errorf("next daily run at %v", n)
	}
}

func TestMeter(t *testing.T) {
	var m meter
	start := time.Now()
	at := func(sec int, done, total int64) store.Progress {
		return m.add(store.Progress{BytesDone: done * 1000, BytesTotal: total * 1000, Percent: float64(done) / float64(total)}, start.Add(time.Duration(sec)*time.Second))
	}
	at(0, 0, 1000)
	if p := at(5, 900, 2000); !p.Counting || p.Percent != 0 || p.SecondsLeft != 0 {
		t.Errorf("while the total grows there must be no percentage or time left: %+v", p)
	}
	if p := at(16, 1000, 2000); p.Counting || p.Percent != 0.5 || p.SecondsLeft == 0 {
		t.Errorf("after the total settles: %+v", p)
	}
	at(300, 1010, 2000)
	if p := at(400, 1110, 2000); p.BytesPerSec > 1000 || p.SecondsLeft < 400 {
		t.Errorf("an old burst must not count towards the speed now: %+v", p)
	}
}

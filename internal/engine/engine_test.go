package engine

import (
	"context"
	"errors"
	"fmt"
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

func TestOffloadBigProject(t *testing.T) {
	folder, root := setUp(t)
	big := filepath.Join(root, "many [files]")
	for i := range compareFiles + 5 {
		put(t, filepath.Join(big, fmt.Sprint(i%40), fmt.Sprint(i, ".txt")), fmt.Sprint("text ", i))
	}
	put(t, filepath.Join(big, "package.json"), "{}")
	put(t, filepath.Join(big, "node_modules", "m.js"), "x")
	run := do(t, store.KindOffload, store.Job{Path: big}, store.StatusOK)
	if exists(big) || exists(big+".restiback-removing") {
		t.Fatal("the folder is still on this PC")
	}
	do(t, store.KindRestore, store.Job{Snapshot: run.Result.Snapshot, Path: restic.SnapPath(big), Target: big}, store.StatusOK)
	if got := text(t, filepath.Join(big, "7", "1967.txt")); got != "text 1967" {
		t.Errorf("came back as %q", got)
	}

	// Damaged data in the storage must be found, and the folder must stay.
	packs, _ := filepath.Glob(filepath.Join(filepath.Dir(folder.Path), "repo", "data", "*", "*"))
	for _, p := range packs {
		os.Chmod(p, 0o644)
		b, _ := os.ReadFile(p)
		b[len(b)/2] ^= 1
		os.WriteFile(p, b, 0o644)
	}
	do(t, store.KindOffload, store.Job{Path: big}, store.StatusFailed)
	if !exists(filepath.Join(big, "7", "1967.txt")) {
		t.Fatal("the folder was removed although its copy is damaged")
	}
}

func TestReadsCheckProgress(t *testing.T) {
	for line, want := range map[string]string{
		"[0:26] 60.00%  3 / 5 packs":        "60.00",
		"[1:02:03] 7.25%  112 / 1544 packs": "7.25",
		"[0:00] 100.00%  1 / 1 snapshots":   "",
		"no errors were found":              "",
	} {
		got := ""
		if m := packsDone.FindStringSubmatch(line); m != nil {
			got = m[1]
		}
		if got != want {
			t.Errorf("%q: got %q, want %q", line, got, want)
		}
	}
}

func TestListedNoticesChanges(t *testing.T) {
	_, root := setUp(t)
	app := filepath.Join(root, "app")
	c, _ := store.Load()
	r, _ := Client(c)
	w := &worker{cfg: c, restic: r, run: store.NewRun(store.KindOffload, "x")}
	w.run.Save()
	if err := w.save(context.Background(), app, TagOffload, false, nil, nil); err != nil {
		t.Fatal(err)
	}
	files, err := w.listed(context.Background(), w.run.Result.Snapshot, app)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := unchanged(app, files, nil); err != nil {
		t.Errorf("identical folder rejected: %v", err)
	}
	put(t, filepath.Join(app, "main.txt"), "ONE") // same size, other time
	if _, err := unchanged(app, files, nil); err == nil {
		t.Error("a file changed after saving was not noticed")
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
	if err := w.save(context.Background(), app, TagOffload, false, nil, nil); err != nil {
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

// A file that another program has locked must be saved correctly or reported, but never be missing without a word.
// Restic can read some locked files when it runs as administrator.
func TestLockedFileIsSavedOrReported(t *testing.T) {
	_, root := setUp(t)
	file := filepath.Join(root, "app", "main.txt")
	run := store.NewRun(store.KindBackup, "x")
	run.FolderID = "f1"
	func() {
		defer lockFile(t, file)()
		Do(run)
	}()
	switch run.Status {
	case store.StatusPartial:
		if run.ProblemCount != 1 || run.Problems[0].Message != "In use by another program" || !strings.HasSuffix(run.Problems[0].Path, "main.txt") {
			t.Errorf("problems: %+v", run.Problems)
		}
	case store.StatusOK:
		back := do(t, store.KindRestore, store.Job{Snapshot: run.Result.Snapshot, Path: restic.SnapPath(root) + "/app/main.txt", IsFile: true, Target: file}, store.StatusOK)
		if got := text(t, back.Result.Target); got != "one" {
			t.Errorf("the locked file was saved as %q", got)
		}
	default:
		t.Errorf("backup ended %s: %s", run.Status, run.Detail)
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
		{"cut off by a shutdown", daily, []store.Run{{Kind: store.KindBackup, FolderID: "f", Started: day(28, 12, 0), Status: store.StatusFailed, Detail: interrupted}}, day(28, 12, 20), true},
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
	const files, bytes = 1_000_000, 100e9
	var m meter
	start := time.Now()
	add := func(sec int, f, b int64, counting bool) store.Progress {
		return m.add(store.Progress{FilesDone: f, BytesDone: b, FilesTotal: files, BytesTotal: bytes, Counting: counting}, start.Add(time.Duration(sec)*time.Second))
	}
	if p := add(0, 0, 0, true); p.Percent != 0 || p.SecondsLeft != 0 {
		t.Errorf("no percentage or time left while counting: %+v", p)
	}
	// An hour of tiny files at 100 a second, then big files at 5 MB/s.
	var p store.Progress
	last := 0.0
	step := func(sec int, f, b int64) {
		if p = add(sec, f, b, false); p.Percent < last {
			t.Fatalf("the bar went backwards at %d s: %v after %v", sec, p.Percent, last)
		}
		last = p.Percent
	}
	for s := 10; s <= 3600; s += 10 {
		step(s, int64(s)*100, int64(s)*100*1000)
	}
	if p.FilesPerSec != 100 || p.SecondsLeft < 6*3600 || p.SecondsLeft > 20*3600 {
		t.Errorf("tiny files must not make the big ones look endless: %d files/s, %.1f h left", p.FilesPerSec, float64(p.SecondsLeft)/3600)
	}
	for s := 10; s <= 3600; s += 10 {
		step(3600+s, 360_000, 360e6+int64(s)*5e6)
	}
	want := float64(files-360_000)/100 + (bytes-360e6-3600*5e6)/5e6
	if got := float64(p.SecondsLeft); got < want*0.8 || got > want*1.2 {
		t.Errorf("after an hour of each: %.1f h left, want about %.1f", got/3600, want/3600)
	}
}

func TestMeterAfterResuming(t *testing.T) {
	var m meter
	start := time.Now()
	var p store.Progress
	add := func(sec int, files, bytes float64) {
		p = m.add(store.Progress{FilesDone: int64(files), BytesDone: int64(bytes), FilesTotal: 1_000_000, BytesTotal: 180e9}, start.Add(time.Duration(sec)*time.Second))
	}
	add(0, 0, 0)
	for s := 10; s <= 60; s += 10 { // already in the storage: 25 MB/s
		add(s, float64(s)*20, float64(s)*25e6)
	}
	for s := 10; s <= 3600; s += 10 { // then new small files: 40 a second, 2 MB/s
		add(60+s, 1200+float64(s)*40, 1.5e9+float64(s)*2e6)
	}
	if h := float64(p.SecondsLeft) / 3600; h < 12 {
		t.Errorf("a quick start must not hide a long rest: %.1f h left", h)
	}
}

func TestLookAheadCountsLikeRestic(t *testing.T) {
	_, root := setUp(t)
	put(t, filepath.Join(root, "app", "cache", "CACHEDIR.TAG"), cacheTag)
	put(t, filepath.Join(root, "app", "cache", "big.bin"), "x")
	put(t, filepath.Join(root, "not a cache", "CACHEDIR.TAG"), "something else")
	put(t, filepath.Join(root, "Videos [old]", "a.mp4"), "x")
	put(t, filepath.Join(root, "docs", "a.ISO"), "x")
	put(t, filepath.Join(root, "docs", "private", "b.txt"), "x")
	put(t, filepath.Join(root, "docs", "a", "keep.txt"), "kept")
	skip := []string{"*.iso", filepath.Join(root, "Videos [old]"), "docs/private", " "}
	store.Update(func(c *store.Config) error { c.Folders[0].Skip = skip; return nil })
	run := do(t, store.KindBackup, store.Job{}, store.StatusOK)
	var n tally
	lookAhead(context.Background(), root, newSkipRules(true, skip), time.Time{}, &n)
	if !n.done.Load() || n.files.Load() != run.Result.FilesTotal || n.bytes.Load() != run.Result.BytesTotal {
		t.Errorf("counted %d files and %d bytes, restic saved %d and %d", n.files.Load(), n.bytes.Load(), run.Result.FilesTotal, run.Result.BytesTotal)
	}
	if run.Result.FilesTotal != 5+3 {
		t.Errorf("restic saved %d files, want 8", run.Result.FilesTotal)
	}
}

func TestLookAheadSkipsWhatResticHasDone(t *testing.T) {
	root := t.TempDir()
	for i := range 10 {
		put(t, filepath.Join(root, string(rune('a'+i)), "f.txt"), "x")
	}
	var behind tally
	behind.savedFiles.Store(7)
	lookAhead(context.Background(), root, skipRules{}, time.Time{}, &behind)
	if n := behind.read.Load(); n != 3 {
		t.Errorf("read %d files ahead, want only the 3 restic has not done", n)
	}

	// One huge file must not stop the reader from getting to the small ones after it.
	huge, err := os.Create(filepath.Join(root, "e", "huge.bin"))
	if err != nil {
		t.Fatal(err)
	}
	huge.Truncate(leadBytes * 2)
	huge.Close()
	var all tally
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	lookAhead(ctx, root, skipRules{}, time.Time{}, &all)
	if n := all.read.Load(); n != 10 || ctx.Err() != nil {
		t.Errorf("read %d of 10 small files around a huge one: %v", n, ctx.Err())
	}

	var later tally
	lookAhead(context.Background(), root, skipRules{}, time.Now().Add(time.Hour), &later)
	if n := later.read.Load(); n != 0 {
		t.Errorf("read %d files that did not change", n)
	}
}

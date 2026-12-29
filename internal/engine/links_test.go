package engine

import (
	"context"
	"math"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"testing"
	"time"

	"github.com/nicholasyoannou/restiback/internal/store"
)

// link makes a junction, which needs no administrator rights.
func link(t *testing.T, at, to string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(at), 0o755); err != nil {
		t.Fatal(err)
	}
	if out, err := exec.Command("cmd", "/c", "mklink", "/J", at, to).CombinedOutput(); err != nil {
		t.Fatalf("mklink: %v %s", err, out)
	}
}

func TestBackupReportsLinkedFolders(t *testing.T) {
	folder, root := setUp(t)
	elsewhere := t.TempDir()
	shared, alone := filepath.Join(elsewhere, "shared"), filepath.Join(elsewhere, "one", "alone")
	for _, n := range []string{"a", "b", "c"} {
		put(t, filepath.Join(shared, n, "f.txt"), n)
		link(t, filepath.Join(root, "app", "out", n), filepath.Join(shared, n))
	}
	put(t, filepath.Join(alone, "f.txt"), "x")
	link(t, filepath.Join(root, "zz"), alone)
	link(t, filepath.Join(root, "inside"), filepath.Join(root, "other"))             // saved where it really is
	link(t, filepath.Join(root, "app", "node_modules", "pkg"), filepath.Join(alone)) // left out anyway
	gone := filepath.Join(elsewhere, "gone")
	os.Mkdir(gone, 0o755)
	link(t, filepath.Join(root, "broken"), gone)
	os.Remove(gone)

	run := do(t, store.KindBackup, store.Job{}, store.StatusOK)
	if run.Result.FilesTotal != 5 {
		t.Errorf("restic saved %d files, want 5: it is not expected to follow links", run.Result.FilesTotal)
	}
	want := []store.Linked{
		{Path: alone, Links: 1, At: filepath.Join(root, "zz")},
		{Path: shared, Links: 3, At: filepath.Join(root, "app", "out", "a")},
	}
	if !reflect.DeepEqual(run.Linked, want) {
		t.Fatalf("linked folders:\n%+v\nwant\n%+v", run.Linked, want)
	}

	c, _ := store.Load()
	do(t, store.KindBackup, store.Job{}, store.StatusOK) // the reader finds them again when no file has changed
	runs, _ := store.Runs(0)
	if got := NotSaved(folder, runs, c); len(got) != 2 {
		t.Errorf("both should be shown: %+v", got)
	}
	folder.LeftOut = []string{alone}
	c.Folders = append(c.Folders, store.Folder{ID: "f2", Path: elsewhere + `\SHARED`})
	if got := NotSaved(folder, runs, c); len(got) != 0 {
		t.Errorf("one is backed up now and the other was left out by the user, but got %+v", got)
	}
	if got := NotSaved(folder, nil, c); len(got) != 0 {
		t.Errorf("no backup yet: %+v", got)
	}
}

// Restic can finish while the reader is still on its way. The links after that point count too.
func TestLinksAreFoundAfterResticIsDone(t *testing.T) {
	root, to := t.TempDir(), t.TempDir()
	put(t, filepath.Join(root, "a.txt"), "x")
	link(t, filepath.Join(root, "z"), to)
	var n tally
	n.savedFiles.Store(math.MaxInt64)
	lookAhead(context.Background(), root, skipRules{}, time.Time{}, &n)
	if len(n.links) != 1 || n.links[0].to != to || n.read.Load() != 0 {
		t.Errorf("links %+v, read %d files", n.links, n.read.Load())
	}
}

func TestGroupLinks(t *testing.T) {
	home, _ := os.UserHomeDir()
	root := filepath.Join(home, "Documents", "projects")
	for name, c := range map[string]struct{ to, want []string }{
		"siblings share a folder":           {[]string{`D:\x\out\a`, `D:\x\out\b`, `D:\x\out\b\deep`}, []string{`D:\x\out`}},
		"the same folder twice":             {[]string{`D:\x\out\a`, `d:\X\out\A`}, []string{`D:\x\out\a`}},
		"not a whole drive":                 {[]string{`D:\a`, `D:\b`}, []string{`D:\a`, `D:\b`}},
		"not everything the user has":       {[]string{filepath.Join(home, "a"), filepath.Join(home, "b")}, []string{filepath.Join(home, "a"), filepath.Join(home, "b")}},
		"not a folder around the backed-up": {[]string{filepath.Join(home, "Documents", "a"), filepath.Join(home, "Documents", "b")}, []string{filepath.Join(home, "Documents", "a"), filepath.Join(home, "Documents", "b")}},
	} {
		links := []linkTo{}
		for _, to := range c.to {
			links = append(links, linkTo{at: root + `\l`, to: to})
		}
		got, n := []string{}, 0
		for _, l := range groupLinks(links, []string{root}) {
			got = append(got, l.Path)
			n += l.Links
		}
		if !reflect.DeepEqual(got, c.want) || n != len(c.to) {
			t.Errorf("%s: got %v with %d links, want %v", name, got, n, c.want)
		}
	}
}

func TestRealFolder(t *testing.T) {
	dir := t.TempDir()
	real := filepath.Join(dir, "real")
	os.Mkdir(real, 0o755)
	link(t, filepath.Join(dir, "one"), real)
	link(t, filepath.Join(dir, "two"), filepath.Join(dir, "one"))
	for at, want := range map[string]string{"real": real, "one": real, "two": real, "nothing": ""} {
		if got := RealFolder(filepath.Join(dir, at)); got != want {
			t.Errorf("%s leads to %q, want %q", at, got, want)
		}
	}
}

package space

import (
	"os"
	"os/exec"
	"path/filepath"
	"testing"

	"github.com/nicholasyoannou/restiback/internal/platform"
)

func put(t *testing.T, file string) {
	t.Helper()
	os.MkdirAll(filepath.Dir(file), 0o755)
	if err := os.WriteFile(file, []byte("12345"), 0o644); err != nil {
		t.Fatal(err)
	}
}

func TestScanAndDelete(t *testing.T) {
	root := t.TempDir()
	put(t, filepath.Join(root, "web", "package.json"))
	put(t, filepath.Join(root, "web", "src", "a.js"))
	put(t, filepath.Join(root, "web", "node_modules", "x", "node_modules", "y.js"))
	put(t, filepath.Join(root, "notes", "node_modules", "mine.txt")) // no package.json: someone's own folder
	put(t, filepath.Join(root, "notes", "target", "goals.txt"))

	r := Scan([]string{root}, func(int, int) {})
	if len(r.Projects) != 2 || len(r.Junk) != 1 || r.Junk[0].Path != filepath.Join(root, "web", "node_modules") {
		t.Fatalf("%+v", r)
	}
	// A link inside, as pnpm makes them, must go without taking what it points to.
	precious := filepath.Join(root, "notes", "node_modules")
	if out, err := exec.Command("cmd", "/c", "mklink", "/J", filepath.Join(r.Junk[0].Path, "link"), precious).CombinedOutput(); err != nil {
		t.Fatalf("%v: %s", err, out)
	}
	os.Chmod(filepath.Join(r.Junk[0].Path, "x", "node_modules", "y.js"), 0o444)
	aside, err := SetAside(r.Junk[0].Path)
	if err != nil {
		t.Fatal(err)
	}
	if again := Scan([]string{root}, func(int, int) {}); len(again.Junk) != 1 || again.Junk[0].Path != aside {
		t.Errorf("a removal that was cut off must be offered again: %+v", again.Junk)
	}
	if err := platform.RemoveTree(aside, func(int64) {}); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(aside); err == nil {
		t.Error("the folder set aside is still there")
	}
	if _, err := os.Stat(filepath.Join(precious, "mine.txt")); err != nil {
		t.Error("deleting a link also deleted what it points to")
	}
	if _, err := os.Stat(filepath.Join(root, "web", "node_modules")); err == nil {
		t.Error("node_modules is still there")
	}
	for _, keep := range []string{filepath.Join(root, "notes", "node_modules"), filepath.Join(root, "notes", "target"), filepath.Join(root, "web", "src"), root} {
		if _, err := SetAside(keep); err == nil {
			t.Errorf("%s must not be deletable", keep)
		}
		if _, err := os.Stat(keep); err != nil {
			t.Errorf("%s is gone", keep)
		}
	}
}

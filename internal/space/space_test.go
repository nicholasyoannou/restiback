package space

import (
	"os"
	"path/filepath"
	"testing"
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
	if err := Delete(r.Junk[0].Path); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(root, "web", "node_modules")); err == nil {
		t.Error("node_modules is still there")
	}
	for _, keep := range []string{filepath.Join(root, "notes", "node_modules"), filepath.Join(root, "notes", "target"), filepath.Join(root, "web", "src"), root} {
		if Delete(keep) == nil {
			t.Errorf("%s must not be deletable", keep)
		}
		if _, err := os.Stat(keep); err != nil {
			t.Errorf("%s is gone", keep)
		}
	}
}

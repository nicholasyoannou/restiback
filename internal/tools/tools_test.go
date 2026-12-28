package tools

import (
	"context"
	"os"
	"path/filepath"
	"testing"
)

// TestGetDownloadsRestic needs internet. Use -short to leave it out.
func TestGetDownloadsRestic(t *testing.T) {
	if testing.Short() {
		t.Skip("needs internet")
	}
	home := t.TempDir()
	t.Setenv("RESTIBACK_HOME", home)
	t.Setenv("PATH", filepath.Join(os.Getenv("SystemRoot"), "System32")) // a PC without restic
	if p := Find("restic"); p != "" {
		t.Fatalf("found %s before downloading", p)
	}
	p, err := Get(context.Background(), "restic")
	if err != nil {
		t.Fatal(err)
	}
	if filepath.Dir(p) != filepath.Join(home, "bin") || Find("restic") != p {
		t.Errorf("restic is at %s", p)
	}

	d := resticDownloads["windows/amd64"]
	d.sha256 = "00" + d.sha256[2:]
	if _, err := fetch(context.Background(), d); err == nil {
		t.Error("a download with another checksum must be refused")
	}
}

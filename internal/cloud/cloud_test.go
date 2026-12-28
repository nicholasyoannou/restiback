package cloud

import (
	"bytes"
	"context"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/nicholasyoannou/restiback/internal/platform"
	"github.com/nicholasyoannou/restiback/internal/sshsetup"
	"github.com/nicholasyoannou/restiback/internal/sshtest"
	"github.com/nicholasyoannou/restiback/internal/store"
	"github.com/nicholasyoannou/restiback/internal/tools"
)

func TestDrive(t *testing.T) {
	letters := platform.FreeDriveLetters()
	if !platform.WinFspInstalled() || tools.Find("rclone") == "" || len(letters) == 0 {
		t.Skip("needs WinFsp, rclone and a free drive letter")
	}
	dir := t.TempDir()
	home := filepath.Join(dir, "server")
	os.MkdirAll(home, 0o755)
	t.Setenv("RESTIBACK_HOME", filepath.Join(dir, "home"))
	port, _ := sshtest.Serve(t, home)
	s, err := sshsetup.Setup("127.0.0.1", port, "me", "login")
	if err != nil {
		t.Fatal(err)
	}
	const remote = "drives/My videos"
	if err := CreateFolder(*s, remote); err != nil {
		t.Fatal(err)
	}
	c := store.Config{Storage: &store.Storage{SSH: s}, Settings: store.Settings{DriveCacheGB: 1}}
	d := store.CloudDrive{ID: "d1", Name: "My videos", RemotePath: remote, Letter: letters[len(letters)-1]}
	if err := Connect(context.Background(), c, d); err != nil {
		t.Fatal(err)
	}
	defer Disconnect(d)
	want := bytes.Repeat([]byte("film"), 300_000)
	if err := os.WriteFile(d.Letter+`\clip.bin`, want, 0o644); err != nil {
		t.Fatal(err)
	}
	if err := Disconnect(d); err != ErrUploading {
		t.Errorf("disconnecting before the upload must be refused, got %v", err)
	}
	for start := time.Now(); State(d).Uploading > 0; time.Sleep(200 * time.Millisecond) {
		if time.Since(start) > 40*time.Second {
			t.Fatal("the upload did not finish")
		}
	}
	if got, err := os.ReadFile(filepath.Join(home, "drives", "My videos", "clip.bin")); err != nil || !bytes.Equal(got, want) {
		t.Errorf("the file did not reach the server: %v", err)
	}
	if err := Disconnect(d); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(d.Letter + `\`); err == nil {
		t.Error("the drive is still there")
	}
}

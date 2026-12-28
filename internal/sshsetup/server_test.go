package sshsetup

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"golang.org/x/crypto/ssh/knownhosts"

	"github.com/nicholasyoannou/restiback/internal/restic"
	"github.com/nicholasyoannou/restiback/internal/sshtest"
	"github.com/nicholasyoannou/restiback/internal/tools"
)

func TestSetupThenResticWithoutPassword(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "with space")
	home := filepath.Join(dir, "server")
	os.MkdirAll(filepath.Join(home, ".ssh"), 0o755)
	old := "ssh-ed25519 AAAAexisting someone" // no newline at the end
	os.WriteFile(filepath.Join(home, ".ssh", "authorized_keys"), []byte(old), 0o644)
	t.Setenv("RESTIBACK_HOME", filepath.Join(dir, "home"))
	t.Setenv("RESTIC_CACHE_DIR", filepath.Join(dir, "cache"))
	port, changeIdentity := sshtest.Serve(t, home)

	if _, err := Setup("127.0.0.1", port, "me", "nope"); err == nil {
		t.Fatal("a wrong password was accepted")
	}
	s, err := Setup("127.0.0.1", port, "me", "login")
	if err != nil {
		t.Fatal(err)
	}
	keys, _ := os.ReadFile(filepath.Join(home, ".ssh", "authorized_keys"))
	if lines := strings.Split(strings.TrimSpace(string(keys)), "\n"); len(lines) != 2 || lines[0] != old {
		t.Errorf("existing keys must stay: %q", keys)
	}

	bin := tools.Find("restic")
	if bin == "" {
		t.Skip("restic is not installed")
	}
	r := &restic.Client{Bin: bin, Global: restic.Option("sftp.command", s.Command()),
		Env: []string{"RESTIC_PASSWORD=test-only", "RESTIC_REPOSITORY=sftp:me@127.0.0.1:repo"}}
	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
	defer cancel()
	if err := r.Output(ctx, nil, "init"); err != nil {
		t.Fatalf("restic over ssh: %v", err)
	}

	changeIdentity()
	var mismatch *knownhosts.KeyError
	if _, err := Dial(*s); !errors.As(err, &mismatch) {
		t.Errorf("a server with another identity must be refused, got %v", err)
	}
	if err := r.Output(ctx, nil, "snapshots"); err == nil {
		t.Error("restic connected to a server with another identity")
	}
}

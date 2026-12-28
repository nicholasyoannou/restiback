package sshsetup

import (
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"errors"
	"net"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/pkg/sftp"
	"golang.org/x/crypto/ssh"
	"golang.org/x/crypto/ssh/knownhosts"

	"github.com/nicholasyoannou/restiback/internal/restic"
	"github.com/nicholasyoannou/restiback/internal/tools"
)

// serve runs a small SFTP server that accepts one password, and the keys in home/.ssh/authorized_keys.
func serve(t *testing.T, home string) (port int, changeIdentity func()) {
	t.Helper()
	config := &ssh.ServerConfig{
		PasswordCallback: func(_ ssh.ConnMetadata, p []byte) (*ssh.Permissions, error) {
			if string(p) == "login" {
				return nil, nil
			}
			return nil, errors.New("wrong password")
		},
		PublicKeyCallback: func(_ ssh.ConnMetadata, key ssh.PublicKey) (*ssh.Permissions, error) {
			b, _ := os.ReadFile(filepath.Join(home, ".ssh", "authorized_keys"))
			if strings.Contains(string(b), strings.TrimSpace(string(ssh.MarshalAuthorizedKey(key)))) {
				return nil, nil
			}
			return nil, errors.New("unknown key")
		},
	}
	identity := func() ssh.Signer {
		_, k, _ := ed25519.GenerateKey(rand.Reader)
		s, _ := ssh.NewSignerFromKey(k)
		return s
	}
	config.AddHostKey(identity())
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { l.Close() })
	go func() {
		for {
			c, err := l.Accept()
			if err != nil {
				return
			}
			go func() {
				_, channels, requests, err := ssh.NewServerConn(c, config)
				if err != nil {
					return
				}
				go ssh.DiscardRequests(requests)
				for n := range channels {
					ch, reqs, err := n.Accept()
					if err != nil {
						return
					}
					go func() {
						for r := range reqs {
							ok := r.Type == "subsystem" && strings.HasSuffix(string(r.Payload), "sftp")
							r.Reply(ok, nil)
							if ok {
								s, _ := sftp.NewServer(ch, sftp.WithServerWorkingDirectory(home))
								go func() { s.Serve(); ch.Close() }()
							}
						}
					}()
				}
			}()
		}
	}()
	return l.Addr().(*net.TCPAddr).Port, func() { config.AddHostKey(identity()) }
}

func TestSetupThenResticWithoutPassword(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "with space")
	home := filepath.Join(dir, "server")
	os.MkdirAll(filepath.Join(home, ".ssh"), 0o755)
	old := "ssh-ed25519 AAAAexisting someone" // no newline at the end
	os.WriteFile(filepath.Join(home, ".ssh", "authorized_keys"), []byte(old), 0o644)
	t.Setenv("RESTIBACK_HOME", filepath.Join(dir, "home"))
	t.Setenv("RESTIC_CACHE_DIR", filepath.Join(dir, "cache"))
	port, changeIdentity := serve(t, home)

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
	r := &restic.Client{Bin: bin, Global: []string{"-o", "sftp.command=" + s.Command()},
		Env: []string{"RESTIC_PASSWORD=test-only", "RESTIC_REPOSITORY=sftp:me@127.0.0.1:" + filepath.ToSlash(filepath.Join(home, "repo"))}}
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

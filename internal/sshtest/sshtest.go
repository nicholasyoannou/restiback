// Package sshtest is a small SFTP server for tests.
package sshtest

import (
	"crypto/ed25519"
	"crypto/rand"
	"errors"
	"net"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/pkg/sftp"
	"golang.org/x/crypto/ssh"
)

// Serve runs a small SFTP server that accepts one password, and the keys in home/.ssh/authorized_keys.
func Serve(t *testing.T, home string) (port int, changeIdentity func()) {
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

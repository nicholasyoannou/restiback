// Package sshsetup connects to an SFTP server with a password once, and sets up a key so the
// password is not needed again.
package sshsetup

import (
	"bytes"
	"crypto/ed25519"
	"crypto/rand"
	"encoding/pem"
	"errors"
	"fmt"
	"io"
	"net"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/pkg/sftp"
	"golang.org/x/crypto/ssh"
	"golang.org/x/crypto/ssh/knownhosts"

	"github.com/nicholasyoannou/restiback/internal/platform"
	"github.com/nicholasyoannou/restiback/internal/store"
)

var safeName = regexp.MustCompile(`^[A-Za-z0-9_][A-Za-z0-9._@-]*$`)

// Check refuses host and user names that could be read as options or extra words on a command line.
func Check(host, user string, port int) error {
	if !safeName.MatchString(host) && net.ParseIP(host) == nil {
		return errors.New("this does not look like a server address")
	}
	if !safeName.MatchString(user) {
		return errors.New("this does not look like a user name")
	}
	if port < 1 || port > 65535 {
		return errors.New("the port must be between 1 and 65535")
	}
	return nil
}

// Setup logs in with the password, remembers the server's identity and installs a new key.
func Setup(host string, port int, user, password string) (*store.SSH, error) {
	if err := Check(host, user, port); err != nil {
		return nil, err
	}
	dir := filepath.Join(store.Dir(), "ssh")
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return nil, err
	}
	s := &store.SSH{Host: host, Port: port, User: user, KeyFile: filepath.Join(dir, "key-"+store.NewID()), KnownHosts: filepath.Join(dir, "known_hosts")}

	var identity ssh.PublicKey
	client, err := ssh.Dial("tcp", net.JoinHostPort(host, strconv.Itoa(port)), &ssh.ClientConfig{
		User: user,
		Auth: []ssh.AuthMethod{ssh.Password(password), ssh.KeyboardInteractive(func(_, _ string, questions []string, _ []bool) ([]string, error) {
			answers := make([]string, len(questions))
			for i := range answers {
				answers[i] = password
			}
			return answers, nil
		})},
		// First contact: there is nothing to compare with yet. Every later connection must match this key.
		HostKeyCallback: func(_ string, _ net.Addr, key ssh.PublicKey) error { identity = key; return nil },
		Timeout:         20 * time.Second,
	})
	if err != nil {
		return nil, err
	}
	defer client.Close()

	public, private, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		return nil, err
	}
	block, err := ssh.MarshalPrivateKey(private, "restiback")
	if err != nil {
		return nil, err
	}
	if err := os.WriteFile(s.KeyFile, pem.EncodeToMemory(block), 0o600); err != nil {
		return nil, err
	}
	if err := platform.Protect(s.KeyFile); err != nil {
		return nil, err
	}
	key, err := ssh.NewPublicKey(public)
	if err != nil {
		return nil, err
	}
	files, err := sftp.NewClient(client)
	if err != nil {
		return nil, err
	}
	defer files.Close()
	if err := authorize(files, append(bytes.TrimSpace(ssh.MarshalAuthorizedKey(key)), " restiback\n"...)); err != nil {
		return nil, fmt.Errorf("could not save the key on the server: %w", err)
	}
	if err := remember(s, identity); err != nil {
		return nil, err
	}
	check, err := Dial(*s)
	if err != nil {
		return nil, fmt.Errorf("the server did not accept the new key: %w", err)
	}
	return s, check.Close()
}

func authorize(files *sftp.Client, line []byte) error {
	const dir = ".ssh"
	if _, err := files.Stat(dir); err != nil {
		if err := files.Mkdir(dir); err != nil {
			return err
		}
		files.Chmod(dir, 0o700)
	}
	name := path.Join(dir, "authorized_keys")
	var old []byte
	if f, err := files.Open(name); err == nil {
		old, err = io.ReadAll(f)
		f.Close()
		if err != nil {
			return err // never write back less than what was there
		}
	} else if !errors.Is(err, os.ErrNotExist) {
		return err
	}
	if len(old) > 0 && !bytes.HasSuffix(old, []byte("\n")) {
		line = append([]byte("\n"), line...)
	}
	f, err := files.OpenFile(name, os.O_WRONLY|os.O_CREATE)
	if err != nil {
		return err
	}
	if _, err := f.WriteAt(line, int64(len(old))); err != nil {
		f.Close()
		return err
	}
	files.Chmod(name, 0o600)
	return f.Close()
}

func remember(s *store.SSH, identity ssh.PublicKey) error {
	host := knownhosts.Normalize(net.JoinHostPort(s.Host, strconv.Itoa(s.Port)))
	old, err := os.ReadFile(s.KnownHosts)
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		return err
	}
	keep := []string{}
	for _, l := range strings.Split(string(old), "\n") {
		if l != "" && !strings.HasPrefix(l, host+" ") {
			keep = append(keep, l)
		}
	}
	keep = append(keep, knownhosts.Line([]string{host}, identity))
	return os.WriteFile(s.KnownHosts, []byte(strings.Join(keep, "\n")+"\n"), 0o600)
}

// Conn is an open SFTP connection.
type Conn struct {
	*sftp.Client
	ssh *ssh.Client
}

// Close ends the connection.
func (c *Conn) Close() error {
	c.Client.Close()
	return c.ssh.Close()
}

// Dial connects with the key and checks the server's identity.
func Dial(s store.SSH) (*Conn, error) {
	raw, err := os.ReadFile(s.KeyFile)
	if err != nil {
		return nil, err
	}
	key, err := ssh.ParsePrivateKey(raw)
	if err != nil {
		return nil, err
	}
	known, err := knownhosts.New(s.KnownHosts)
	if err != nil {
		return nil, err
	}
	address := net.JoinHostPort(s.Host, strconv.Itoa(s.Port))
	client, err := ssh.Dial("tcp", address, &ssh.ClientConfig{User: s.User, Auth: []ssh.AuthMethod{ssh.PublicKeys(key)},
		HostKeyCallback: known, HostKeyAlgorithms: algorithms(known, address), Timeout: 20 * time.Second})
	if err != nil {
		return nil, err
	}
	files, err := sftp.NewClient(client)
	if err != nil {
		client.Close()
		return nil, err
	}
	return &Conn{files, client}, nil
}

// algorithms asks the server for the kind of key we have on file, so it does not offer a different, unknown one.
func algorithms(known ssh.HostKeyCallback, address string) []string {
	var unknown *knownhosts.KeyError
	probe, _, _ := ed25519.GenerateKey(rand.Reader)
	key, _ := ssh.NewPublicKey(probe)
	if !errors.As(known(address, &net.TCPAddr{}, key), &unknown) {
		return nil
	}
	list := []string{}
	for _, w := range unknown.Want {
		if t := w.Key.Type(); t == ssh.KeyAlgoRSA {
			list = append(list, ssh.KeyAlgoRSASHA512, ssh.KeyAlgoRSASHA256)
		} else {
			list = append(list, t)
		}
	}
	return list
}

// Space returns the free and total bytes on the server, or zeros when it does not say.
func (c *Conn) Space(dir string) (free, total uint64) {
	if v, err := c.StatVFS(dir); err == nil {
		return v.FreeSpace(), v.TotalSpace()
	}
	return 0, 0
}

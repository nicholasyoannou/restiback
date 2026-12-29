package main

import (
	"context"
	"errors"
	"fmt"
	"net/url"
	"os"
	"path"
	"path/filepath"
	"strings"

	"github.com/nicholasyoannou/restiback/internal/engine"
	"github.com/nicholasyoannou/restiback/internal/platform"
	"github.com/nicholasyoannou/restiback/internal/restic"
	"github.com/nicholasyoannou/restiback/internal/sshsetup"
	"github.com/nicholasyoannou/restiback/internal/store"
	"github.com/nicholasyoannou/restiback/internal/tools"
)

// StorageRequest is what the user fills in when choosing where backups go.
type StorageRequest struct {
	Kind     string `json:"kind"`
	Path     string `json:"path"`     // local: folder
	Host     string `json:"host"`     // sftp
	Port     int    `json:"port"`     // sftp
	User     string `json:"user"`     // sftp
	Password string `json:"password"` // sftp: used once, never saved
	Folder   string `json:"folder"`   // sftp and s3: folder name, default "restiback"
	Endpoint string `json:"endpoint"` // s3
	Bucket   string `json:"bucket"`   // s3
	KeyID    string `json:"keyID"`    // s3
	Secret   string `json:"secret"`   // s3
	Address  string `json:"address"`  // custom: any restic address
}

// pending is a storage that was checked but not yet confirmed with a backup password.
type pending struct {
	storage store.Storage
	s3key   string
	exists  bool
}

func sftpAddress(user, host, dir string) string { return "sftp:" + user + "@" + host + ":" + dir }

func (q StorageRequest) folder() (string, error) {
	f := strings.Trim(strings.TrimSpace(q.Folder), "/")
	if f == "" {
		f = "restiback"
	}
	if strings.Contains(f, "..") || strings.ContainsAny(f, "\"'\\\n") {
		return "", errors.New("use a simple folder name")
	}
	return f, nil
}

// prepare logs in where needed and turns the request into a storage.
func prepare(q StorageRequest) (store.Storage, error) {
	folder, err := q.folder()
	if err != nil {
		return store.Storage{}, err
	}
	switch q.Kind {
	case "local":
		if !filepath.IsAbs(q.Path) {
			return store.Storage{}, errors.New("choose a folder")
		}
		return store.Storage{Kind: q.Kind, Name: q.Path, Address: filepath.Clean(q.Path)}, nil
	case "sftp":
		ssh, err := sshsetup.Setup(strings.TrimSpace(q.Host), q.Port, strings.TrimSpace(q.User), q.Password)
		if err != nil {
			return store.Storage{}, err
		}
		conn, err := sshsetup.Dial(*ssh)
		if err != nil {
			return store.Storage{}, err
		}
		defer conn.Close()
		home, err := conn.Getwd()
		if err != nil {
			return store.Storage{}, err
		}
		if home == "/" && strings.HasSuffix(ssh.Host, ".your-storagebox.de") {
			home = "/home" // the only place a Storage Box lets you write over this port
		}
		return store.Storage{Kind: q.Kind, Name: ssh.Host, Address: sftpAddress(ssh.User, ssh.Host, path.Join(home, folder)), SSH: ssh}, nil
	case "s3":
		u, err := url.Parse(strings.TrimSuffix(strings.TrimSpace(q.Endpoint), "/"))
		if err != nil || u.Scheme != "https" || u.Host == "" {
			return store.Storage{}, errors.New("the server address should start with https://")
		}
		if q.Bucket == "" || q.KeyID == "" || q.Secret == "" {
			return store.Storage{}, errors.New("fill in the bucket and both keys")
		}
		return store.Storage{Kind: q.Kind, Name: q.Bucket + " on " + u.Host, Address: "s3:" + u.String() + "/" + q.Bucket + "/" + folder,
			Env: map[string]string{"AWS_ACCESS_KEY_ID": q.KeyID}}, nil
	case "custom":
		if strings.TrimSpace(q.Address) == "" {
			return store.Storage{}, errors.New("enter a restic address")
		}
		return store.Storage{Kind: q.Kind, Name: q.Address, Address: strings.TrimSpace(q.Address)}, nil
	}
	return store.Storage{}, errors.New("choose a kind of storage")
}

// hasBackup reports whether there already is a restic backup in a storage. No password is needed for that.
func hasBackup(ctx context.Context, s store.Storage, s3key string) (bool, error) {
	r, err := client(ctx, s, s3key, "not the password")
	if err != nil {
		return false, err
	}
	err = r.Output(ctx, nil, "cat", "config", "--no-lock")
	switch restic.Code(err) {
	case 0, restic.CodeWrongPassword:
		return true, nil
	case restic.CodeNoRepository:
		return false, nil
	}
	return false, err
}

func client(ctx context.Context, s store.Storage, s3key, password string) (*restic.Client, error) {
	bin, err := tools.Get(ctx, "restic")
	if err != nil {
		return nil, err
	}
	c, err := store.Load()
	if err != nil {
		return nil, err
	}
	return engine.NewClient(bin, s, password, s3key, c.Settings)
}

const minPassword = 8

// useStorage checks the backup password against an existing backup, or creates a new one, then saves everything.
func useStorage(ctx context.Context, s store.Storage, s3key, password string, create bool) error {
	r, err := client(ctx, s, s3key, password)
	if err != nil {
		return err
	}
	if create {
		if len(password) < minPassword {
			return fmt.Errorf("use at least %d characters", minPassword)
		}
		err = r.Output(ctx, nil, "init")
	} else {
		err = r.Output(ctx, nil, "cat", "config", "--no-lock")
	}
	if err != nil {
		return err
	}
	if s3key != "" {
		if err := platform.SetSecret(platform.SecretS3Key, s3key); err != nil {
			return err
		}
	}
	if err := platform.SetSecret(platform.SecretPassword, password); err != nil {
		return fmt.Errorf("could not save the backup password on this PC: %w", err)
	}
	if err := store.Update(func(c *store.Config) error { c.Storage = &s; return nil }); err != nil {
		return err
	}
	return schedule()
}

func schedule() error {
	if os.Getenv("RESTIBACK_HOME") != "" {
		return nil // Windows would start it without that setting, and so with the user's real folders
	}
	self, err := os.Executable()
	if err != nil {
		return err
	}
	if platform.Scheduled(self) {
		return nil
	}
	return platform.Schedule(self)
}

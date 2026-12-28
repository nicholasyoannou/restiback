// Package update looks for new releases on GitHub and installs one when the user asks for it.
package update

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"

	"golang.org/x/mod/semver"

	"github.com/nicholasyoannou/restiback/internal/store"
)

// Repository is "owner/name" on GitHub. The release build fills it in. Copies built by hand have none, and never check.
var Repository = ""

var (
	api   = "https://api.github.com"
	pages = "https://github.com"
)

const maxSize = 100 << 20

// Check returns the newest release when it is newer than the current version, or nil.
func Check(ctx context.Context, current string) (*store.Release, error) {
	if Repository == "" {
		return nil, nil
	}
	ctx, cancel := context.WithTimeout(ctx, 20*time.Second)
	defer cancel()
	// "latest" leaves out drafts and pre-releases.
	resp, err := get(ctx, api+"/repos/"+Repository+"/releases/latest")
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode == http.StatusNotFound {
		return nil, nil // nothing released yet
	}
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("GitHub answered %s", resp.Status)
	}
	var r struct {
		Tag       string    `json:"tag_name"`
		Notes     string    `json:"body"`
		Page      string    `json:"html_url"`
		Published time.Time `json:"published_at"`
		Assets    []struct {
			Name   string `json:"name"`
			URL    string `json:"browser_download_url"`
			Digest string `json:"digest"`
		} `json:"assets"`
	}
	if err := json.NewDecoder(io.LimitReader(resp.Body, 5<<20)).Decode(&r); err != nil {
		return nil, err
	}
	if !semver.IsValid(r.Tag) || semver.Compare(r.Tag, "v"+current) <= 0 {
		return nil, nil
	}
	version := strings.TrimPrefix(r.Tag, "v")
	home := pages + "/" + Repository + "/releases/"
	for _, a := range r.Assets {
		if a.Name != "Restiback-"+version+"-setup.exe" {
			continue
		}
		sum, ok := strings.CutPrefix(a.Digest, "sha256:")
		if !ok || !strings.HasPrefix(a.URL, home+"download/") || !strings.HasPrefix(r.Page, home) {
			return nil, errors.New("the new release looks wrong, so it was ignored")
		}
		return &store.Release{Version: version, Notes: r.Notes, Page: r.Page, Published: r.Published, URL: a.URL, SHA256: sum}, nil
	}
	return nil, nil // the setup file is not uploaded yet
}

func get(ctx context.Context, address string) (*http.Response, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, address, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("User-Agent", "Restiback")
	return http.DefaultClient.Do(req)
}

func folder() string { return filepath.Join(store.Dir(), "update") }

// Clean removes the setup file of an earlier update.
func Clean() { os.RemoveAll(folder()) }

// Download fetches the setup file and makes sure it is the published one.
func Download(ctx context.Context, r store.Release) (string, error) {
	resp, err := get(ctx, r.URL)
	if err != nil {
		return "", err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return "", fmt.Errorf("could not download the update: %s", resp.Status)
	}
	data, err := io.ReadAll(io.LimitReader(resp.Body, maxSize))
	if err != nil {
		return "", err
	}
	if sum := sha256.Sum256(data); hex.EncodeToString(sum[:]) != strings.ToLower(r.SHA256) {
		return "", errors.New("the download is not the published file, so it was not installed")
	}
	if err := os.MkdirAll(folder(), 0o700); err != nil {
		return "", err
	}
	file := filepath.Join(folder(), "setup.exe")
	return file, os.WriteFile(file, data, 0o700)
}

// ErrBusy means a backup or restore is running.
var ErrBusy = errors.New("a backup or restore is running. Update when it is done")

// Install runs the setup file, which closes this program, replaces it and opens it again. It therefore only
// returns when nothing was installed.
func Install(file string) error {
	err := exec.Command(file, "/S", "/RELAUNCH").Run()
	var exit *exec.ExitError
	if errors.As(err, &exit) && exit.ExitCode() == 2 {
		return ErrBusy
	}
	if err != nil {
		return fmt.Errorf("the update did not install: %w", err)
	}
	return nil
}

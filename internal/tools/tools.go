// Package tools finds the programs Restiback drives, and downloads them when they are missing.
package tools

import (
	"archive/zip"
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"io"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
	"strconv"
	"strings"
	"time"

	"github.com/nicholasyoannou/restiback/internal/platform"
	"github.com/nicholasyoannou/restiback/internal/store"
)

type download struct{ url, sha256 string }

// The checksums are the publishers' own. Update them together with the version.
var (
	resticMin       = [2]int{0, 20} // older versions print less detail
	resticDownloads = map[string]download{
		"windows/amd64": {"https://github.com/restic/restic/releases/download/v0.20.0/restic_0.20.0_windows_amd64.zip", "bba9061c3dce081701ab353ec8cb73a78be73b71a538aad560f2d1067602b7fe"},
	}
	rcloneMin       = [2]int{1, 68}
	rcloneDownloads = map[string]download{
		"windows/amd64": {"https://downloads.rclone.org/v1.76.1/rclone-v1.76.1-windows-amd64.zip", "dd427474e0cdb8bf1461c742340c893f153ec7bede92e5c1c80659248ec1dfa8"},
		"windows/arm64": {"https://downloads.rclone.org/v1.76.1/rclone-v1.76.1-windows-arm64.zip", "66b5f01604aa913284689a6b0c1111523c4d8317d47650232cf995a9fe50f805"},
	}
	winfsp = download{"https://github.com/winfsp/winfsp/releases/download/v2.2/winfsp-2.2.26323.msi", "36ce01f9eedbbe6842b7fb4bedc79d7d4f71983e8aceb6877b46a07b331c7e19"}
)

func managed(name string) string {
	if runtime.GOOS == "windows" {
		name += ".exe"
	}
	return filepath.Join(store.Dir(), "bin", name)
}

// Find returns a usable copy of a program, or "" when there is none yet.
func Find(name string) string {
	min := resticMin
	if name == "rclone" {
		min = rcloneMin
	}
	if p := managed(name); usable(p, min) {
		return p
	}
	if p, err := exec.LookPath(name); err == nil {
		if p = behindShim(p); usable(p, min) {
			return p
		}
	}
	return ""
}

var shimTarget = regexp.MustCompile(`(?m)^path = "(.+)"`)

// behindShim returns the real program when scoop only put a small launcher on the PATH. Stopping the
// launcher would not stop the program.
func behindShim(p string) string {
	b, err := os.ReadFile(strings.TrimSuffix(p, filepath.Ext(p)) + ".shim")
	if err != nil {
		return p
	}
	if m := shimTarget.FindSubmatch(b); m != nil {
		return string(m[1])
	}
	return p
}

var versionPattern = regexp.MustCompile(`v?(\d+)\.(\d+)`)

func usable(program string, min [2]int) bool {
	if _, err := os.Stat(program); err != nil {
		return false
	}
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, program, "version")
	cmd.WaitDelay = time.Second
	platform.Background(cmd)
	out, err := cmd.Output()
	if ctx.Err() != nil {
		return true // the PC is very busy; that does not make the program unusable
	}
	m := versionPattern.FindSubmatch(out)
	if err != nil || m == nil {
		return false
	}
	major, _ := strconv.Atoi(string(m[1]))
	minor, _ := strconv.Atoi(string(m[2]))
	return major > min[0] || major == min[0] && minor >= min[1]
}

// Get finds a program or downloads it.
func Get(ctx context.Context, name string) (string, error) {
	if p := Find(name); p != "" {
		return p, nil
	}
	list := resticDownloads
	if name == "rclone" {
		list = rcloneDownloads
	}
	d, ok := list[runtime.GOOS+"/"+runtime.GOARCH]
	if !ok {
		return "", fmt.Errorf("please install %s yourself; there is no automatic download for this kind of computer", name)
	}
	data, err := fetch(ctx, d)
	if err != nil {
		return "", err
	}
	z, err := zip.NewReader(bytes.NewReader(data), int64(len(data)))
	if err != nil {
		return "", err
	}
	for _, f := range z.File {
		if filepath.Ext(f.Name) != ".exe" {
			continue
		}
		in, err := f.Open()
		if err != nil {
			return "", err
		}
		defer in.Close()
		return managed(name), save(managed(name), in)
	}
	return "", fmt.Errorf("the %s download did not contain the program", name)
}

// InstallDriveHelper downloads and installs WinFsp, which cloud drives need.
func InstallDriveHelper(ctx context.Context) error {
	data, err := fetch(ctx, winfsp)
	if err != nil {
		return err
	}
	file := filepath.Join(store.Dir(), "bin", "winfsp.msi")
	if err := save(file, bytes.NewReader(data)); err != nil {
		return err
	}
	defer os.Remove(file)
	return platform.InstallMSI(file)
}

func fetch(ctx context.Context, d download) ([]byte, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, d.url, nil)
	if err != nil {
		return nil, err
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		return nil, fmt.Errorf("could not download %s: %w", d.url, err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("could not download %s: %s", d.url, resp.Status)
	}
	data, err := io.ReadAll(io.LimitReader(resp.Body, 200<<20))
	if err != nil {
		return nil, err
	}
	if sum := sha256.Sum256(data); hex.EncodeToString(sum[:]) != d.sha256 {
		return nil, fmt.Errorf("the download from %s is not the expected file, so it was not used", d.url)
	}
	return data, nil
}

func save(file string, from io.Reader) error {
	if err := os.MkdirAll(filepath.Dir(file), 0o700); err != nil {
		return err
	}
	tmp := file + ".tmp"
	out, err := os.OpenFile(tmp, os.O_CREATE|os.O_TRUNC|os.O_WRONLY, 0o755)
	if err != nil {
		return err
	}
	if _, err := io.Copy(out, from); err != nil {
		out.Close()
		return err
	}
	if err := out.Close(); err != nil {
		return err
	}
	return os.Rename(tmp, file)
}

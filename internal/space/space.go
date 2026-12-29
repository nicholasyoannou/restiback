// Package space finds what takes up room on this PC: rebuildable folders and projects to offload.
package space

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/nicholasyoannou/restiback/internal/platform"
)

// Junk is a folder that its tool can create again.
type Junk struct {
	Path  string `json:"path"`
	Kind  string `json:"kind"` // what brings it back
	Bytes int64  `json:"bytes"`
}

// Project is a folder that could be offloaded.
type Project struct {
	Path     string    `json:"path"`
	Name     string    `json:"name"`
	Bytes    int64     `json:"bytes"` // without rebuildable folders
	Junk     int64     `json:"junk"`
	Files    int64     `json:"files"`
	Modified time.Time `json:"modified"` // newest file, without rebuildable folders and git's own files
}

// Report is the result of a scan.
type Report struct {
	Time     time.Time `json:"time"`
	Junk     []Junk    `json:"junk"`
	Projects []Project `json:"projects"`
}

// rebuildable says how a folder can be recreated, or returns "". It wants proof next to or inside the
// folder, so a folder that merely has the same name is never offered for deletion.
func rebuildable(dir string) string {
	beside := func(names ...string) bool {
		for _, n := range names {
			if _, err := os.Stat(filepath.Join(filepath.Dir(dir), n)); err == nil {
				return true
			}
		}
		return false
	}
	inside := func(name string) bool {
		_, err := os.Stat(filepath.Join(dir, name))
		return err == nil
	}
	if strings.HasSuffix(dir, junkSuffix) {
		return "nothing, it is left from an earlier removal"
	}
	switch strings.ToLower(filepath.Base(dir)) {
	case "node_modules":
		if beside("package.json") {
			return "npm install"
		}
	case "target":
		if beside("Cargo.toml") {
			return "the next cargo build"
		}
		if beside("pom.xml") {
			return "the next Maven build"
		}
	case ".venv", "venv":
		if inside("pyvenv.cfg") && beside("requirements.txt", "pyproject.toml", "Pipfile", "setup.py", "environment.yml") {
			return "a new Python environment"
		}
	case "__pycache__", ".pytest_cache", ".mypy_cache", ".ruff_cache":
		return "Python, by itself"
	case ".next", ".nuxt", ".svelte-kit", ".turbo", ".parcel-cache":
		if beside("package.json") {
			return "the next build"
		}
	case ".gradle":
		if beside("build.gradle", "build.gradle.kts", "settings.gradle", "settings.gradle.kts") {
			return "the next Gradle build"
		}
	}
	return ""
}

// Scan measures every project directly inside the given folders.
func Scan(folders []string, found func(done, total int)) Report {
	type result struct {
		project Project
		junk    []Junk
	}
	var dirs []string
	for _, f := range folders {
		entries, err := os.ReadDir(f)
		if err != nil {
			continue
		}
		for _, e := range entries {
			if e.IsDir() && !strings.HasPrefix(e.Name(), ".") && !isRepo(f) {
				dirs = append(dirs, filepath.Join(f, e.Name()))
			}
		}
		if isRepo(f) {
			dirs = append(dirs, f)
		}
	}
	results := make([]result, len(dirs))
	var wg sync.WaitGroup
	var done atomic.Int32
	slots := make(chan struct{}, 4) // more would make the PC sluggish
	for i, dir := range dirs {
		wg.Go(func() {
			slots <- struct{}{}
			defer func() { <-slots }()
			results[i].project, results[i].junk = measure(dir)
			found(int(done.Add(1)), len(dirs))
		})
	}
	wg.Wait()
	r := Report{Time: time.Now(), Junk: []Junk{}, Projects: []Project{}}
	for _, x := range results {
		r.Projects = append(r.Projects, x.project)
		r.Junk = append(r.Junk, x.junk...)
	}
	slices.SortFunc(r.Projects, func(a, b Project) int { return int(sign(b.Bytes + b.Junk - a.Bytes - a.Junk)) })
	slices.SortFunc(r.Junk, func(a, b Junk) int { return int(sign(b.Bytes - a.Bytes)) })
	return r
}

func sign(n int64) int64 { return max(-1, min(1, n)) }

func isRepo(dir string) bool {
	_, err := os.Stat(filepath.Join(dir, ".git"))
	return err == nil
}

func measure(root string) (Project, []Junk) {
	p, junk := Project{Path: root, Name: filepath.Base(root)}, []Junk{}
	filepath.WalkDir(root, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return nil
		}
		if d.IsDir() {
			if path != root {
				if kind := rebuildable(path); kind != "" {
					size := treeSize(path)
					junk = append(junk, Junk{path, kind, size})
					p.Junk += size
					return fs.SkipDir
				}
			}
			return nil
		}
		info, err := d.Info()
		if err != nil {
			return nil
		}
		p.Files++
		p.Bytes += info.Size()
		if info.ModTime().After(p.Modified) && !strings.Contains(path, string(filepath.Separator)+".git"+string(filepath.Separator)) {
			p.Modified = info.ModTime()
		}
		return nil
	})
	return p, junk
}

func treeSize(root string) (size int64) {
	filepath.WalkDir(root, func(_ string, d fs.DirEntry, err error) error {
		if err == nil && !d.IsDir() {
			if info, err := d.Info(); err == nil {
				size += info.Size()
			}
		}
		return nil
	})
	return size
}

// Folders that are being deleted get this added to their name. After a crash the next scan offers what is left.
const junkSuffix = ".restiback-junk"

// SetAside takes one rebuildable folder out of the way, so that it can be deleted in the background, and returns its
// new name. It checks again that the folder really is one, and that no program is using it.
func SetAside(dir string) (string, error) {
	info, err := os.Lstat(dir)
	if err != nil {
		return "", err
	}
	if !info.IsDir() || rebuildable(dir) == "" || platform.ProtectedFolder(dir) {
		return "", fmt.Errorf("%s cannot be rebuilt, so it was not removed", dir)
	}
	if strings.HasSuffix(dir, junkSuffix) {
		return dir, nil
	}
	aside := dir + junkSuffix
	if err := platform.RenameFolder(dir, aside); errors.Is(err, platform.ErrInUse) {
		return "", fmt.Errorf("%s is in use. Close the program that uses it, then try again", dir)
	} else if err != nil {
		return "", err
	}
	return aside, nil
}

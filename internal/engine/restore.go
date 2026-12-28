package engine

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"math/rand/v2"
	"os"
	"path"
	"path/filepath"
	"strings"
	"time"

	"github.com/nicholasyoannou/restiback/internal/platform"
	"github.com/nicholasyoannou/restiback/internal/restic"
	"github.com/nicholasyoannou/restiback/internal/store"
)

// freeName returns target, or a similar name when something is already there. Restoring never overwrites.
func freeName(target string) string {
	name := target
	for n := 1; ; n++ {
		if _, err := os.Lstat(name); errors.Is(err, os.ErrNotExist) {
			return name
		}
		ext := filepath.Ext(target)
		if info, err := os.Stat(target); err == nil && info.IsDir() {
			ext = ""
		}
		suffix := " (restored)"
		if n > 1 {
			suffix = fmt.Sprintf(" (restored %d)", n)
		}
		name = strings.TrimSuffix(target, ext) + suffix + ext
	}
}

// restore brings a file or folder back. It works in a temporary folder next to the target and renames
// it at the end, so an interrupted restore never looks finished.
func (w *worker) restore(ctx context.Context) error {
	j := w.run.Job
	if j.Snapshot == "" || j.Path == "" || !filepath.IsAbs(j.Target) {
		return errors.New("choose what to restore and where to put it")
	}
	w.phase("Looking up the copy")
	size, modified, err := w.lookUp(ctx, j)
	if err != nil {
		return err
	}
	parent := filepath.Dir(j.Target)
	if free, _, err := platform.DiskSpace(parent); err == nil && uint64(size) > free {
		return fmt.Errorf("not enough space on this PC: %s is needed and %s is free", Bytes(size), Bytes(int64(free)))
	}
	if err := os.MkdirAll(parent, 0o755); err != nil {
		return err
	}
	work, err := os.MkdirTemp(parent, ".restiback-restoring-")
	if err != nil {
		return err
	}
	defer os.RemoveAll(work)

	w.phase("Restoring")
	inner := filepath.Join(work, "item")
	if j.IsFile {
		err = w.restic.Output(ctx, nil, "dump", "--target", inner, j.Snapshot, j.Path)
	} else {
		err = w.restic.Stream(ctx, w.follow, "restore", j.Snapshot+":"+j.Path, "--target", inner, "--verify", retryLock)
	}
	if err != nil {
		return err
	}
	if j.IsFile {
		os.Chtimes(inner, modified, modified)
	}
	target := freeName(j.Target)
	if err := platform.RenameFolder(inner, target); err != nil {
		return err
	}
	w.run.Result.Target, w.run.Result.BytesTotal = target, size
	return nil
}

func (w *worker) lookUp(ctx context.Context, j store.Job) (size int64, modified time.Time, err error) {
	dir := j.Path
	if j.IsFile {
		dir = path.Dir(j.Path)
	}
	found := !j.IsFile
	err = w.restic.List(ctx, j.Snapshot, dir, !j.IsFile, func(n restic.Node) {
		if j.IsFile && n.Path != j.Path {
			return
		}
		found, modified = true, n.MTime
		size += n.Size
	})
	if err == nil && !found {
		err = errors.New("this file is not in the chosen version")
	}
	return size, modified, err
}

const (
	testFiles   = 20
	testMaxSize = 50 << 20
)

// restoreTest restores random files from the newest version of each folder and compares them with this PC.
func (w *worker) restoreTest(ctx context.Context) error {
	snaps, err := w.restic.Snapshots(ctx)
	if err != nil {
		return err
	}
	work, err := os.MkdirTemp("", "restiback-test-")
	if err != nil {
		return err
	}
	defer os.RemoveAll(work)
	tested := false
	for _, f := range w.cfg.Folders {
		s := newest(snaps, f)
		if s == nil {
			continue
		}
		w.phase("Testing " + f.Name)
		// Keeps a random sample while reading the list once.
		var pick []restic.Node
		seen := 0
		root := restic.SnapPath(f.Path)
		err := w.restic.List(ctx, s.ID, root, true, func(n restic.Node) {
			if n.Type != "file" || n.Size > testMaxSize/testFiles {
				return
			}
			seen++
			if len(pick) < testFiles {
				pick = append(pick, n)
			} else if i := rand.IntN(seen); i < testFiles {
				pick[i] = n
			}
		})
		if err != nil {
			return err
		}
		for i, n := range pick {
			out := filepath.Join(work, "file")
			if err := w.restic.Output(ctx, nil, "dump", "--target", out, s.ID, n.Path); err != nil {
				return err
			}
			got, err := os.ReadFile(out)
			if err != nil {
				return err
			}
			local := filepath.Join(f.Path, filepath.FromSlash(strings.TrimPrefix(n.Path, root)))
			// Restic already checked the content against its own checksum. Files edited since are not comparable.
			if info, err := os.Stat(local); err == nil && info.Size() == n.Size && info.ModTime().Equal(n.MTime) {
				if have, err := os.ReadFile(local); err == nil && !bytes.Equal(have, got) {
					w.run.AddProblem(store.Problem{Path: local, Message: "The saved copy is different from the file on this PC"})
				}
			}
			tested = true
			w.run.Result.FilesTotal++
			w.run.Result.BytesTotal += n.Size
			w.progress(store.Progress{Percent: ratio(int64(i+1), int64(len(pick))), FilesDone: int64(i + 1), FilesTotal: int64(len(pick)), Current: local})
		}
	}
	if !tested {
		return errors.New("there is nothing to test yet. Run a backup first")
	}
	if w.run.ProblemCount > 0 {
		return errors.New("some restored files did not match. Run a new backup, then test again")
	}
	return store.Update(func(c *store.Config) error { c.State.LastRestoreTest = time.Now(); return nil })
}

func newest(snaps []restic.Snapshot, f store.Folder) *restic.Snapshot {
	for i := len(snaps) - 1; i >= 0; i-- {
		if Belongs(snaps[i], f) {
			return &snaps[i]
		}
	}
	return nil
}

// Belongs reports whether a snapshot is a version of a folder. Versions made by other restic setups count too.
func Belongs(s restic.Snapshot, f store.Folder) bool {
	return !s.HasTag(TagOffload) && len(s.Paths) == 1 && foldCase(s.Paths[0]) == foldCase(f.Path)
}

// cleanup removes expired versions and checks that the storage is in order.
func (w *worker) cleanup(ctx context.Context) error {
	removed := false
	for _, f := range w.cfg.Folders {
		if f.KeepForever {
			continue
		}
		w.phase("Removing expired versions of " + f.Name)
		s := w.cfg.Settings
		var groups []struct {
			Remove []restic.Snapshot `json:"remove"`
		}
		// The tag limits this to one folder. Offloaded copies have a different tag, so they can never be picked.
		if err := w.restic.Output(ctx, &groups, "forget", "--tag", FolderTag(f.ID), "--group-by", "host,tags", retryLock,
			"--keep-daily", keep(s.KeepDaily), "--keep-weekly", keep(s.KeepWeekly), "--keep-monthly", keep(s.KeepMonthly)); err != nil {
			return err
		}
		for _, g := range groups {
			removed = removed || len(g.Remove) > 0
		}
	}
	if removed {
		w.phase("Freeing storage space")
		if err := w.restic.Stream(ctx, nil, "prune", retryLock); err != nil {
			return err
		}
	}
	w.phase("Checking the storage")
	if err := w.restic.Stream(ctx, func(m restic.Message) {
		if m.Type == "error" {
			w.run.AddProblem(store.Problem{Message: m.Message})
		}
	}, "check", retryLock); err != nil {
		return err
	}
	return store.Update(func(c *store.Config) error { c.State.LastCleanup = time.Now(); return nil })
}

// keep never lets a zero through: restic would then drop versions the user expects to have.
func keep(n int) string { return fmt.Sprint(max(1, n)) }

// Bytes formats a size for people.
func Bytes(n int64) string {
	const unit = 1000
	if n < unit {
		return fmt.Sprintf("%d B", n)
	}
	v, i := float64(n)/unit, 0
	for ; v >= unit && i < 4; i++ {
		v /= unit
	}
	return fmt.Sprintf("%.1f %cB", v, "kMGTP"[i])
}

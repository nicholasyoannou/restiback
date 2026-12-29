package engine

import (
	"archive/tar"
	"bufio"
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"strconv"
	"strings"
	"time"

	"github.com/nicholasyoannou/restiback/internal/platform"
	"github.com/nicholasyoannou/restiback/internal/restic"
	"github.com/nicholasyoannou/restiback/internal/store"
)

// CheckOffload says why a folder must not be offloaded, or returns nil.
func CheckOffload(c store.Config, path string) error {
	info, err := os.Lstat(path)
	switch {
	case !filepath.IsAbs(path) || filepath.Clean(path) != path:
		return errors.New("choose a folder on this PC")
	case err != nil:
		return fmt.Errorf("%w: %s", errFolderMissing, path)
	case !info.IsDir():
		return errors.New("only folders can be offloaded, not single files or links")
	case platform.ProtectedFolder(path):
		return errors.New("this folder is needed by Windows or your programs, so it cannot be offloaded")
	case platform.Inside(store.Dir(), path) || platform.Inside(path, store.Dir()):
		return errors.New("this folder holds Restiback's own files")
	}
	if c.Storage != nil && c.Storage.Kind == "local" && (platform.Inside(c.Storage.Address, path) || platform.Inside(path, c.Storage.Address)) {
		return errors.New("this folder holds your backups")
	}
	if self, err := os.Executable(); err == nil && platform.Inside(self, path) {
		return errors.New("Restiback is running from this folder")
	}
	return nil
}

type fileState struct {
	size  int64
	mtime time.Time
}

// Projects up to this size are read back file by file and compared byte by byte. For bigger ones that would take days,
// because every small file is a separate request to the storage.
const (
	compareFiles = 2000
	compareBytes = 1 << 30
)

// offload saves a folder for good, downloads the whole copy again to check it, and only then removes the folder from
// this PC. If anything is wrong, nothing is removed.
func (w *worker) offload(ctx context.Context) error {
	path := w.run.Job.Path
	if err := CheckOffload(w.cfg, path); err != nil {
		return err
	}

	left := map[string]bool{}   // left out of the copy because tools can rebuild it
	runTag := "run:" + w.run.ID // to find exactly this copy again
	err := w.save(ctx, path, TagOffload+","+runTag, !w.run.Job.SaveRebuildable, nil, func(m restic.Message) {
		if m.Type == "excluded_item" {
			left[key(path, m.Item)] = true
		}
	})
	if err != nil {
		return err
	}
	if w.run.ProblemCount > 0 {
		return errors.New("some files could not be read, so nothing was removed from this PC. Close programs that use this folder, then try again")
	}

	var checked map[string]fileState
	if r := w.run.Result; r.FilesTotal <= compareFiles && r.BytesTotal <= compareBytes {
		w.phase("Comparing every file")
		checked, err = w.compare(ctx, r.Snapshot, path)
	} else {
		w.phase("Checking the saved copy")
		if err = w.verifyStored(ctx, runTag); err == nil {
			checked, err = w.listed(ctx, r.Snapshot, path)
		}
	}
	if err != nil {
		return err
	}
	if ctx.Err() != nil {
		return ctx.Err()
	}

	// From here on the job is short and must not stop half-way, so cancelling no longer applies.
	w.phase("Removing from this PC")
	aside := path + ".restiback-removing"
	if err := platform.RenameFolder(path, aside); err != nil {
		return err
	}
	freed, err := unchanged(aside, checked, left)
	if err != nil {
		if back := os.Rename(aside, path); back != nil {
			return fmt.Errorf("%w. The folder is now called %s", err, aside)
		}
		return err
	}
	w.run.Result.BytesFreed = freed
	if err := platform.RemoveTree(aside, func(int64) {}); err != nil {
		return fmt.Errorf("the permanent copy is saved, but part of the folder could not be removed and is now called %s: %w", aside, err)
	}
	return nil
}

// key is a path relative to root, in a form that can be compared.
func key(root, path string) string {
	rel, err := filepath.Rel(root, path)
	if err != nil {
		return path
	}
	return foldCase(filepath.ToSlash(rel))
}

func foldCase(s string) string {
	if runtime.GOOS == "windows" {
		return strings.ToLower(s)
	}
	return s
}

var packsDone = regexp.MustCompile(`([\\d.]+)%\\s+(\\d+) / (\\d+) packs`)

// verifyStored downloads everything one snapshot consists of and lets restic check it against its checksums. Those
// were made from the files on this PC when they were read, so this proves that the storage holds what was read.
func (w *worker) verifyStored(ctx context.Context, tag string) error {
	started := time.Now()
	return w.restic.Pipe(ctx, func(r io.Reader) error {
		s := bufio.NewScanner(r)
		for s.Scan() {
			m := packsDone.FindStringSubmatch(s.Text())
			if m == nil {
				continue
			}
			percent, _ := strconv.ParseFloat(m[1], 64)
			p := store.Progress{Percent: percent / 100}
			if p.Percent > 0 && p.Percent < 1 {
				p.SecondsLeft = int64(time.Since(started).Seconds() * (1 - p.Percent) / p.Percent)
			}
			w.progress(p)
		}
		return s.Err()
	}, "check", "--read-data", "--with-cache", "--tag", tag, retryLock)
}

// listed returns the size and time of every file in a snapshot. A file on this PC that still has both was not changed
// since restic read it.
func (w *worker) listed(ctx context.Context, snapshot, root string) (map[string]fileState, error) {
	files := map[string]fileState{}
	base := restic.SnapPath(root)
	err := w.restic.List(ctx, snapshot, base, true, func(n restic.Node) {
		if n.Type != "dir" {
			files[foldCase(strings.TrimPrefix(n.Path, base+"/"))] = fileState{n.Size, n.MTime}
		}
	})
	if err == nil && int64(len(files)) < w.run.Result.FilesTotal {
		err = errors.New("the saved copy is not complete, so nothing was removed from this PC")
	}
	return files, err
}

// compare streams the saved copy back and checks every byte against the files in root.
func (w *worker) compare(ctx context.Context, snapshot, root string) (map[string]fileState, error) {
	checked := map[string]fileState{}
	total := w.run.Result
	var done, files int64
	err := w.restic.Pipe(ctx, func(r io.Reader) error {
		t := tar.NewReader(r)
		saved, local := make([]byte, 1<<20), make([]byte, 1<<20)
		for {
			h, err := t.Next()
			if err == io.EOF {
				return nil
			}
			if err != nil {
				return fmt.Errorf("the saved copy could not be read back: %w", err)
			}
			rel := strings.Trim(h.Name, "/")
			if h.Typeflag == tar.TypeDir || rel == "" {
				continue
			}
			file := filepath.Join(root, filepath.FromSlash(rel))
			info, err := os.Lstat(file)
			if err != nil {
				return changedDuring(rel)
			}
			if h.Typeflag != tar.TypeReg {
				checked[foldCase(rel)] = fileState{info.Size(), info.ModTime()}
				continue
			}
			if err := sameContent(t, file, saved, local, func(n int) {
				done += int64(n)
				w.progress(store.Progress{Percent: ratio(done, total.BytesTotal), BytesDone: done, BytesTotal: total.BytesTotal,
					FilesDone: files, FilesTotal: total.FilesTotal, Current: file}.WithSpeed(w.phaseStart))
			}); err != nil {
				if errors.Is(err, errDifferent) {
					return changedDuring(rel)
				}
				return err
			}
			files++
			checked[foldCase(rel)] = fileState{info.Size(), info.ModTime()}
		}
	}, "dump", "--archive", "tar", snapshot+":"+restic.SnapPath(root), "/")
	return checked, err
}

func ratio(a, b int64) float64 {
	if b == 0 {
		return 0
	}
	return min(1, float64(a)/float64(b))
}

func changedDuring(rel string) error {
	return fmt.Errorf("%s changed while it was being saved, so nothing was removed from this PC. Try again when the folder is not in use", rel)
}

var errDifferent = errors.New("different")

func sameContent(saved io.Reader, file string, a, b []byte, count func(int)) error {
	f, err := os.Open(file)
	if err != nil {
		return fmt.Errorf("%s could not be read, so nothing was removed from this PC: %w", file, err)
	}
	defer f.Close()
	for {
		n, errA := io.ReadFull(saved, a)
		m, errB := io.ReadFull(f, b)
		if errA != nil && errA != io.EOF && errA != io.ErrUnexpectedEOF {
			return fmt.Errorf("the saved copy could not be read back: %w", errA)
		}
		if n != m || !bytes.Equal(a[:n], b[:m]) {
			return errDifferent
		}
		count(n)
		if errA != nil || errB != nil { // both reached the end
			return nil
		}
	}
}

// unchanged makes sure a folder holds only files that were checked, or that were left out on purpose.
func unchanged(root string, checked map[string]fileState, left map[string]bool) (size int64, err error) {
	err = filepath.WalkDir(root, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if p == root {
			return nil
		}
		rel := key(root, p)
		if left[rel] {
			if d.IsDir() {
				size += folderSize(p)
				return fs.SkipDir
			}
			if info, err := d.Info(); err == nil {
				size += info.Size()
			}
			return nil
		}
		if d.IsDir() {
			return nil
		}
		info, err := d.Info()
		if err != nil {
			return err
		}
		if was, ok := checked[rel]; !ok || was.size != info.Size() || !was.mtime.Equal(info.ModTime()) {
			return changedDuring(rel)
		}
		size += info.Size()
		return nil
	})
	return size, err
}

func folderSize(root string) (size int64) {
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

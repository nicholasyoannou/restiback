package engine

import (
	"context"
	"io"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"sync/atomic"
	"time"
)

// Restic opens files one after another. Windows Defender scans a file at that moment, unless it did so recently, so a
// backup of many small text files crawls. Reading the files shortly before restic does, several at once, gets part of
// those scans out of the way. In a folder of JSON files on a laptop that made 30 to 56 files a second out of 21 to 33.
// Much more is not possible: reading alone, with 14 readers and no restic, reached 50 to 110, because Defender needs
// about 17 ms of CPU time for each. Files it does not find worth a close look, such as images, go at several hundred.
//
// To measure this again, use files that nothing has read for a while. A second read takes no time at all.

const aheadMaxSize = 1 << 20 // for bigger files the scan is short compared to the upload

// More readers than this made it slower again.
func aheadReaders() int { return min(14, max(2, runtime.NumCPU()*2/3)) }

// skipRules decides what is left out, the way restic does with the options from SkipArgs. It is only used for
// counting and reading ahead. What is really saved is up to restic.
type skipRules struct {
	caches   bool
	patterns []string // in lower case, with forward slashes
}

func newSkipRules(rebuildable bool, own []string) skipRules {
	r := skipRules{caches: rebuildable}
	if rebuildable {
		own = append(append([]string{}, Rebuildable...), own...)
	}
	for _, p := range own {
		if p = strings.Trim(strings.ToLower(filepath.ToSlash(strings.TrimSpace(p))), "/"); p != "" {
			r.patterns = append(r.patterns, strings.ReplaceAll(p, "[", "[[]"))
		}
	}
	return r
}

// skip compares each pattern with the end of the path, piece by piece.
func (r skipRules) skip(path string) bool {
	parts := strings.Split(strings.ToLower(filepath.ToSlash(path)), "/")
	for _, p := range r.patterns {
		want := strings.Split(p, "/")
		if len(want) > len(parts) {
			continue
		}
		match := true
		for i, piece := range want {
			if ok, err := filepath.Match(piece, parts[len(parts)-len(want)+i]); err != nil || !ok {
				match = false
				break
			}
		}
		if match {
			return true
		}
	}
	return false
}

const cacheTag = "Signature: 8a477f597d28d172789f06886806bc55"

func isCache(dir string) bool {
	f, err := os.Open(filepath.Join(dir, "CACHEDIR.TAG"))
	if err != nil {
		return false
	}
	defer f.Close()
	b := make([]byte, len(cacheTag))
	_, err = io.ReadFull(f, b)
	return err == nil && string(b) == cacheTag
}

// walk calls each for every file that is not left out, in the order restic reads them, and link for every link.
func (r skipRules) walk(ctx context.Context, dir string, each func(path string, info os.FileInfo), link func(path string)) {
	entries, err := os.ReadDir(dir)
	if err != nil || ctx.Err() != nil {
		return
	}
	if r.caches {
		for _, e := range entries {
			if e.Name() == "CACHEDIR.TAG" && isCache(dir) {
				if info, err := e.Info(); err == nil {
					each(filepath.Join(dir, e.Name()), info) // restic keeps only the tag file itself
				}
				return
			}
		}
	}
	for _, e := range entries {
		path := filepath.Join(dir, e.Name())
		if r.skip(path) {
			continue
		}
		if e.IsDir() {
			r.walk(ctx, path, each, link)
		} else if e.Type()&(os.ModeSymlink|os.ModeIrregular) != 0 { // Go calls a junction irregular
			link(path)
		} else if info, err := e.Info(); err == nil && info.Mode().IsRegular() {
			each(path, info)
		}
	}
}

// tally is how much there is to back up, and how far restic is.
type tally struct {
	files, bytes atomic.Int64
	done         atomic.Bool // files and bytes are final

	savedFiles atomic.Int64
	read       atomic.Int64 // files read ahead

	links []linkTo // links to folders, complete once lookAhead has returned
}

// The reader stays only this far ahead of restic. Too close, and restic catches up with it. Too far, and a PC with little
// free memory has dropped the files again, and Defender with them has forgotten the scan.
const (
	leadFiles = 2000
	leadBytes = 128 << 20
)

// lookAhead counts the files, unless the totals are already known, reads the small ones that changed after since, and
// notes the links to other folders.
// It returns when both are finished or ctx ends.
func lookAhead(ctx context.Context, root string, r skipRules, since time.Time, t *tally) {
	var wg sync.WaitGroup
	defer wg.Wait()
	if !t.done.Load() {
		wg.Go(func() {
			r.walk(ctx, root, func(_ string, info os.FileInfo) {
				t.files.Add(1)
				t.bytes.Add(info.Size())
			}, func(string) {})
			t.done.Store(ctx.Err() == nil)
		})
	}

	paths := make(chan string, 16)
	for range aheadReaders() {
		wg.Go(func() {
			buf := make([]byte, 64<<10)
			for p := range paths {
				t.read.Add(1)
				if f, err := os.Open(p); err == nil {
					io.CopyBuffer(struct{ io.Writer }{io.Discard}, struct{ io.Reader }{f}, buf)
					f.Close()
				}
			}
		})
	}
	// What was read and restic has not reached yet. Files too big to read ahead are left out, or a single one of
	// them would hold the reader back while restic goes through the small files before it alone.
	type item struct{ at, size int64 }
	var waiting []item
	var files, bytes int64
	r.walk(ctx, root, func(path string, info os.FileInfo) {
		files++
		for {
			saved := t.savedFiles.Load()
			for len(waiting) > 0 && waiting[0].at <= saved {
				bytes -= waiting[0].size
				waiting = waiting[1:]
			}
			if ctx.Err() != nil || files-saved <= leadFiles && bytes <= leadBytes {
				break
			}
			select {
			case <-ctx.Done():
			case <-time.After(10 * time.Millisecond):
			}
		}
		// Restic can get in front, for example on files Defender already knows. Reading those again would keep the
		// reader behind for good, so it only walks past them.
		if files <= t.savedFiles.Load() {
			return
		}
		if info.Size() > 0 && info.Size() <= aheadMaxSize && info.ModTime().After(since) {
			select {
			case paths <- path:
				bytes += info.Size()
				waiting = append(waiting, item{files, info.Size()})
			case <-ctx.Done():
			}
		}
	}, func(path string) {
		if to := RealFolder(path); to != "" {
			t.links = append(t.links, linkTo{path, to})
		}
	})
	close(paths)
}

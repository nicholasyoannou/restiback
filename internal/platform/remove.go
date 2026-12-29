package platform

import (
	"os"
	"path/filepath"
	"sync"
)

const removers = 8

// RemoveTree deletes a folder like os.RemoveAll, but several files at a time, and reports the size of each deleted
// file. Links are deleted, not followed.
func RemoveTree(dir string, removed func(bytes int64)) error {
	slots := make(chan struct{}, removers)
	var first error
	var once sync.Once
	fail := func(err error) {
		if err != nil {
			once.Do(func() { first = err })
		}
	}
	var clear func(string)
	clear = func(dir string) {
		entries, err := os.ReadDir(dir)
		fail(err)
		var wg sync.WaitGroup
		for _, e := range entries {
			path := filepath.Join(dir, e.Name())
			if !e.IsDir() {
				var size int64
				if info, err := e.Info(); err == nil {
					size = info.Size()
				}
				fail(os.RemoveAll(path)) // also handles read-only files
				removed(size)
				continue
			}
			select {
			case slots <- struct{}{}:
				wg.Go(func() {
					defer func() { <-slots }()
					clear(path)
				})
			default:
				clear(path)
			}
		}
		wg.Wait()
		fail(os.RemoveAll(dir))
	}
	clear(dir)
	return first
}

package engine

import (
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/nicholasyoannou/restiback/internal/platform"
	"github.com/nicholasyoannou/restiback/internal/store"
)

// Restic saves a link to a folder as a link, without what is in that folder. That is right for a link to something that
// is backed up anyway. For any other folder it means that files which look backed up are not, so the user is told.

// linkTo is a link found in a backed-up folder, and the folder it leads to.
type linkTo struct{ at, to string }

// RealFolder follows links to the folder at the end. It returns "" when there is none.
func RealFolder(path string) string {
	for range 20 {
		to, err := os.Readlink(path)
		if err != nil { // not a link
			if info, err := os.Stat(path); err != nil || !info.IsDir() {
				return ""
			}
			return filepath.Clean(path)
		}
		if !filepath.IsAbs(to) {
			to = filepath.Join(filepath.Dir(path), to)
		}
		path = to
	}
	return ""
}

const maxLinked = 50

// groupLinks lists the folders that links lead to and that are not in one of the saved folders. Folders next to each
// other become the folder they are in, unless that would take in far more than the links do.
func groupLinks(links []linkTo, saved []string) []store.Linked {
	folders := []store.Linked{}
	known := map[string]int{}
	siblings := map[string]int{}
	for _, l := range links {
		if slices.ContainsFunc(saved, func(s string) bool { return platform.Inside(l.to, s) }) {
			continue
		}
		key := strings.ToLower(l.to)
		if i, ok := known[key]; ok {
			folders[i].Links++
			continue
		}
		known[key] = len(folders)
		siblings[filepath.Dir(key)]++
		folders = append(folders, store.Linked{Path: l.to, Links: 1, At: l.at})
	}
	home, _ := os.UserHomeDir()
	tooWide := func(dir string) bool {
		return filepath.Dir(dir) == dir || home != "" && platform.Inside(home, dir) ||
			slices.ContainsFunc(saved, func(s string) bool { return platform.Inside(s, dir) })
	}
	for i, f := range folders {
		if dir := filepath.Dir(f.Path); siblings[strings.ToLower(dir)] > 1 && !tooWide(dir) {
			folders[i].Path = dir
		}
	}
	slices.SortStableFunc(folders, func(a, b store.Linked) int {
		return strings.Compare(strings.ToLower(a.Path)+`\`, strings.ToLower(b.Path)+`\`)
	})
	list := []store.Linked{}
	for _, f := range folders {
		if n := len(list); n > 0 && platform.Inside(f.Path, list[n-1].Path) {
			list[n-1].Links += f.Links
		} else {
			list = append(list, f)
		}
	}
	return list[:min(len(list), maxLinked)]
}

// NotSaved lists the linked folders that the last good backup of a folder came across, without those that are backed
// up by now and those the user chose to leave out.
func NotSaved(f store.Folder, runs []store.Run, c store.Config) []store.Linked {
	list := []store.Linked{}
	last := lastGood(f.ID, runs)
	if last == nil {
		return list
	}
	fine := slices.Clone(f.LeftOut)
	for _, o := range c.Folders {
		fine = append(fine, o.Path)
	}
	for _, l := range last.Linked {
		if !slices.ContainsFunc(fine, func(p string) bool { return platform.Inside(l.Path, p) }) {
			list = append(list, l)
		}
	}
	return list
}

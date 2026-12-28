package engine

import (
	"context"
	"path"
	"slices"
	"strings"
	"time"

	"github.com/nicholasyoannou/restiback/internal/restic"
	"github.com/nicholasyoannou/restiback/internal/store"
)

// Version is one saved state of a folder.
type Version struct {
	Snapshot     string    `json:"snapshot"`
	Time         time.Time `json:"time"`
	Files        int64     `json:"files"`
	Bytes        int64     `json:"bytes"`
	FilesNew     int64     `json:"filesNew"`
	FilesChanged int64     `json:"filesChanged"`
	BytesAdded   int64     `json:"bytesAdded"`
	Root         string    `json:"root"` // the folder's path inside the snapshot
}

// Versions lists the saved states of a folder, newest first.
func Versions(ctx context.Context, c store.Config, f store.Folder) ([]Version, error) {
	r, err := Client(c)
	if err != nil {
		return nil, err
	}
	snaps, err := r.Snapshots(ctx)
	if err != nil {
		return nil, err
	}
	list := []Version{}
	for _, s := range slices.Backward(snaps) {
		if Belongs(s, f) {
			list = append(list, Version{Snapshot: s.ID, Time: s.Time, Files: s.Summary.Files, Bytes: s.Summary.Bytes,
				FilesNew: s.Summary.FilesNew, FilesChanged: s.Summary.FilesChanged, BytesAdded: s.Summary.BytesAdded, Root: restic.SnapPath(s.Paths[0])})
		}
	}
	return list, nil
}

// OffloadedItem is a folder that was removed from this PC and lives in the storage for good.
type OffloadedItem struct {
	Snapshot string    `json:"snapshot"`
	Name     string    `json:"name"`
	Path     string    `json:"path"`
	SnapPath string    `json:"snapPath"`
	Time     time.Time `json:"time"`
	Files    int64     `json:"files"`
	Bytes    int64     `json:"bytes"`
	OnPC     bool      `json:"onPC"` // back on this PC, or never removed
}

// Offloaded lists offloaded folders. The storage itself is the record, so a new PC sees them too.
func Offloaded(ctx context.Context, c store.Config) ([]OffloadedItem, error) {
	r, err := Client(c)
	if err != nil {
		return nil, err
	}
	snaps, err := r.Snapshots(ctx)
	if err != nil {
		return nil, err
	}
	list, seen := []OffloadedItem{}, map[string]bool{}
	for _, s := range slices.Backward(snaps) {
		if !s.HasTag(TagOffload) || len(s.Paths) != 1 || seen[foldCase(s.Paths[0])] {
			continue
		}
		seen[foldCase(s.Paths[0])] = true
		p := restic.SnapPath(s.Paths[0])
		list = append(list, OffloadedItem{Snapshot: s.ID, Name: path.Base(p), Path: s.Paths[0], SnapPath: p, Time: s.Time,
			Files: s.Summary.Files, Bytes: s.Summary.Bytes, OnPC: pathExists(s.Paths[0])})
	}
	return list, nil
}

// Browse lists one folder inside a version, folders first.
func Browse(ctx context.Context, c store.Config, snapshot, dir string) ([]restic.Node, error) {
	r, err := Client(c)
	if err != nil {
		return nil, err
	}
	list := []restic.Node{}
	err = r.List(ctx, snapshot, dir, false, func(n restic.Node) { list = append(list, n) })
	slices.SortFunc(list, func(a, b restic.Node) int {
		if (a.Type == "dir") != (b.Type == "dir") {
			if a.Type == "dir" {
				return -1
			}
			return 1
		}
		return strings.Compare(strings.ToLower(a.Name), strings.ToLower(b.Name))
	})
	return list, err
}

// Found is a file or folder that matched a search.
type Found struct {
	restic.Node
	Snapshot string    `json:"snapshot"`
	Saved    time.Time `json:"saved"`
}

const maxFound = 300

// Search finds files by part of their name in one version, or in all of them when snapshot is empty.
// For each path it returns the newest version that has it.
func Search(ctx context.Context, c store.Config, snapshot, text string) ([]Found, error) {
	list := []Found{}
	if text = strings.TrimSpace(text); text == "" {
		return list, nil
	}
	r, err := Client(c)
	if err != nil {
		return nil, err
	}
	snaps, err := r.Snapshots(ctx)
	if err != nil {
		return nil, err
	}
	when := map[string]time.Time{}
	for _, s := range snaps {
		when[s.ID] = s.Time
	}
	if !strings.ContainsAny(text, "*?") {
		text = "*" + escape(text) + "*"
	}
	args := []string{"find", "--ignore-case", "--no-lock"}
	if snapshot != "" {
		args = append(args, "--snapshot", snapshot)
	}
	var hits []struct {
		Snapshot string        `json:"snapshot"`
		Matches  []restic.Node `json:"matches"`
	}
	if err := r.Output(ctx, &hits, append(args, text)...); err != nil {
		return nil, err
	}
	slices.SortStableFunc(hits, func(a, b struct {
		Snapshot string        `json:"snapshot"`
		Matches  []restic.Node `json:"matches"`
	}) int {
		return when[b.Snapshot].Compare(when[a.Snapshot])
	})
	seen := map[string]bool{}
	for _, h := range hits {
		for _, n := range h.Matches {
			if !seen[n.Path] && len(list) < maxFound {
				seen[n.Path] = true
				n.Name = path.Base(n.Path)
				list = append(list, Found{n, h.Snapshot, when[h.Snapshot]})
			}
		}
	}
	return list, nil
}

// Changes is what differs between two versions.
type Changes struct {
	Added   int          `json:"added"`
	Removed int          `json:"removed"`
	Changed int          `json:"changed"`
	Items   []ChangeItem `json:"items"` // the first maxChanges
}

// ChangeItem is one file: "+" added, "-" removed, "M" changed.
type ChangeItem struct {
	Path string `json:"path"`
	Kind string `json:"kind"`
}

const maxChanges = 500

// Compare lists the files that differ between an older and a newer version.
func Compare(ctx context.Context, c store.Config, older, newer string) (Changes, error) {
	out := Changes{Items: []ChangeItem{}}
	r, err := Client(c)
	if err != nil {
		return out, err
	}
	err = r.Stream(ctx, func(m restic.Message) {
		if m.Type != "change" || strings.HasSuffix(m.Path, "/") {
			return
		}
		switch {
		case strings.HasPrefix(m.Modifier, "+"):
			out.Added++
		case strings.HasPrefix(m.Modifier, "-"):
			out.Removed++
		case strings.ContainsAny(m.Modifier, "MT"):
			out.Changed++
			m.Modifier = "M"
		default:
			return
		}
		if len(out.Items) < maxChanges {
			out.Items = append(out.Items, ChangeItem{m.Path, m.Modifier})
		}
	}, "diff", "--no-lock", older, newer)
	return out, err
}

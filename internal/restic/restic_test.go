package restic

import (
	"runtime"
	"testing"
)

func TestPaths(t *testing.T) {
	if runtime.GOOS != "windows" {
		t.Skip("only Windows paths change")
	}
	for snap, local := range map[string]string{
		"/C/Users/Me/My files/a.txt": `C:\Users\Me\My files\a.txt`,
		"/D/x":                       `D:\x`,
	} {
		if got := LocalPath(snap); got != local {
			t.Errorf("LocalPath(%q) = %q, want %q", snap, got, local)
		}
		if got := SnapPath(local); got != snap {
			t.Errorf("SnapPath(%q) = %q, want %q", local, got, snap)
		}
	}
	if got := LocalPath("/home/me/a.txt"); got != "/home/me/a.txt" {
		t.Errorf("a path from a Linux backup became %q", got)
	}
}

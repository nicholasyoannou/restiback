package engine

import (
	"testing"

	"golang.org/x/sys/windows"
)

// lockFile opens a file so that no other program can read it.
func lockFile(t *testing.T, file string) (unlock func()) {
	t.Helper()
	p, _ := windows.UTF16PtrFromString(file)
	h, err := windows.CreateFile(p, windows.GENERIC_READ, 0, nil, windows.OPEN_EXISTING, 0, 0)
	if err != nil {
		t.Fatal(err)
	}
	return func() { windows.CloseHandle(h) }
}

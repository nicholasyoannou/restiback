package main

import (
	"testing"
	"time"

	"github.com/wailsapp/wails/v3/pkg/application"
)

// While Windows creates the window it also handles clicks. A double-click on the tray icon therefore asks for the window
// again in the middle of creating it, on the same thread. That must not wait for itself, and must not make a second one.
func TestAskingForTheWindowWhileItOpens(t *testing.T) {
	defer func() { window = nil }()
	made := 0
	first := &application.WebviewWindow{}
	done := make(chan *application.WebviewWindow)
	go func() {
		var create func() *application.WebviewWindow
		create = func() *application.WebviewWindow {
			if made++; made == 1 && openWindow(create) != nil {
				t.Error("the window is not ready to be shown yet")
			}
			return first
		}
		openWindow(create)
		done <- openWindow(create)
	}()
	select {
	case open := <-done:
		if made != 1 || open != first {
			t.Errorf("made %d windows, want 1 that is found again later", made)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("asking for the window while it opens never returns")
	}
}

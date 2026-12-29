package main

import (
	"embed"
	"fmt"
	"log"
	"os"
	"path/filepath"
	"sync"
	"sync/atomic"
	"time"

	"github.com/wailsapp/wails/v3/pkg/application"
	"github.com/wailsapp/wails/v3/pkg/events"

	"github.com/nicholasyoannou/restiback/internal/platform"
	"github.com/nicholasyoannou/restiback/internal/store"
	"github.com/nicholasyoannou/restiback/internal/update"
)

var version = "0.1.0" // build.ps1 and the release workflow read this line

const appName = "Restiback"

//go:embed all:frontend/dist
var assets embed.FS

//go:embed assets/icon.ico
var icon []byte

var (
	windowLock sync.Mutex // only for the two below. Never hold it while calling Wails, see openWindow
	window     *application.WebviewWindow
	opening    bool

	quitting atomic.Bool
)

// changed tells the window to ask for the current state again.
func changed() {
	if app := application.Get(); app != nil {
		app.Event.Emit("changed")
	}
}

func setAutostart(on bool) error {
	app := application.Get()
	if app == nil {
		return nil
	}
	if on {
		return app.Autostart.EnableWithOptions(application.AutostartOptions{Identifier: appName, Arguments: []string{"--hidden"}})
	}
	return app.Autostart.Disable()
}

func runWindow(hidden bool) {
	app := application.New(application.Options{
		Name:        "Restiback",
		Description: "Backups with restic",
		Icon:        icon,
		Services:    []application.Service{application.NewService(&API{})},
		Assets:      application.AssetOptions{Handler: application.AssetFileServerFS(assets)},
		SingleInstance: &application.SingleInstanceOptions{
			UniqueID:               "restiback",
			OnSecondInstanceLaunch: func(application.SecondInstanceData) { showWindow() },
		},
		Windows: application.WindowsOptions{DisableQuitOnLastWindowClosed: true},
	})

	tray := app.SystemTray.New()
	tray.SetIcon(icon)
	tray.SetTooltip("Restiback")
	menu := app.Menu.New()
	menu.Add("Open Restiback").OnClick(func(*application.Context) { showWindow() })
	menu.Add("Back up everything now").OnClick(func(*application.Context) {
		c, err := store.Load()
		if err != nil {
			return
		}
		for _, f := range c.Folders {
			(&API{}).BackupNow(f.ID)
		}
	})
	menu.AddSeparator()
	menu.Add("Quit").OnClick(func(*application.Context) { quitting.Store(true); app.Quit() })
	tray.SetMenu(menu)
	tray.OnClick(showWindow)

	if !hidden {
		showWindow()
	}
	if c, err := store.Load(); err == nil && c.Storage != nil {
		// Points Windows at this file again after the program was moved or updated.
		if err := schedule(); err != nil {
			log.Print(err)
		}
		if platform.StartsWithWindows(appName) {
			setAutostart(true)
		}
	}
	update.Clean()
	go checkForUpdate(false)
	go watch(tray)
	go connectDrives()
	if err := app.Run(); err != nil {
		log.Fatal(err)
	}
}

// showWindow opens the window, or brings it to the front. Closing really closes it, so while only the
// tray icon is left Restiback needs little memory.
func showWindow() {
	if open := openWindow(newWindow); open != nil {
		open.Restore()
		open.Focus()
	}
}

// openWindow returns the window if there is one, and otherwise creates it. Creating it takes a moment, in which Windows
// can deliver another click on the same thread. That click has nothing left to do, and must not wait for this one.
func openWindow(create func() *application.WebviewWindow) *application.WebviewWindow {
	windowLock.Lock()
	open, busy := window, opening
	opening = open == nil
	windowLock.Unlock()
	if open != nil || busy {
		return open
	}
	w := create()
	windowLock.Lock()
	window, opening = w, false
	windowLock.Unlock()
	return nil
}

func newWindow() *application.WebviewWindow {
	w := application.Get().Window.NewWithOptions(application.WebviewWindowOptions{
		Title: "Restiback", Width: 1080, Height: 740, MinWidth: 820, MinHeight: 560, URL: "/",
		BackgroundColour: application.NewRGB(17, 20, 24), DefaultContextMenuDisabled: true,
	})
	w.OnWindowEvent(events.Common.WindowClosing, func(*application.WindowEvent) {
		windowLock.Lock()
		window = nil
		windowLock.Unlock()
		go tellAboutTray()
	})
	return w
}

// tellAboutTray explains the first time that closing the window leaves the tray icon.
func tellAboutTray() {
	if quitting.Load() {
		return
	}
	first := false
	err := store.Update(func(c *store.Config) error {
		first = !c.TrayExplained
		c.TrayExplained = true
		return nil
	})
	if err == nil && first {
		platform.Notify("Restiback is still in the tray", "Click its icon to open it again. To close it completely, right-click the icon and choose Quit. Scheduled backups run either way.")
	}
}

// watch notices what other Restiback processes write, and keeps the window and tray up to date.
func watch(tray *application.SystemTray) {
	var last time.Time
	tooltip := ""
	for ; ; time.Sleep(time.Second) {
		newest := modified("config.json")
		if t := modified("runs"); t.After(newest) {
			newest = t
		}
		if !newest.After(last) {
			continue
		}
		last = newest
		changed()
		text := "Restiback"
		if runs, err := store.Runs(10); err == nil {
			for _, r := range runs {
				if r.Active() {
					text = fmt.Sprintf("Restiback: %s %.0f%%", r.Name, r.Progress.Percent*100)
				}
			}
		}
		if text != tooltip {
			tooltip = text
			tray.SetTooltip(text)
		}
	}
}

func modified(name string) time.Time {
	info, err := os.Stat(filepath.Join(store.Dir(), name))
	if err != nil {
		return time.Time{}
	}
	return info.ModTime()
}

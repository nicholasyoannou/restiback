package main

import (
	"context"
	"errors"
	"time"

	"github.com/wailsapp/wails/v3/pkg/application"
	"golang.org/x/mod/semver"

	"github.com/nicholasyoannou/restiback/internal/platform"
	"github.com/nicholasyoannou/restiback/internal/store"
	"github.com/nicholasyoannou/restiback/internal/update"
)

const checkEvery = 24 * time.Hour

// offered is the newer version to tell the user about, if any.
func offered(c store.Config) *store.Release {
	r := c.Update.Release
	if r == nil || update.Repository == "" || r.Version == c.Update.Skipped || semver.Compare("v"+r.Version, "v"+version) <= 0 {
		return nil
	}
	return r
}

// checkForUpdate looks for a newer version, once a day unless asked, and tells the user once per version.
// It never downloads or installs anything.
func checkForUpdate(asked bool) error {
	c, err := store.Load()
	if err != nil || update.Repository == "" {
		return err
	}
	if !asked && (!c.Settings.CheckUpdates || time.Since(c.Update.LastCheck) < checkEvery) {
		return nil
	}
	r, err := update.Check(context.Background(), version)
	if err != nil {
		return err // offline, most likely; the next tick tries again
	}
	tell := false
	err = store.Update(func(c *store.Config) error {
		c.Update.LastCheck, c.Update.Release = time.Now(), r
		if asked {
			c.Update.Skipped = "" // the user wants to know after all
		}
		if n := offered(*c); n != nil && n.Version != c.Update.Notified {
			c.Update.Notified, tell = n.Version, !asked
		}
		return nil
	})
	if tell {
		platform.Notify("Restiback "+r.Version+" is available", "Open Restiback to see what is new and to update.")
	}
	changed()
	return err
}

// CheckForUpdate looks for a newer version now.
func (a *API) CheckForUpdate() error { return plain(checkForUpdate(true)) }

// SkipUpdate stops offering one version. The next one is offered again.
func (a *API) SkipUpdate(version string) error {
	defer changed()
	return store.Update(func(c *store.Config) error { c.Update.Skipped = version; return nil })
}

// InstallUpdate downloads and installs the newest version. The window calls it only when the user clicks Update now.
func (a *API) InstallUpdate() error {
	lock := store.WorkLock()
	if free, err := lock.TryLock(); err != nil || !free {
		return update.ErrBusy
	}
	lock.Unlock() // the setup program checks again itself
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Minute)
	defer cancel()
	r, err := update.Check(ctx, version)
	if err != nil {
		return plain(err)
	}
	if r == nil {
		return errors.New("you already have the newest version")
	}
	file, err := update.Download(ctx, *r)
	if err != nil {
		return plain(err)
	}
	return update.Install(file)
}

// OpenReleasePage shows the release on GitHub in the browser.
func (a *API) OpenReleasePage() error {
	c, err := store.Load()
	if err != nil || c.Update.Release == nil {
		return err
	}
	return application.Get().Browser.OpenURL(c.Update.Release.Page)
}

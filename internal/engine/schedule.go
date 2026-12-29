package engine

import (
	"bytes"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/nicholasyoannou/restiback/internal/platform"
	"github.com/nicholasyoannou/restiback/internal/store"
)

const (
	retryAfter       = time.Hour
	cleanupEvery     = 7 * 24 * time.Hour
	restoreTestEvery = 30 * 24 * time.Hour
)

// slot is the most recent moment at or before now when the schedule wanted a backup.
func slot(s store.Schedule, now time.Time) time.Time {
	at, err := time.Parse("15:04", s.At)
	if err != nil {
		at = time.Date(0, 1, 1, 12, 0, 0, 0, time.UTC)
	}
	today := time.Date(now.Year(), now.Month(), now.Day(), at.Hour(), at.Minute(), 0, 0, now.Location())
	switch s.Every {
	case "hourly":
		return now.Truncate(time.Hour)
	case "daily":
		if today.After(now) {
			today = today.AddDate(0, 0, -1)
		}
		return today
	case "weekly":
		t := today.AddDate(0, 0, -((int(now.Weekday()) - s.Weekday + 7) % 7))
		if t.After(now) {
			t = t.AddDate(0, 0, -7)
		}
		return t
	}
	return time.Time{}
}

// Next is when the schedule wants the next backup, or zero for manual folders.
func Next(s store.Schedule, now time.Time) time.Time {
	last := slot(s, now)
	switch s.Every {
	case "hourly":
		return last.Add(time.Hour)
	case "daily":
		return last.AddDate(0, 0, 1)
	case "weekly":
		return last.AddDate(0, 0, 7)
	}
	return time.Time{}
}

// due reports whether a folder needs a backup now, given its runs, newest first.
func due(f store.Folder, runs []store.Run, now time.Time) bool {
	want := slot(f.Schedule, now)
	if want.IsZero() {
		return false
	}
	for _, r := range runs {
		if r.Kind != store.KindBackup || r.FolderID != f.ID {
			continue
		}
		if r.Active() && platform.ProcessRunning(r.PID, program()) {
			return false
		}
		if r.Started.Before(want) {
			return true
		}
		switch r.Status {
		case store.StatusOK, store.StatusPartial, store.StatusCancelled:
			return false
		}
		return r.Detail == interrupted || now.Sub(r.Started) >= retryAfter
	}
	return true
}

// LastGood is when a folder was last backed up successfully.
func LastGood(id string, runs []store.Run) time.Time {
	if r := lastGood(id, runs); r != nil {
		return r.Started
	}
	return time.Time{}
}

func lastGood(id string, runs []store.Run) *store.Run {
	for i, r := range runs {
		if r.Kind == store.KindBackup && r.FolderID == id && (r.Status == store.StatusOK || r.Status == store.StatusPartial) {
			return &runs[i]
		}
	}
	return nil
}

// Tick is what Windows runs every 15 minutes. It does whatever is due, then ends.
func Tick() error {
	c, err := store.Load()
	if err != nil {
		return err
	}
	if c.Storage == nil || len(c.Folders) == 0 {
		return nil
	}
	MarkInterrupted()
	runs, err := store.Runs(0)
	if err != nil {
		return err
	}
	now := time.Now()
	if !(c.Settings.OnlyOnPower && platform.OnBattery()) {
		for _, f := range c.Folders {
			if due(f, runs, now) {
				Backup(f)
			}
		}
		if now.Sub(c.State.LastCleanup) > cleanupEvery && everBackedUp(c, runs) {
			alert(c, Do(store.NewRun(store.KindCleanup, "Weekly clean-up")))
		}
		if now.Sub(c.State.LastRestoreTest) > restoreTestEvery && everBackedUp(c, runs) {
			alert(c, Do(store.NewRun(store.KindRestoreTest, "Monthly restore test")))
		}
	}
	return warnIfStale(c, now)
}

func everBackedUp(c store.Config, runs []store.Run) bool {
	for _, f := range c.Folders {
		if !LastGood(f.ID, runs).IsZero() {
			return true
		}
	}
	return false
}

// Backup backs up one folder in this process and sends alerts.
func Backup(f store.Folder) *store.Run {
	run := store.NewRun(store.KindBackup, f.Name)
	run.FolderID = f.ID
	Do(run)
	Alert(run)
	return run
}

// interrupted is the detail of a run whose process disappeared. There is no reason to wait before trying that again.
const interrupted = "interrupted"

// MarkInterrupted closes records of runs whose process is gone, for example after a power cut.
func MarkInterrupted() {
	runs, _ := store.Runs(50)
	for _, r := range runs {
		now := time.Now()
		if r.PID == 0 && now.Sub(r.Started) < time.Minute {
			continue // its process is still starting
		}
		if r.Active() && !platform.ProcessRunning(r.PID, program()) {
			r.Finished, r.Status, r.Phase = &now, store.StatusFailed, ""
			r.Detail = interrupted
			r.Error = "Interrupted, for example because the PC was turned off. The next run carries on from here."
			r.Save()
		}
	}
}

func warnIfStale(c store.Config, now time.Time) error {
	if c.Settings.StaleDays <= 0 || now.Sub(c.State.LastStaleAlert) < 24*time.Hour {
		return nil
	}
	runs, err := store.Runs(0)
	if err != nil {
		return err
	}
	var late []string
	for _, f := range c.Folders {
		last := LastGood(f.ID, runs)
		if f.Schedule.Every != "manual" && !last.IsZero() && now.Sub(last) > time.Duration(c.Settings.StaleDays)*24*time.Hour {
			late = append(late, f.Name)
		}
	}
	if len(late) == 0 {
		return nil
	}
	text := fmt.Sprintf("No backup of %s in the last %d days.", strings.Join(late, ", "), c.Settings.StaleDays)
	platform.Notify("Backups are behind", text)
	post(c.Settings.AlertURL, false, text)
	return store.Update(func(c *store.Config) error { c.State.LastStaleAlert = now; return nil })
}

// Alert tells the user about a finished run when it needs attention.
func Alert(run *store.Run) {
	if c, err := store.Load(); err == nil {
		alert(c, run)
	}
}

func alert(c store.Config, run *store.Run) {
	switch run.Status {
	case store.StatusFailed:
		platform.Notify(run.Name+" failed", run.Error)
		post(c.Settings.AlertURL, false, run.Name+" failed: "+run.Error)
	case store.StatusOK, store.StatusPartial:
		if run.Kind == store.KindBackup {
			post(c.Settings.AlertURL, true, "")
		}
	}
}

// post sends to a Discord webhook (failures only) or pings a Healthchecks.io style address.
func post(address string, ok bool, text string) {
	u, err := url.Parse(address)
	if err != nil || u.Scheme != "https" {
		return
	}
	client := http.Client{Timeout: 20 * time.Second}
	var resp *http.Response
	if strings.HasSuffix(u.Hostname(), "discord.com") {
		if ok {
			return
		}
		body, _ := json.Marshal(map[string]any{"content": text, "allowed_mentions": map[string]any{"parse": []string{}}})
		resp, err = client.Post(address, "application/json", bytes.NewReader(body))
	} else {
		if !ok {
			address = strings.TrimSuffix(address, "/") + "/fail"
		}
		resp, err = client.Get(address)
	}
	if err == nil {
		resp.Body.Close()
	}
}

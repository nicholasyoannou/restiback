// Restiback backs up folders with restic, frees up space on this PC, and brings things back.
package main

import (
	"bufio"
	"context"
	"errors"
	"flag"
	"fmt"
	"os"
	"strings"
	"time"

	"github.com/nicholasyoannou/restiback/internal/cloud"
	"github.com/nicholasyoannou/restiback/internal/engine"
	"github.com/nicholasyoannou/restiback/internal/platform"
	"github.com/nicholasyoannou/restiback/internal/store"
)

func main() {
	if len(os.Args) < 2 || strings.HasPrefix(os.Args[1], "--") {
		runWindow(len(os.Args) > 1 && os.Args[1] == "--hidden")
		return
	}
	var err error
	switch os.Args[1] {
	case "tick": // Windows Task Scheduler runs this every 15 minutes
		checkForUpdate(false)
		err = engine.Tick()
		connectDrives()
	case "job": // the window starts one of these per backup, restore or offload, so closing it stops nothing
		err = runJob(os.Args[2:])
	case "connect": // for scripts and for moving an existing restic setup over
		err = connect(os.Args[2:])
	case "stop": // the installer, before it replaces the program
		err = stop()
	case "uninstall": // the uninstaller
		err = uninstall(len(os.Args) > 2 && os.Args[2] == "--forget")
	default:
		err = fmt.Errorf("unknown command %q", os.Args[1])
	}
	if err != nil {
		fmt.Fprintln(os.Stderr, "restiback:", err)
		os.Exit(1)
	}
}

func runJob(args []string) error {
	if len(args) != 1 {
		return fmt.Errorf("usage: restiback job ID")
	}
	run, err := store.LoadRun(args[0])
	if err != nil {
		return err
	}
	engine.Do(run)
	engine.Alert(run)
	return nil
}

// connect uses an existing SFTP storage and key. The backup password is read from standard input.
func connect(args []string) error {
	f := flag.NewFlagSet("connect", flag.ContinueOnError)
	name := f.String("name", "My storage", "name to show")
	host := f.String("host", "", "server")
	port := f.Int("port", 22, "port")
	user := f.String("user", "", "user name")
	key := f.String("key", "", "private key file")
	known := f.String("known-hosts", "", "known_hosts file")
	dir := f.String("path", "", "folder of the restic repository on the server")
	cache := f.String("cache", "", "cache folder")
	if err := f.Parse(args); err != nil {
		return err
	}
	password, err := bufio.NewReader(os.Stdin).ReadString('\n')
	if password = strings.TrimRight(password, "\r\n"); password == "" {
		return fmt.Errorf("no backup password on standard input: %v", err)
	}
	s := store.Storage{Kind: "sftp", Name: *name, Address: sftpAddress(*user, *host, *dir),
		SSH: &store.SSH{Host: *host, Port: *port, User: *user, KeyFile: *key, KnownHosts: *known}}
	if err := store.Update(func(c *store.Config) error { c.Settings.CacheDir = *cache; return nil }); err != nil {
		return err
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Minute)
	defer cancel()
	if err := useStorage(ctx, s, "", password, false); err != nil {
		return err
	}
	fmt.Println("Connected.")
	return nil
}

func connectDrives() {
	c, err := store.Load()
	if err != nil || c.Storage == nil {
		return
	}
	for _, d := range c.Drives {
		if d.AutoConnect {
			if err := connectDrive(c, d); err != nil {
				platform.Notify("Could not connect "+d.Name, engine.Explain(err))
			}
		}
	}
}

// stop closes the window and tray icon. It refuses while a backup, restore or offload is at work.
func stop() error {
	lock := store.WorkLock()
	if ok, err := lock.TryLock(); err != nil || !ok {
		return errors.New("a backup or restore is running")
	}
	defer lock.Unlock()
	return platform.StopOthers()
}

// uninstall undoes what Restiback set up in Windows. Backups in the storage are never touched.
func uninstall(forget bool) error {
	if err := stop(); err != nil {
		return err
	}
	c, err := store.Load()
	if err != nil {
		return err
	}
	for _, d := range c.Drives {
		if err := cloud.Disconnect(d); err != nil {
			return err
		}
	}
	platform.Unschedule() // fails when there is nothing to remove
	platform.RemoveFromStartup(appName)
	if !forget {
		return nil
	}
	return errors.Join(platform.ForgetSecrets(), os.RemoveAll(store.Dir()))
}

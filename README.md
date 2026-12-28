# Restiback

Encrypted backups for Windows that are easy to set up, with a way to move old projects off your PC and bring them back later. Restiback is a window on top of [restic](https://restic.net), so your backups can always be opened without it.

> Restiback is new. Test a restore before you rely on it, and keep a second copy of anything you cannot lose.

![The overview, with one backed-up folder and recent activity](docs/screenshot.png)

## What it does

- **Backs up folders** every hour, day or week, or when you ask. Backups run even when the window is closed, and catch up after the PC was off.
- **Skips what can be rebuilt**, such as `node_modules` and Rust build folders, plus anything you add.
- **Keeps versions.** Bring back one file, a folder or everything from any earlier backup. Restoring never overwrites what is on your PC.
- **Keeps folders forever** when you switch that on, so nothing in them expires.
- **Offloads projects.** Restiback saves a permanent copy, reads it back and compares every byte, and only then removes the folder from your PC. One click brings it back.
- **Clears rebuildable folders** to free up space, only where it can tell that a tool will make them again.
- **Cloud drives:** folders that live in your storage and open like a normal drive.
- **Tells you when something is wrong:** a Windows notification when a backup fails or none has run for days, and optionally a Discord or Healthchecks.io message. It also restores a few random files every month and compares them.

Backups can go to a Hetzner Storage Box, a USB drive or folder, S3 storage, your own SFTP server, or any address restic accepts. Cloud drives need a Storage Box or an SFTP server.

## Install

Run `Restiback-x.y.z-setup.exe`. It installs for your user only and does not ask for administrator rights. A short guide then asks where your backups should go. Restiback downloads restic by itself and checks the download against the publisher's checksum.

To update, run a newer setup file. While a backup or restore is running it changes nothing and asks you to try again later. Uninstalling removes the program, its schedule and its startup entry. Your backups always stay, and you choose whether your settings and saved password go.

The setup file is not code-signed yet, so Windows may warn about it. Because Restiback schedules itself to run backups, Windows Defender may also block it as suspicious.

**Do not lose your backup password.** Nobody can open the backups without it. Settings has a recovery sheet to print.

## Build

You need Windows 10 or later, [Go](https://go.dev) 1.27 and [Node.js](https://nodejs.org) 22 or later.

```powershell
go install github.com/wailsapp/wails/v3/cmd/wails3@v3.2.0
.\build.ps1
```

The results are `bin\Restiback.exe` and, if [NSIS](https://nsis.sourceforge.io) is on the PATH, the setup file. `go test ./...` runs the tests. They use real backups in temporary folders and need `restic` on the PATH; the cloud drive test also needs `rclone` and WinFsp. Tests are skipped when a program is missing, so use `-v` to see which ones ran.

Set `RESTIBACK_HOME` to another folder to try things out without touching your own settings and passwords.

[How it works](docs/design.md) explains the design.

## Licence

[MIT](LICENSE)

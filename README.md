<p align="center"><img src="assets/icon.png" width="88" alt=""></p>
<h1 align="center">Restiback</h1>
<p align="center">Encrypted backups for Windows, and a safe way to move old projects off your PC and back again.</p>
<p align="center">
  <a href="../../releases/latest"><b>Download for Windows</b></a> &nbsp;·&nbsp;
  <a href="docs/design.md">How it works</a> &nbsp;·&nbsp;
  <a href="../../issues">Report a problem</a>
</p>
<p align="center"><a href="../../actions/workflows/ci.yml"><img src="../../actions/workflows/ci.yml/badge.svg" alt="CI status"></a></p>

<picture>
  <source media="(prefers-color-scheme: dark)" srcset="docs/images/overview-dark.png">
  <img src="docs/images/overview-light.png" alt="The overview: everything is backed up, with the folder and recent activity below">
</picture>

Restiback is a window on top of [restic](https://restic.net). Your backups are normal restic backups, so you can always open them without Restiback.

Restiback was put together for the primary purpose of being able to offload projects onto cloud storage without wanting to put the projects on a Git server. Whether that be Hetzner Cloud Storage or whatever external storage, it uses Restic to make this easier to manage, and keep an eye on. This tool is primarily to manage backups of my own projects and workflows, but is open sourced for public use. Before you use this project, you might want to consider [BackRest](https://github.com/garethgeorge/backrest) which is a more advanced, well-maintained solution compared to this. Nevertheless, if you want to contribute to this project by all means feel free to send a PR across.

## What you can do with it

**Back up folders.** Every hour, day or week, or when you ask. It works while the window is closed and catches up after your PC was off. Things that can be downloaded or built again, such as `node_modules`, are left out, and you can leave out more.

**Bring back any version.** One file, a folder or everything, from any earlier backup. Search by name across all versions. Restoring never overwrites what is on your PC.

**Move old projects off your PC.** Offloading saves a permanent copy, downloads it again to check it, and only then removes the folder. It never expires, and one click brings it back.

<picture>
  <source media="(prefers-color-scheme: dark)" srcset="docs/images/space-dark.png">
  <img src="docs/images/space-light.png" alt="Free up space: a list of projects with their size and an Offload button">
</picture>

**Clear out what can be rebuilt.** Finds folders such as `node_modules` and Rust's `target`, and only offers those it knows a tool will make again.

**Keep big files in the cloud.** A cloud drive opens like a normal drive, but its files live in your storage.

**Know when something is wrong.** You get a Windows notification when a backup fails or none has run for days. Messages to Discord or Healthchecks.io are optional. If a folder contains links to a folder somewhere else, only the links are saved, so Restiback tells you and offers to back up that folder too. Every month Restiback restores a few random files to check that your backups work.

## Where backups can go

| Storage | Backups | Cloud drives |
|---|:---:|:---:|
| Hetzner Storage Box | ✓ | ✓ |
| Your own server (SFTP) | ✓ | ✓ |
| USB drive, other disk or network folder | ✓ | |
| S3 storage, such as Backblaze B2 or Cloudflare R2 | ✓ | |
| Any other [restic address](https://restic.readthedocs.io/en/stable/030_preparing_a_new_repo.html) | ✓ | |

## Get started

1. [Download the setup file](../../releases/latest) and run it. It installs for you only and needs no administrator rights.
2. Choose where your backups go, and a backup password. Restiback downloads restic by itself.
3. Pick a folder. The first backup starts right away.

> [!IMPORTANT]
> Nobody can open your backups without the backup password, and it cannot be reset. Keep it somewhere other than this PC. Settings has a recovery sheet to print.

## Updates

Restiback asks GitHub once a day whether there is a new version, and tells you. It downloads and installs nothing until you click **Update now**. You can skip a version, or switch the check off in Settings.

## Privacy

Restiback has no accounts and collects nothing. It connects to your storage, to GitHub for the update check, to the publishers of restic, rclone and WinFsp when it needs to download them, and to an alert address if you enter one.

## Questions

<details>
<summary><b>Is offloading the same as syncing?</b></summary>

No. Syncing keeps two places the same, so deleting a file deletes it in both. Offloading keeps the copy when the folder leaves your PC.
</details>

<details>
<summary><b>What happens to a folder I delete myself?</b></summary>

It stays in the backups made before you deleted it. With <b>Keep forever</b> on, those never expire. Otherwise they are thinned out over about a year.
</details>

<details>
<summary><b>Can I use a restic backup I already have?</b></summary>

Yes. Choose the same storage, and enter the folder it is in and its password. Nothing is uploaded again.
</details>

<details>
<summary><b>How is this different from Backrest?</b></summary>

<a href="https://github.com/garethgeorge/backrest">Backrest</a> is a more mature restic interface that also runs on Linux, macOS and servers, and that you use in a browser. Restiback is a Windows app for one PC, with offloading and cloud drives.
</details>

## Build it yourself

You need Windows 10 or later, [Go](https://go.dev) 1.27, [Node.js](https://nodejs.org) 22 or later, and [NSIS](https://nsis.sourceforge.io) for the setup file.

```powershell
go install github.com/wailsapp/wails/v3/cmd/wails3@v3.2.0
.\build.ps1
```

`go test -v ./...` runs the tests. They make real backups in temporary folders and need restic, rclone and WinFsp. Tests skip themselves when one is missing. Set `RESTIBACK_HOME` to another folder to try things out without touching your own settings and passwords. Nothing is scheduled then.

To release, change the version in `window.go` and push a matching tag such as `v0.2.0`. GitHub builds the setup file into a draft release. Users are told about it once you publish the draft.

## Licence

[MIT](LICENSE). Found a security problem? See [SECURITY.md](SECURITY.md).

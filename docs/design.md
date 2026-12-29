# How Restiback works

## Parts

- `main.go` has three ways to start: the window and tray icon, `tick`, and `job`. All three are the same `Restiback.exe`.
- Windows Task Scheduler runs `Restiback.exe tick` every 15 minutes. It does whatever is due, then ends. Nothing has to stay in memory for backups to run.
- The window starts `Restiback.exe job ID` for each backup, restore or offload. Closing the window does not stop the job.
- The processes share one folder, `%USERPROFILE%\.restiback`: `config.json` for settings, `runs\` with one file per job including its progress, and `work.lock` so only one job works at a time.
- Closing the window really closes it. Only the tray icon stays, which avoids keeping a browser engine in memory.

Every restic process is tied to the Restiback process that started it, so none keeps running after a crash.

The setup program first runs its own `Restiback.exe stop`, which closes other copies and refuses while `work.lock` is held. The uninstaller runs `Restiback.exe uninstall`, which also disconnects cloud drives, and refuses while files are still uploading.

Passwords are in the Windows Credential Manager, never in `config.json`. They reach restic through its environment, not its command line.

## Snapshots

Each folder backup is a restic snapshot with the tag `folder:ID`. An offloaded project is a snapshot with the tag `offload`.

The weekly clean-up asks restic to forget old snapshots one folder tag at a time, and skips folders that are kept forever. Because it never asks about the `offload` tag, offloaded projects cannot expire.

The list of offloaded projects is read from the storage, so it is also there on a new PC.

## Links

Restic saves a link or junction to a folder as a link, without what is in that folder. While Restiback walks through a folder to read ahead, it also follows each link to see where it ends. Folders that are not part of any backed-up folder are listed with the backup, and the window offers to add them. Several folders next to each other are offered as the one folder they are in, but never as a whole drive, the user's own folder or a folder around the one being backed up. The warning is about folders only: a link to a single file elsewhere is not reported.

## Speed

The first backup of many small text files is slow, because Windows Defender scans each file when it is opened, and restic opens files one after another. Restiback reads small new files shortly before restic, several at a time, so part of that work is done already. In a folder of JSON files on a laptop this gave 30 to 56 files a second instead of 21 to 33. Defender itself managed 50 to 110. Images go at several hundred a second. Nothing is excluded from scanning.

Restiback counts the files itself on the first backup. Later backups only open files that changed, and use the totals of the backup before.

Windows gives scheduled tasks low disk priority by default, which holds a backup up while other programs use the disk. Restiback's task asks for normal disk priority, and gives restic a low CPU priority instead.

Time left is estimated from what files and bytes have each cost so far, because a folder of small files says nothing about how long a video takes to upload.

## Offloading

Offloading deletes files, so it is the strictest part. The folder is removed only when every step passes:

1. Refuse system folders, whole drives and user profiles, and folders that hold the backups or Restiback itself.
2. Save a snapshot. Stop if any file could not be read.
3. Check the saved copy. Projects of up to 2000 files and 1 GB are streamed back and compared byte by byte. For bigger ones that would take days, because each small file is a separate request. There, restic downloads everything the snapshot consists of and checks it against its checksums, which were made when the files were read from this PC. The snapshot's list of files then stands in for the comparison.
4. Rename the folder. Windows refuses this while any file in it is open.
5. Check that every file is in the checked copy with the same size and time, or is in a folder that was left out on purpose. Otherwise rename the folder back.
6. Delete it.

## Restoring

Restores go into a temporary folder next to the target, which is renamed at the end. An interrupted restore therefore never looks finished. If the target exists, the restored copy gets “(restored)” in its name.

## Storage logins

For SFTP, the password is used once to install a new key on the server. The server's identity is remembered at that moment, and later connections are refused if it changes.

## Updates

Release builds know which GitHub repository they came from. Once a day the program asks GitHub for the newest published release and compares versions. It then shows a notification, once per version, and a banner in the window.

**Update now** downloads the setup file, checks it against the checksum GitHub publishes for it, and runs it. The setup program refuses while a backup or restore is running, so an update never interrupts one. Copies built by hand have no repository and never check.

This trusts GitHub and whoever can publish a release there. The setup file is not signed yet.

## Not included

- **Two-way sync.** Restic makes backups. Cloud drives cover using the same files on several PCs.
- **Browsing old versions as a drive.** Restic cannot do that on Windows yet.
- **macOS and Linux.** Everything specific to Windows is in `internal/platform`.

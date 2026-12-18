# Changelog

All notable changes are listed here. The format follows [Keep a Changelog](https://keepachangelog.com/en/1.1.0/), and
versions follow [semantic versioning](https://semver.org/): a release that adds something raises the minor number, one
that only fixes raises the patch number. Each release's section here is its release notes.

## [Unreleased]

## [0.5.1] - 2026-12-18

Fixes the demo's sums after a deletion and what its now screen shows of deleted files, and the help screen on a narrow
terminal.

### Fixed

- In the demo, deleting java's log and then the folder it was in counted the log's 2 GB as held twice, so the folder
  gave back 2 GB too little. The now screen showed the files deleted from the demo as if they were still there, and the
  backup writing into a deleted folder. Its list of files said java's log was not written to lately, though its folder
  said it was.
- The help screen cut short what duxt is on a narrow terminal.
- The Korean footer says when a scan was measured more plainly.

## [0.5.0] - 2026-12-18

Adds a demo of the screen on a made-up server, to try every key, deleting as well, also as a container image that needs
nothing installed, and a weekly comparison with the GNU du of the newest coreutils.

### Added

- `duxt browse --demo` opens the screen on a made-up server's `/srv`, where every key can be tried, deleting as well;
  nothing of the computer is read or deleted. Its clock and disk go on as a real one's would.
- The demo image: `docker run --rm -it ghcr.io/kanggu12/du-xt-demo` opens the same without installing anything, for
  x64 and arm64, and each release has its own.
- Once a week duxt is compared with the GNU du of the newest coreutils, in Debian sid, Fedora Rawhide and Arch Linux,
  with every case. It agrees with coreutils 9.12 to the byte.

## [0.4.2] - 2026-12-18

Fixes eleven faults across duxt. Among them, `duxt delete` and the screen keep a folder that a service or a container
has a mount in, `--time-limit` holds while a folder is opened, and the `duxt diff` table shows a folder that was moved.

### Fixed

- `duxt delete` and the screen keep a folder when a service or a container has something mounted on a folder in it,
  which only they see. Deleting it took that mount away from them. What is mounted between the list and the answer
  stays as well, and what was looked at is held until it is deleted, so that a new file with its name cannot pass for
  it where the filesystem records no time of making.
- The `duxt diff` table shows a folder that was moved or renamed in a folder that kept its size, with its whole path. It
  left such a folder out before. A moved folder in another one that changed has a row of its own as well, unless a row
  ends at it.
- `--time-limit` and Ctrl-C hold while a folder is opened, which a server that does not answer could make wait
  without end. The CSV of a folder with GPFS mounted below it has the column `tape`, as JSON and Prometheus have it.
- The releases are built with the newest Go patch, which has the standard library's security fixes, and the build
  stops on an older one. 0.4.1 was built with Go 1.26.11.
- `diff` passes over a saved scan that cannot be read to its end, as one that was stopped, and says which it was.
- `save -o` puts the scan in the place of the file of that name at once, when that keeps its owner, rights and names,
  so that a program that is killed while it writes leaves the older scan.
- `duxt now` names the program that it saw writing a file first, before those that only hold it open for writing, as
  the programs that a shell started do.
- `duxt tape` off GPFS calls what has no space on the disk the holes of sparse files, and no longer says that
  `mmlsattr` is missing.
- `-d` takes any depth, as du does. `grew --since 100y` says that it is before 1970, as a date before 1970 does.
  `diff --from` of a file that cannot be read names it, and its JSON has `top` null then when no folder was given.
- In the help of the screen, Home, End, `g` and `G` go to its top and end, and `n` opens the now screen as it does
  among the folders. The now screen turns as fast as the others.
- Korean: no particle right after a number, and the lines of `duxt doctor` end with a verb. `-v` is in small letters
  as the other options.

## [0.4.1] - 2026-12-17

Fixes ON TAPE, which small files could hide in 0.4.0, and `duxt tape` with programs of IBM that hang or leave
programs behind; the screen shows what is on tape only.

### Added

- The screen shows *tape only* beside the length, on GPFS or with `--tape`, and takes `--older-than`, `--tape` and
  `--no-tape`. `duxt` with no folder opens it also with the options of the scan that it takes.
- `--older-than 30` is 30 days.
- JSON of `duxt tape` has `mmlsattr`, which says whether it was there.

### Fixed

- ON TAPE is added up file by file. In 0.4.0 it was each folder's length less its space on the disk, so the small files
  of a folder, each of which takes more space than its length, could hide what is on tape.
- A scan that reaches GPFS below the folder given, as `duxt /` does, is gentle and shows ON TAPE of the files on GPFS,
  unless `-x` is given. A gentle scan counts the CPUs that a container has, not those of the machine.
- `mmlsattr` and `eeadm task list` are held to `--time-limit`, and a run of `mmlsattr` that does not end in a minute
  stops the asking. When one of them leaves a program running, duxt no longer waits for it, and stops it when the run
  failed or the program kept their output open. `duxt tape` ends with 1 when they did not tell all that was asked.
- `duxt tape` looks at 100 names at most for each file of its sample, and no longer reads all of a large folder for a
  few files.
- `duxt tape` on a single file asks `mmlsattr` about it. Rows that nothing is known of show `-` instead of 0, and the
  legend says so. In a narrow terminal DISK and LENGTH leave before M, P and R, which leave with the legend, and ON TAPE
  stays longest. With `--sample 0` it no longer says that `mmlsattr` is missing.
- A file given by itself that `--older-than` leaves out counts no item and no owner.
- `--punch` writes its script also when the scan reached `--time-limit` or could not read a part, and not after Ctrl-C
  or a signal, which it says.
  Before the scan it checks that the file is not there yet, and it refuses `--exclude` and a file given in place of a
  folder. Its policy counts the days to the second and looks at both reading and writing; in 0.4.0 it counted days of
  the calendar and looked at reading only.
- A share of the length on tape is not written as 0% or 100% when it is neither: it has two decimals at most, then
  `>99.99%` or `<0.01%`. `duxt check` on a folder of no length says so. A file whose space on the disk is not known
  adds nothing to ON TAPE.
- `--sample` takes a number of 0 or more and says so otherwise, `--min-tape=` with no value says what is wrong, and
  `--older-than 0d` says that it needs more than 0.

## [0.4.0] - 2026-12-17

Adds IBM Storage Scale (GPFS) with Storage Archive: what is on tape, which files are on the disk, on tape or both, and a
gentler scan on a filesystem that many computers share. `--older-than` counts only the files not used for a while.

### Added

- On GPFS the table has ON TAPE, the length that has no space on the disk and is on tape only, and a line under it with
  the sum for the folder. JSON has `tape` for each folder, CSV a column, and Prometheus `duxt_tape_bytes`. `--tape`
  shows it on any filesystem, where it is the holes of sparse files, and `--no-tape` leaves it out.
- `duxt tape FOLDER` shows, for each entry right in the folder, how many of a sample of its files are on tape only (M),
  on the disk and on tape (P) and on the disk only (R), from `mmlsattr`. `--resident` shows only the entries with R,
  `--tasks` the tasks of Storage Archive that run, and `--punch` writes a script with a policy that gives back the space
  on the disk of the P files, for root to run on a node of Storage Archive.
- `duxt check --min-tape=80` ends with 3 when less than 80% of the length is on tape only.
- `--gentle`: a scan runs at the lowest CPU priority and in the idle I/O class, as `nice -n 19` and `ionice -c 3`, and
  reads as many folders at once as there are idle CPUs, up to 8. It is on by itself on GPFS; `--no-gentle` turns it off.
- `--older-than 90d` counts only the files not read or written in that time, for `duxt`, `by`, `check` and `tape`.
- `duxt doctor` says on GPFS whether `mmlsattr` and `eeadm` are there.

### Changed

- A terminal that is closed stops duxt as Ctrl-C does, in order, unless `nohup` started it. The programs that duxt
  started stop with it.

## [0.3.1] - 2026-12-17

Fixes scans that missed what was renamed while they ran, a crash on the screen, and answers that were wrong in rare
places.

### Fixed

Scans:

- What was renamed while its folder was read could be missed, or count twice, with nothing said of it. It counts once
  now, under its new name, and a scan that cannot find it says that it is not complete.
- In a large folder in which programs make and delete folders all the time, such as `/tmp` of a build server, a scan
  often said that it is not complete.
- A sparse file of exabytes with several names was said to be too large for a number.
- Folders tens of thousands deep took long: 100,000 take 2.6 seconds in place of 12.
- Names of groups were missing after one with thousands of members.

The screen:

- `q` in the review of a deletion crashed it. Nothing had been deleted then.
- The selected row stays selected when the folder is measured again and the order changes.
- What was deleted leaves the list of the largest files at once, and what was gone before that is not said to stay. What
  could not be deleted comes before the names of what is gone.
- The header no longer says how soon the disk is full after something was written once.
- Ctrl-Z gives the terminal back to the shell, and the screen ends when its terminal is closed. In a terminal that only
  adds text (`TERM=dumb`), `duxt` writes a table in place of it.
- The help wraps in narrow windows, and the colors are told apart with 16 of them, or none.

Commands:

- `duxt now` took a new hard link to an older file for a new file, and missed files that a service opened before it had
  mounts of its own, such as its log. In a container that may not watch a disk, it says so and looks at the sizes only.
- `duxt diff` compared patterns such as `--exclude=./cache` with another path than the saved scan had, and showed what
  they leave out as new.
- `save`, `diff` and `doctor` took `link/..` for the folder of the link, and not for the one above where it leads.
- Two saves into one file at the same time left a mix of both, and a first save could fail beside another that failed. A
  saved scan with a path of more than 1 MiB could not be read back.
- `duxt diff`, `now` and `delete` with `--json` write JSON also when they fail.
- The last line of `duxt grew`, for the folders that it leaves out, had only the new files, and not what was written to
  older ones.
- An option that takes no value refuses one, and an empty name of a file is an error.
- `duxt doctor` waited forever for a pipe.
- The install script puts the program in place in one step, so that a full disk leaves the one that is there.

## [0.3.0] - 2026-12-17

Deletes what fills the disk: from the screen or with `duxt delete`, after it has shown what goes and what comes back.

### Added

- `duxt delete PATH ...` measures folders and files, shows what goes, what comes back, when they were last written to
  and which programs use them, and deletes them when you type `yes`. `--dry-run` only shows it, `--yes` does not ask,
  and `--json` is for programs.
- The same on the screen: `d` marks folders and files, and `c` shows what is marked and deletes it after a `yes`.
  `duxt browse --read-only` is without these keys.
- Folders that the system needs, your home folder, folders with another filesystem mounted in them, and those that a
  container has mounted are refused. Nothing is deleted through a link, on another disk, or under a name that something
  else took in the meantime. A folder goes with all that is in it by then.
- What cannot be deleted is told before the question: files locked with `chattr +i`, and folders you may not write to.
- The row of the files of a folder opens on the screen, with up to 1,000 of them, the largest first.

### Changed

- Characters in a name that nobody sees, such as a space of no width, are written out, as `\u200b`. Two names that
  differ in one looked the same.

### Fixed

- A filesystem that was mounted with an empty name was not found, and `duxt doctor` showed none for its folders.

## [0.2.2] - 2026-12-15

Has new guides, figures and a new logo, and gives the right side of the screen a little more room.

### Added

- Guides: one for a disk that is full, from the error to what is behind it, one for the screen with its parts numbered,
  one for every command and option, and one for the output for programs, with an example of each JSON object.
- Figures of what each command counts, of how duxt is put together and how it watches a disk, and the time of a first
  scan beside GNU du, ncdu, gdu, dua and dust.

### Changed

- The logo has the colors of the bars on the screen: what was there, what is new, and what is free. The help of the
  screen draws it too.
- The right side of the screen is one column wider, so that its sentence stays on one line at 120 columns.

### Fixed

- The notes of 0.2.1 gave the time of another `du` on a hard disk as 143 seconds. GNU du takes 128.

## [0.2.1] - 2026-12-15

Makes the first scan of a disk faster, when nothing of it is in the cache, and fixes what 0.2.0 left open.

### Changed

- A scan has 16 readers with few CPUs as well, and up to 32 with more. With nothing in the cache, 580,000 files and
  folders on an SSD take 2.6 seconds in place of 5.4 with 4 CPUs, and a disk over a network that answers after 1
  millisecond takes a third of the time.
- A slow scan tries one reader, and stays with it for as long as it is faster, as on a hard disk. A single reader takes
  the folders in the order they have on the disk. On a simulated hard disk 137,000 files and folders take 42 seconds in
  place of 144, and GNU du takes 128.
- The numbers of a scan go on while it is in a large folder.
- The details of the screen name what the space is a share of, and have bars twice as long at 100 columns.
- `duxt save` of a file calls it a file.

### Fixed

- With a folder mounted at two places in the one that is measured, a file with another name elsewhere was told as freed
  with it.
- A program that was killed while it wrote a saved scan with `-o` left a file beside it.
- `duxt now` missed a file whose path is longer than 4,096 bytes.
- `duxt diff` with a scan that version 0.1.0 saved of a link showed everything behind the link as new. It says now what
  the scan is of.
- On the screen, what a folder grew that was not read whole had no mark.

## [0.2.0] - 2026-12-15

Corrects answers that were wrong when a disk changes, is full or is partly closed, and makes the screen say more.

### Added

- The screen lists the largest files of a folder by name, when their row is selected.
- The screen says how many other filesystems it left out, when it measured, and `full` when no space is free.
- The help and all errors are in Korean as well.
- `duxt now` explains the growth of a disk of which only a folder is mounted, and takes the subvolumes of Btrfs for one
  disk.
- JSON: `duxt diff` has the `top` of both scans, `duxt doctor` has `refused` among its answers, and `duxt by` writes an
  object for a folder that is not there. CSV: `duxt diff` has a last column `from_base64`.

### Changed

- A link given as a folder is followed by the table, the screen, the commands and the formats for programs. Lines
  measure the link itself, as du does, unless `-D` is given.
- `duxt diff --from file` without a folder takes the folder that the scan is of. `--to` takes no folder.
- `duxt diff` takes the newest scan that ran to its end, and passes over one that was stopped.
- In a narrow terminal the tables keep the names, and leave out the bar and then the numbers that are needed least.
- `r` on the screen comes back to the folder that was open, and Esc keeps the scan from before. The header always has
  the open folder, and the time until the disk is full is said within a day.
- `duxt grew` on a disk of 520,000 folders takes 1.1 seconds in place of 1.8, and two thirds of the memory. One folder
  of 200,000 files is read by several readers, in 0.13 seconds in place of 0.35. The table of a folder keeps only the
  files that it shows.

### Fixed

- A folder that was renamed during a scan, or one above it, was left out with an exact size. Two that changed places
  were one counted twice.
- `duxt diff` showed -9223372036854775808 where the older scan had missed a part, called folders gone or new that one of
  the scans did not reach, and did not show a folder that moved into another one.
- `duxt save -o` lost the older scan when the disk was full, and a save that failed left a temporary file behind.
- `duxt now` missed files of programs with mounts of their own, such as a service with a private `/tmp`, what was
  written in a folder that was renamed, and the growth of a log that was rotated. It listed files that were only read,
  and counted programs that had ended as those of other users.
- A folder that is mounted inside itself counted twice, and `-c` of two folders that have each other gave 0.
- A file with an impossible size made the whole sum 0, as on the Windows drives of WSL.
- A list of patterns with Windows line ends left nothing out.
- The screen said that deleting the files of a folder gives nothing back.

## [0.1.0] - 2026-12-15

The first release, for Linux on x64 and arm64: what fills a disk, what grew in it lately, and what grows it right now.

### Added

- `duxt folder` shows what is in a folder, the largest first, with the space on disk, the length of the files, and the
  space that removing each entry frees.
- du's lines and its common options, for scripts and pipes.
- `--json`, `--csv` and `--prom`.
- `duxt check --max=SIZE` compares folders with a limit and ends with the exit code 3 when one is over it.
- `duxt now` shows what fills a disk right now: how fast, the files that grew and the programs that wrote them, and
  the deleted files that programs still hold open. It reads none of the disk's folders.
- `duxt grew` shows what was made or written lately, from the times of the files, without an earlier scan.
- `duxt save` keeps the size of every folder, and `duxt diff` shows what changed since, to the byte, with the folders
  that were made, deleted or moved.
- `duxt by owner` and `duxt by group` show what each user or group has, with the names from the system's directory.
- `--time-limit` and Ctrl-C end a scan with what was measured until then. Sizes that are not exact are marked.
- `duxt` alone in a terminal, or `duxt browse folder`, opens a screen: the folders by size with what each made in the
  last day, how fast the disk fills, and what grows it now. It stays on the folder's filesystem, as `du -x` does;
  `--cross-file-system` goes into the others.
- The words are English or Korean, from the locale or `DUXT_LANG`.
- `duxt doctor` says what duxt can see of a folder: whether the filesystem records when files are made, whether
  fanotify can watch it, the programs whose files cannot be read, the saved scans, and how fast it answers.

[Unreleased]: https://github.com/kanggu12/du-xt/compare/v0.5.1...HEAD
[0.5.1]: https://github.com/kanggu12/du-xt/releases/tag/v0.5.1
[0.5.0]: https://github.com/kanggu12/du-xt/releases/tag/v0.5.0
[0.4.2]: https://github.com/kanggu12/du-xt/releases/tag/v0.4.2
[0.4.1]: https://github.com/kanggu12/du-xt/releases/tag/v0.4.1
[0.4.0]: https://github.com/kanggu12/du-xt/releases/tag/v0.4.0
[0.3.1]: https://github.com/kanggu12/du-xt/releases/tag/v0.3.1
[0.3.0]: https://github.com/kanggu12/du-xt/releases/tag/v0.3.0
[0.2.2]: https://github.com/kanggu12/du-xt/releases/tag/v0.2.2
[0.2.1]: https://github.com/kanggu12/du-xt/releases/tag/v0.2.1
[0.2.0]: https://github.com/kanggu12/du-xt/releases/tag/v0.2.0
[0.1.0]: https://github.com/kanggu12/du-xt/releases/tag/v0.1.0

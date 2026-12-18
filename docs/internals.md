# du-xt internals

How duxt works, for changing it or for trusting it. What it does for a person is in [Commands](commands.md).

- [Layout](#layout): the packages and their layers
- [Sizes](#sizes) and [ranges](#ranges): what each number means, and what it says when a part is missing
- [Scanning](#scanning): the readers, a hard disk, folders that move, [files with several
  names](#files-with-several-names), [growth](#growth), [owners](#owners)
- [Speed](#speed): the first scan of a disk, beside other tools
- [Saved scans](#saved-scans): the file, and the comparison
- [Watching](#watching): how `duxt now` finds the files and their programs
- [Deleting](#deleting): what keeps `duxt delete` in its folder
- [The screen](#the-screen)
- [Tests](#tests): GNU du, a reference, and the faults both have to notice

## Layout

The packages are in layers, and a package imports from its own layer and the ones below it.
`internal/layers_test.go` checks this, and fails on a folder that is in no layer.

<p align="center">
  <picture>
    <source media="(prefers-color-scheme: dark)" srcset="assets/layers-dark.svg">
    <img alt="The packages in layers, each importing from its own layer and the ones below. cmd: duxt. front, what people and programs see: cli, tui, report, i18n. engine, what a command does: scan, now, snap, remove, doctor. machine, what the system is asked: files, procs, fanwatch, mounts, accounts, host, hsm. core, sums and words without input or output: tree, ledger, pattern, units, visible." src="assets/layers-light.svg">
  </picture>
</p>

| Layer | Package | What it holds |
|:---|:---|:---|
| cmd | `cmd/duxt` | `main` |
| front | `cli` | the commands and their options |
| | `tui` | the screen |
| | `report` | the table, du's lines, JSON, CSV and Prometheus |
| | `i18n` | the words shown to people, in English and Korean |
| engine | `scan` | reading a folder with everything below it, and the total of several |
| | `now` | watching a disk: the files that grew, set against what the filesystem counts |
| | `snap` | saved scans: the file, where they are kept, and the comparison of two |
| | `remove` | what goes when folders are deleted, what is refused, and deleting them |
| | `doctor` | what duxt can see of a folder, and how fast its filesystem answers |
| machine | `files` | the names in a folder and their sizes, and deleting one |
| | `procs` | the files that programs hold open |
| | `fanwatch` | the files made, written, moved and deleted on a filesystem, with fanotify |
| | `mounts` | the filesystem that holds a folder, and how full it is |
| | `accounts` | the names of users and groups |
| | `host` | how busy the computer is, and stepping back for others |
| | `hsm` | where files are on GPFS with Storage Archive, the tasks that move them, and the script that stubs them |
| core | `tree` | the folders of a scan and their sums; no I/O, like all of core |
| | `ledger` | sizes as ranges, and the comparison with what the filesystem reports |
| | `pattern` | `--exclude` |
| | `units` | sizes as text |
| | `visible` | names without control characters |
| any | `version` | the version of the build |
| tests only | `testutil/fstree` | folders of files for tests, by hand and at random |
| | `testutil/reference` | the reference measurement, its faults, and GNU du |
| | `testutil/apart` | a test in namespaces of its own, or as another user |
| | `testutil/throwaway` | keeps the tests that delete files in a container |

## Sizes

Every folder has three sizes, and a number of files and folders:

| Size | What it is | GNU du |
|:---|:---|:---|
| disk | the space the folder takes on disk; a file with several links in the folder counts once | `du -s folder` |
| apparent | the length of its files and symbolic links | `du -s --apparent-size folder`, from coreutils 9.2 on |
| freed | the space that removing the folder frees; files with a link elsewhere are left out | not shown |
| inodes | the files and folders, the folder itself included; a file with several links counts once | `du -s --inodes folder` |

Each folder is measured as if it were the only one given. In a single run GNU du counts a file with several links only
in the folder it meets first, so a folder's size depends on the order. duxt reads in parallel and compares scans from
different days, and needs a size that does not. The sizes of two folders that share a file can add up to more than the
size of their parent.

Symbolic links are measured and not followed. Pipes, sockets and devices have an apparent size of 0. A file can be given
in place of a folder.

## Ranges

A size is a range with the reasons it is not exact (`ledger.Bytes`). If a folder cannot be opened, its size is "at
least" what was read, and so is the size of every folder above it. The true value stays inside the range when sizes are
added or subtracted; `FuzzSumsContainTheTrueValue` checks this with big integers. An exact size has no reason, and a
range has at least one.

`ledger.Account` compares what was found with what the filesystem reports as used. The difference is shown as
unexplained.

## Scanning

<p align="center">
  <picture>
    <source media="(prefers-color-scheme: dark)" srcset="assets/pieces-dark.svg">
    <img alt="How duxt is put together. On the left what it reads: every folder once, with getdents64 and statx; the scans duxt save kept; and the kernel, with /proc, fanotify and the filesystem's own count. In the middle the parts that work with it: the scan with 16 to 32 readers, the comparison of two scans side by side, and the watch that looks every second. All of them give sizes that are exact or say what they are at least. On the right where those go: the screen, tables for people, du's lines, JSON, CSV and Prometheus, and the exit code." src="assets/pieces-light.svg">
  </picture>
</p>

### The readers

Each reader takes a folder from a shared list, reads its names with `getdents64`, asks for the size of each with
`statx`, and puts the folders it found on the list. The first two levels are read in order, so that a scan that is
stopped early has seen the large folders. Below them the newest folder comes first, which keeps the list short. The
first reader starts the others when it finds folders for them. `-j` sets how many there are. By default it is 16, and up
to 32 with more CPUs: with nothing in the cache a scan waits for its disk, which answers many questions at once, so a
computer with few CPUs gains as much as a larger one.

### A hard disk

A hard disk has one arm, which many readers send back and forth. Nothing tells such a disk apart, as the disks of most
virtual machines say that they turn as well. So a scan that gets fewer than 3,000 names a second lets one reader work
alone for a few seconds, and leaves it at that when the disk gave more than before and after. It looks again after 40
seconds, and then after twice the time, as the next folders can be on another disk. A single reader takes the folders by
their inode numbers, from the lowest to the highest and again: filesystems such as ext4 put a folder near the place that
its number stands for, so the arm goes one way. On a simulated hard disk with 137,000 files and folders a scan took
25 to 42 seconds, by how soon it found this out, and GNU du 128. With `-j` the number is the one given.

<p align="center">
  <picture>
    <source media="(prefers-color-scheme: dark)" srcset="assets/seeks-dark.svg">
    <img alt="The way of a hard disk's arm over the disk during a scan. With 16 readers it goes back and forth between places far apart: 64 seconds for 45,000 files and folders on a simulated disk. With one reader that takes the folders by their inode numbers it goes over the disk one way: 6 seconds." src="assets/seeks-light.svg">
  </picture>
</p>

### A large folder

A folder that goes on after the first buffer of names, about 1,000 of them, is a large one. Its reader shares the names
of each further buffer out among helpers, and passes the answers on in their order. A helper starts only while fewer
than `-j` readers and helpers are at work.

### Folders that move

A folder that has folders in it stays open until each of them was opened from it, by name and without following a
symbolic link. So a scan finds them when a folder above gets another name meanwhile, as an unpacking program or a log
rotation gives it, and nobody can lead it elsewhere by replacing a folder with a link. What was opened is compared with
the folder whose name was listed, by device and inode number: two folders that change places would be one counted twice
and one left out. Where another one has the name, or none, the folder is looked for by its inode number. The time for
that is limited to a quarter of the scan's, as a large folder can be deleted while it is read. One that is not found in
time may be anywhere, and the size is marked `≥`. One that is in none of five lists was deleted, as it would have to be
renamed during each of them. A folder that moves into one that was read before is missed, and looks as if it was
deleted.

A name can also be gone between the moment it is listed and the moment it is measured, or something else can have it by
then, and a folder with many names is listed in several parts, so that one thing can be in two of them or in none. The
inode number tells, which the list has beside the name. Where a name was gone or went to another one, or the list of a
large folder changed while it was read, the names are read again, up to four times. What is there by a number that was
not measured yet is measured under its new name, and what was measured before under another name counts once. What was
made after the first reading is new and stays out, also when it has the number of something deleted. Of a folder with
more than one part of names, that goes for the folders in it and for files from 1 MiB on. Some filesystems have other
numbers in the list, such as FAT and an overlay of two filesystems. There a difference says nothing, and what was
measured is told by its own number.

### Open files

That takes a file descriptor for each folder with others waiting in it. Up to 32 fit in the table that a program starts
with. A scan that takes longer than 0.1 seconds and needs more makes room for 8,192, or a quarter of the limit for open
files. It does so once and beside the readers, as the kernel waits for every processor when the table of a program with
threads grows. Where there is no room, a folder is opened by its path from the top with `openat2`, which refuses links
in every part of it, and where that path leads nowhere, the folders on the way are looked for from the top down by their
inode numbers. Without `statx` and `openat2` (Linux before 4.11 and 5.6, and some containers) duxt uses `fstatat`, and
opens each part of the path on its own.

A mount can show a folder once more below itself, as `mount --bind / /mnt/root` does. Each folder is compared with those
it is in, and left out when it is one of them, as in GNU du. Where no filesystem is mounted twice, and none is of a kind
that another program answers for, this cannot be, and a tree with folders 100,000 deep is read without it.

### The tree

Only folders are kept (`core/tree`), in pages without pointers. In a larger tree each reader has its next pages ready
before it takes the lock, and has written to them: the kernel gives a page its memory at the first write, and the other
readers would wait for that. A folder takes 64 bytes and its name. A folder's ID is higher than its parent's, so adding
every folder to its parent is one pass from the last to the first.

### Files with several names

A file with several links has to count once in every folder, however many of its names are below it. Its size is added
at each folder that holds a name. Where the ways up from two of them meet, it is taken away once. The lengths of all
names can be too much for a number in between, where the file is not: each folder counts how often its sum went past the
end, up and down, and is too large only when that is not even.

<p align="center">
  <picture>
    <source media="(prefers-color-scheme: dark)" srcset="assets/links-dark.svg">
    <img alt="How a file with several names counts once. film.mkv of 4G has the names b/film.mkv, c/film.mkv and d/film.mkv. Its size is added in b, c and d. The ways up from b and c meet in a, and the way from d meets them in top, so it is taken away once at each of the two. Every folder then has 4G: top, a, b, c and d. Added up by name, top would have 12G." src="assets/links-light.svg">
  </picture>
</p>

Every folder then has the size once. The space that a folder frees is the same sum, taken only at the places below
which all links of the file were found. The result does not depend on the order of reading.

The screen has a row for the files right in a folder: the folder less its subfolders. Each subfolder a way comes up from
counts the file, and the folder once, so that difference is short where ways meet. For the screen the tree keeps, for
each folder where ways meet, what to add back, which is few folders even on a disk of backups linked day to day.

### A shared filesystem

A filesystem like GPFS answers every computer that mounts it, and a scan from one of them takes its time from all the
others. On GPFS, found by the number that `statfs` gives, below the folder by the table of mounts when the scan goes on
to other filesystems, and with `--gentle` elsewhere, duxt lowers its priority and reads with fewer readers.
Each of its threads gets the lowest priority for CPUs, 19, and the idle class for the disk, the same as `nice -n 19
ionice -c 3`, and the threads that the runtime starts later take them over. `mmlsattr`, which `duxt tape` runs, inherits
them too. The readers are as many as there are CPUs that nobody uses, from 1 to 8, and one when `/proc/meminfo` says
that more than 60% of the memory is in use. The CPUs are those that duxt may use, which a container or its limit can
make fewer, and the load of the last minute in `/proc/loadavg`, which is of the whole computer, counts on them by their
share of all CPUs. The priority is for this computer; the other computers gain from the fewer readers. duxt does not
raise either again, so the rest of the run stays gentle.

### What is on tape

Storage Archive copies a file to tape, which makes it premigrated, and can then give back its blocks and leave a stub,
which makes it migrated. A stub keeps the length of the file and has no blocks, so what of a file is on tape only is
its length less its space on the disk, never below 0. A folder adds that up file by file: a small file that takes more
space than its length does not make up for one on tape. A sparse file counts as well, and a file whose space is not
known does not. When GPFS below the folder turns ON TAPE on, only the files on GPFS count, by the number of their
filesystem. The sums are kept apart from the nodes, and only when ON TAPE is shown, so the nodes stay 64 bytes.

`duxt tape` asks `mmlsattr -L` about a sample of the files of each entry: the files right in a folder first, and then
those of the folders in it, as many as `--sample` asks for. It leaves out links, names with a line break, and what the
scan leaves out. The names go to one run of `mmlsattr` up to a thousand at a time, in a session of its own, so that a
run that is stopped stops what it started as well. In its answer each file has a block that starts with `file name:`,
and the line `Windows attributes:`, called `Misc attributes:` in other versions of Storage Scale, has the words that
Storage Archive sets: `PREMIGRATED`, and `MIGRATED`, or `OFFLINE` as Storage Archive 1.3.4.2 writes it. `eeadm task
list` has a line of heads and then a task on each line, its number first, with `running` for one that runs.

The script of `--punch` has a policy with the rules of IBM's guide to the policies of Storage Scale: a file is
premigrated when its `MISC_ATTRIBUTES` have `M` and not `V`, and migrated with `V`. Its `MIGRATE` rule takes the
premigrated files below the folder to an external pool of `eeadm`, which stubs them, as they are on tape already.

### Files not used lately

`--older-than` makes each reader ask `statx` for when a file was last read and written, and leave out a file used after
the moment. It is left out as a file that is not there, so the sums above it never had it. A folder stays, so its space
counts.

### Growth

For `duxt grew` the readers also ask when each file was made and last written. The moments of the table's first lines
and `--since` split time into periods. A folder keeps two numbers for each: the space made in it, and the space made or
written in it. Only folders with something newer than the oldest moment take room for them, and nearly all of those have
files of one period only: those keep one pair, and the others a row of all periods. They add up from the folders below,
and files with several names are placed as their sizes are.

The growth since a moment is then a sum over the periods after it, for any of the moments without a new scan. Where a
filesystem does not record when files were made, the last change of a file's information stands in for its last write:
a file unpacked with an old time of writing changed it when it was made.

### Owners

For `duxt by` the tree also adds up what each owner or group has in the whole scan. Sums for each folder would take
memory for every folder and owner. A reader collects the owners of one folder in a short list, and adds it to the tree's
sums when it fills the folder. A file with several names is added once, for its owner, when the names are counted.

### What is missing

A folder that could not be opened has its reason in the tree, and so does every folder above it. A scan that is stopped
gives its readers half a second. After that the tree is closed: a reader that comes back later changes nothing, and
every folder that was never read counts as interrupted.

## Speed

<p align="center">
  <picture>
    <source media="(prefers-color-scheme: dark)" srcset="assets/speed-dark.svg">
    <img alt="The first scan of a disk, with nothing of it in the cache, in seconds, as the middle of three runs on 4 CPUs. SSD, 580,000 files and folders: duxt 2.3, gdu 2.5, dua 5.3, dust 6.1, GNU du 18.1, ncdu 18.2. a disk over a network, 45,000, each answer after 1 ms: duxt 0.5, gdu 1.0, dua 1.7, dust 1.7, GNU du 6.0, ncdu 6.0." src="assets/speed-light.svg">
  </picture>
</p>

Each tool ran three times on each disk in a virtual machine with 4 CPUs, after the kernel had dropped everything it kept
of the disk, and the middle time counts. They were duxt 0.2.1, GNU du 9.7, gdu 6.0.0, dua 3.2.0, dust 1.2.8 and ncdu
2.9.1, as they come, without options for the number of readers. The SSD is the computer's own, opened without its cache.
The disk over a network is the same one behind [nbdkit](https://libguestfs.org/nbdkit.1.html), with a filter that
answers each request after a millisecond.

With everything in the cache a scan waits for no disk. The 580,000 files and folders then take duxt 0.32 seconds, gdu
0.40, GNU du 1.1, ncdu 1.1, dua 1.2 and dust 1.7.

duxt 0.4.2 reads as fast as 0.2.1. On the same tree, made again on another computer, with everything in the cache and
4 CPUs, both took 0.60 seconds as the middle of five runs.

## Saved scans

A saved scan is `duxtsnap`, a version byte, and a deflate stream. The stream has a header (the folder, the time, whether
the scan was complete, and the options that change what is counted), then one record for each folder, and a CRC-32 of
all of it. A record has the path, as the bytes it shares with the path before it and the rest; the four sizes, as a
reason and the ends of a range; and the folder's inode number and the time it was made. Numbers are varints.

The version is 1. It is 2 when a pattern of `--exclude` has a slash: the header then has the path by which the folder
was given as well, which the patterns were compared with. The next scan compares them with the same one, however the
folder is given then.

Two programs that save into one file with `-o` take turns: each locks the file while it writes. `diff` waits for that,
and then takes the file into memory, so that nobody waits for its scan.

The folders are written in one order: a folder, then what is in it, with the names in each folder sorted by their bytes.
`snap.Compare` is that order. Comparing two scans is then one pass over both, side by side, which keeps in memory only
the folders that changed. A folder in only the earlier scan, and one in only the later, with the same inode number and
the same time of making, is one folder that moved. Without the time, an inode number can have been given to a new
folder, so an inode number alone is not enough.

A folder in only one scan is gone or new only when the other scan read the list of names of the folder it would be in,
to its end. A size with a reason says so of every folder above as well, so a folder has a mark of its own for this, in
the tree and beside the reasons in the file. A file from version 0.1.0 has no such mark, and there every folder with an
open size counts as one that was not read.

The reader adds each record to the CRC as it reads it, and the comparison stops at the first error, before anything is
shown.

## Watching

`duxt now` reads no folders. It looks at the open files of every program in `/proc` once a second, and keeps for each
file the space it took when it was first seen and when it was last seen. A file open at the first look grew by the
difference. One made during the watch grew by all of it. An older one first seen later grew by at least the difference
and at most all of it, unless only programs that read it had it open.

The mount of an open file is in `/proc/PID/fdinfo`, and what is mounted there in the program's `mountinfo`. Files on
other disks are passed over by that alone, so a server that does not answer cannot hold the watch. A file that was
opened before its program got mounts of its own, as the output of a service is, has a mount that is not in the table of
the program. It is looked for in the table of duxt, where the path is right as it is, and then in those of the other
programs. A program in a container, or a service with a `/tmp` of its own, sees files at paths that lead elsewhere here.
The folder of the filesystem that its mount shows gives the path here, which is taken when it leads to the same file.
Subvolumes of Btrfs have one number in the mount table, and count as one disk.

With root, fanotify watches the whole filesystem for files made, closed after writing, moved in, and deleted. The kernel
keeps the events and duxt reads them every tenth of a second: a program that makes tens of thousands of small files
takes a few percent longer meanwhile, and more without that pause. An older file is measured when its first event is
read. Events about one name that wait together are merged into one, so a single event can say that a file was made,
written and deleted, and whether it is there when the event is read tells the order. Writes without a close are not
asked for: a busy program sends one for each write, and the open files show them. A hard link sends the same event as a
new file, so when the file was made decides, where the filesystem tells it.

An event names a folder by its handle, which stays the same when the folder, or one above it, gets another name. The
paths are asked for when the watch ends, so what was unpacked into a folder is shown where it is in the end. Opening a
folder by its handle takes another right than the watch (`CAP_DAC_READ_SEARCH`). It is tried at the start, and where a
container lacks it, only the open files are watched, and a line says so.

At the end every file is looked up by its path once more. A file closed since the last look is measured there, and a
file that a program saved by moving a new one over it gives its path to the new one. A file that the events know under
another path was renamed, as a full log is, and keeps what is known of it. One that is open and not found by any path
keeps what the last look saw, as a deleted one does.

A file written through an overlay filesystem, as in a Docker container, is open on the overlay and made on the disk in
the overlay's upper folder, where the events name it. duxt counts it as the file in the upper folder, so it is one file.

The filesystem's used space is read before the first look and after the last, so what is written in between can only go
unexplained, and nothing counts twice.

## Deleting

`remove.Look` makes a plan, and only what is in a plan can be deleted. For each path it opens the folder that has it,
keeps that folder open, and remembers which file or folder has the name: its device, its inode number and when it was
made. Each is measured by a scan of its own, and files with several names are added up over all of them, so that one
with names in two folders gives its space back once. A folder given by two paths, as a bind mount makes them, is one. It
looks for what other mounts and subvolumes are in them, for files and folders that cannot be deleted, and for the
programs that have their files open or run from them. The screen and `duxt delete` show the same plan.

Some paths are refused at once: the root, the folders a system has on every machine, those of Windows in WSL, and the
home folder of whoever runs it, or asked for it with `sudo`. They are compared by device and inode number, so another
name or a link to one is refused as well. A folder with one of them in it is refused too: the table of mounts tells of
those that a bind mount shows elsewhere, and the scan looks out for all of them by number. Containers and services have
tables of their own, and those are read too, as far as this user may. When a line of its own table cannot be read, duxt
deletes nothing. A path has to lead to the open folder from the root as well, so that what people see there is what
would go.

The screen follows no link below its own folder. A path that it found through a folder is refused when a link is in the
place of that folder by now.

`files.Target` deletes one entry, and goes only down:

- The folder of the target is opened by its name in the folder that was kept open, and has to be the one that was looked
  at. Everything in it is deleted by its name in an open folder, never by a path.
- A folder in it is opened by its one name there. A link is not followed, and a folder on another mount or device is not
  opened.
- Up to 64 folders of the way down stay open. When one that was closed is needed again, it is found from the target
  down, by the names that led to it, and has to be the same folder. The way never goes up by `..`: while folders are
  being moved, what is above one can be a folder of somebody else.
- The last call deletes the target's own name, as an empty folder, which the kernel refuses when something is in it. The
  name is compared with the open folder right before, so one that was moved meanwhile is told as moved, and an empty one
  that took its name stays.

The kernel holds the same line, in case a check is wrong. From Linux 5.6 on, folders are opened with `openat2` and told
to stay beneath the open one, with no links and no mounts. From Linux 5.13 on, the thread that empties the folder gives
up the right to delete anywhere else on the system, with Landlock, for as long as it lives. On an older kernel the
checks above are what there is.

Where a filesystem lists names while others are deleted, some can be missing from the list. A folder that is not empty
at its end is read again, up to five times, and then told as one that something still writes to.

The disk's free space is read before and after. Files that were deleted and are still open in a program are looked up in
`/proc`, with those that programs run from, as their space is not free yet.

## The screen

`tui` draws with Bubble Tea. It asks the machine through a `Backend`: a scan, the filesystem and how full it is, and a
watch, from the same packages as the commands, so the screen and the commands show the same. `Demo` is a made-up
server's `/srv`. For a frame its clock moves a second at each reading, and `duxt browse --demo --snapshot 120x30` draws
one; the pictures in these guides are such frames. `--keys down,right,n,wait` presses keys first, and `wait` lets the
screen of what grows now take one more look. `duxt browse --demo` alone, and the demo image, open it to try: its clock
goes with the computer's, a look of the now screen takes its seconds, and a lock keeps the screen's calls apart.

The screen keeps the disk's used space of the last minute, read once a second, for the rate in the header and when the
disk is full. It is the same filesystem count that `duxt now` uses, over a longer time.

## Tests

`make check` runs the unit tests and checks the comparison itself. `make compare` compares duxt.

`test/compare` has folders that disk usage tools have measured wrong, and random trees made by writing, appending,
cutting, linking, moving and deleting files. Each is measured by:

1. **GNU du**, with one run per folder.
2. **The reference** (`testutil/reference`), which lists every file and computes each folder from the whole list. Its
   sizes have to match GNU du's to the byte. It also computes `freed`.
3. **duxt**, read from its JSON and its exit code. Its lines are also compared with du's own for some 60 command lines.

CI compares with the GNU du of Ubuntu's runners. Once a week the comparison also runs, with every case, against the GNU
du of Debian sid, Fedora Rawhide and Arch Linux, which have the newest coreutils first (`.github/workflows/canary.yml`).
In December 2026 that was coreutils 9.12. At each release, `.github/workflows/installers.yml` installs the published
release on x64 and arm64, and pulls the demo image and runs it.

For `duxt grew`, random trees are changed after a moment, with files unpacked with old times and files that only had
their permissions changed, and the growth of every folder is compared with the reference's.

Each case lists the faults it has to notice, such as a linked file counted twice, a mount crossed, or a name cut at a
line break. The reference can make each of these mistakes, and the suite fails when a case does not notice one it lists.

The tests of deleting are left out of `make check`. They have the build tag `throwaway` and refuse to run outside of a
container or one of GitHub's own CI machines. `make throwaway` runs them on a copy of the sources in a container that
has no folder of the machine. They delete beside a list of files that have to stay, with folders moved, replaced by
links and filled meanwhile, with mounts, subvolumes, locked files and closed folders in them, and each once with what
the kernel refuses and once with duxt's own checks alone. The tests with a subvolume need a Btrfs disk, and run in CI
only.

For `duxt now`, a tmpfs in a mount namespace of its own, which nothing else writes to, is watched while files are
written, held after they are deleted, made, moved into place, written again, and written through an overlay mounted on
it. The files have to explain what the filesystem grew: to the byte with the open files alone, and within their ranges
with fanotify as well.

The screen is drawn in each of its states at widths from 40 to 160 cells and heights from 12 to 40, in both languages
and both themes. Each frame has to be exactly the screen's size, with the rule under the header whole, a ┬ over the line
between the panes, and nothing at the right edge; the bars of the table and of the growth each have one scale. The
same screen also runs on a real folder.

There is no GPFS in the tests. A stub of Storage Archive is a sparse file, which has a length and no blocks, as a stub
has. `mmlsattr` and `eeadm task list` are scripts in their place that answer in the form IBM documents, from a list of
the states of the files, and others that end with an error, hang, or leave a program behind that holds their output.
GPFS below a folder is found in a mount table written for the test, and the commands are run with GPFS stood in for:
the folder taken for GPFS, or for one with GPFS below. The policy that `--punch` writes is checked against the lines it
has to have, written from IBM's guide, and is not run.

Cases with a mount run in a mount namespace of their own. The case with a closed folder runs as a user without root's
rights. With `COMPARE_ALL=1`, as in CI, a case that cannot run is a failure.

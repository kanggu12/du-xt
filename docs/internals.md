# du-xt internals

- [Layout](#layout)
- [Sizes](#sizes)
- [Ranges](#ranges)
- [Scanning](#scanning)
- [Saved scans](#saved-scans)
- [Watching](#watching)
- [The screen](#the-screen)
- [Tests](#tests)

## Layout

The packages are in layers, and a package imports from its own layer and the ones below it.
`internal/layers_test.go` checks this, and fails on a folder that is in no layer.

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
| | `doctor` | what duxt can see of a folder, and how fast its filesystem answers |
| machine | `files` | the names in a folder and their sizes |
| | `procs` | the files that programs hold open |
| | `fanwatch` | the files made, written, moved and deleted on a filesystem, with fanotify |
| | `mounts` | the filesystem that holds a folder, and how full it is |
| | `accounts` | the names of users and groups |
| core | `tree` | the folders of a scan and their sums; no I/O, like all of core |
| | `ledger` | sizes as ranges, and the comparison with what the filesystem reports |
| | `pattern` | `--exclude` |
| | `units` | sizes as text |
| | `visible` | names without control characters |
| any | `version` | the version of the build |
| tests only | `testutil/fstree` | folders of files for tests, by hand and at random |
| | `testutil/reference` | the reference measurement, its faults, and GNU du |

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

Each reader takes a folder from a shared list, reads its names with `getdents64`, asks for the size of each with
`statx`, and puts the folders it found on the list. The first two levels are read in order, so that a scan that is
stopped early has seen the large folders. Below them the newest folder comes first, which keeps the list short. The
first starts the others when it finds folders for them. `-j` sets how many there are. By default it is 16, and up to 32
with more CPUs: with nothing in the cache a scan waits for its disk, which answers many questions at once, so a computer
with few CPUs gains as much as a larger one.

A hard disk has one arm, which many readers send back and forth. Nothing tells such a disk apart, as the disks of most
virtual machines say that they turn as well. So a scan that gets fewer than 3,000 names a second lets one reader work
alone for a few seconds, and leaves it at that when the disk gave more than before and after. It looks again after 40
seconds, and then after twice the time, as the next folders can be on another disk. A single reader takes the folders by
their inode numbers, from the lowest to the highest and again: filesystems such as ext4 put a folder near the place that
its number stands for, so the arm goes one way. On a simulated hard disk with 137,000 files and folders that takes a
quarter of the time of `du`. With `-j` the number is the one given.

A folder that goes on after the first buffer of names, about 1,000 of them, is a large one. Its reader shares the names
of each further buffer out among helpers, and passes the answers on in their order. A helper starts only while fewer
than `-j` readers and helpers are at work.

A folder that has folders in it stays open until each of them was opened from it, by name and without following a
symbolic link. So a scan finds them when a folder above gets another name meanwhile, as an unpacking program or a log
rotation gives it, and nobody can lead it elsewhere by replacing a folder with a link. What was opened is compared with
the folder whose name was listed, by device and inode number: two folders that change places would be one counted twice
and one left out. Where another one has the name, or none, the folder is looked for by its inode number. The time for
that is limited to a quarter of the scan's, as a large folder can be deleted while it is read. One that is not found in
time may be anywhere, and the size is marked `≥`. A folder that moves into one that was read before is missed, and looks
as if it was deleted.

That takes a file descriptor for each folder with others waiting in it. Up to 32 fit in the table that a program starts
with. A scan that takes longer than 0.1 seconds and needs more makes room for 8,192, or a quarter of the limit for open
files. It does so once and beside the readers, as the kernel waits for every processor when the table of a program with
threads grows. Where there is no room, a folder is opened by its path from the top with `openat2`, which refuses links
in every part of it, and where that path leads nowhere, the folders on the way are looked for from the top down by their
inode numbers. Without `statx` and `openat2` (Linux before 4.11 and 5.6, and some containers) duxt uses `fstatat`, and
opens each part of the path on its own.

A mount can show a folder once more below itself, as `mount --bind / /mnt/root` does. Each folder is compared with those
it is in, and left out when it is one of them, as in GNU du.

Only folders are kept (`core/tree`), in pages without pointers. In a larger tree each reader has its next pages ready
before it takes the lock, and has written to them: the kernel gives a page its memory at the first write, and the other
readers would wait for that. A folder takes 64 bytes and its name. A folder's ID is higher than its parent's, so adding
every folder to its parent is one pass from the last to the first.

### Files with several names

A file with several links has to count once in every folder, however many of its names are below it. Its size is added
at each folder that holds a name. Where the ways up from two of them meet, it is taken away once:

```
      top          − size, where the ways from a and d meet
     /   \
    a     d        d: + size
   / \             a: − size, where the ways from b and c meet
  b   c            b: + size, c: + size
```

Every folder then has the size once. The space that a folder frees is the same sum, taken only at the places below
which all links of the file were found. The result does not depend on the order of reading.

The screen has a row for the files right in a folder: the folder less its subfolders. Each subfolder a way comes up from
counts the file, and the folder once, so that difference is short where ways meet. For the screen the tree keeps, for
each folder where ways meet, what to add back, which is few folders even on a disk of backups linked day to day.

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

## Saved scans

A saved scan is `duxtsnap`, a version byte, and a deflate stream. The stream has a header (the folder, the time, whether
the scan was complete, and the options that change what is counted), then one record for each folder, and a CRC-32 of
all of it. A record has the path, as the bytes it shares with the path before it and the rest; the four sizes, as a
reason and the ends of a range; and the folder's inode number and the time it was made. Numbers are varints.

The folders are written in one order: a folder, then what is in it, with the names in each folder sorted by their bytes.
`snap.Compare` is that order. Comparing two scans is then one pass over both, side by side, which keeps only the folders
that changed in memory. A folder in only the earlier scan, and one in only the later, with the same inode number and the
same time of making, is one folder that moved. Without the time, an inode number can have been given to a new folder,
so an inode number alone is not enough.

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
other disks are passed over by that alone, so a server that does not answer cannot hold the watch. A program in a
container, or a service with a `/tmp` of its own, sees files at paths that lead elsewhere here. The folder of the
filesystem that its mount shows gives the path here, which is taken when it leads to the same file. Subvolumes of Btrfs
have one number in the mount table, and count as one disk.

With root, fanotify watches the whole filesystem for files made, closed after writing, moved in, and deleted. The kernel
keeps the events and duxt reads them every tenth of a second: a program that makes tens of thousands of small files
takes a few percent longer meanwhile, and more without that pause. An older file is measured when its first event is
read. Events about one name that wait together are merged into one, so a single event can say that a file was made,
written and deleted, and whether it is there when the event is read tells the order. Writes without a close are not
asked for: a busy program sends one for each write, and the open files show them.

An event names a folder by its handle, which stays the same when the folder, or one above it, gets another name. The
paths are asked for when the watch ends, so what was unpacked into a folder is shown where it is in the end.

At the end every file is looked up by its path once more. A file closed since the last look is measured there, and a
file that a program saved by moving a new one over it gives its path to the new one. A file that the events know under
another path was renamed, as a full log is, and keeps what is known of it. One that is open and not found by any path
keeps what the last look saw, as a deleted one does.

A file written through an overlay filesystem, as in a Docker container, is open on the overlay and made on the disk in
the overlay's upper folder, where the events name it. duxt counts it as the file in the upper folder, so it is one file.

The filesystem's used space is read before the first look and after the last, so what is written in between can only go
unexplained, and nothing counts twice.

## The screen

`tui` draws with Bubble Tea. It asks the machine through a `Backend`: a scan, the filesystem and how full it is, and a
watch, from the same packages as the commands, so the screen and the commands show the same. `Demo` is a made-up
server's `/srv` with a clock that stands still, and `duxt browse --demo --snapshot 120x30 /srv` draws one frame of it;
the pictures in the README are such frames. `--keys down,right,n,wait` presses keys first, and `wait` lets the screen
of what grows now take one more look.

The screen keeps the disk's used space of the last ten seconds, read once a second, for the rate in the header. It is
the same filesystem count that `duxt now` uses, over a longer time.

## Tests

`make check` runs the unit tests and checks the comparison itself. `make compare` compares duxt.

`test/compare` has folders that disk usage tools have measured wrong, and random trees made by writing, appending,
cutting, linking, moving and deleting files. Each is measured by:

1. **GNU du**, with one run per folder.
2. **The reference** (`testutil/reference`), which lists every file and computes each folder from the whole list. Its
   sizes have to match GNU du's to the byte. It also computes `freed`.
3. **duxt**, read from its JSON and its exit code. Its lines are also compared with du's own for some 60 command lines.

For `duxt grew`, random trees are changed after a moment, with files unpacked with old times and files that only had
their permissions changed, and the growth of every folder is compared with the reference's.

Each case lists the faults it has to notice, such as a linked file counted twice, a mount crossed, or a name cut at a
line break. The reference can make each of these mistakes, and the suite fails when a case does not notice one it lists.

For `duxt now`, a tmpfs in a mount namespace of its own, which nothing else writes to, is watched while files are
written, held after they are deleted, made, moved into place, written again, and written through an overlay mounted on
it. The files have to explain what the filesystem grew: to the byte with the open files alone, and within their ranges
with fanotify as well.

The screen is drawn in each of its states at widths from 40 to 160 cells and heights from 12 to 40, in both languages
and both themes. Each frame has to be exactly the screen's size, with the rule under the header whole, a ┬ over the line
between the panes, and nothing at the right edge; the bars of the table and of the growth each have one scale. The
same screen also runs on a real folder.

Cases with a mount run in a mount namespace of their own. The case with a closed folder runs as a user without root's
rights. With `COMPARE_ALL=1`, as in CI, a case that cannot run is a failure.

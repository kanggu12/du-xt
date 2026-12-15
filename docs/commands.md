# Using duxt

- [The screen](#the-screen)
- [In a terminal](#in-a-terminal)
- [As du](#as-du)
- [Where it differs from du](#where-it-differs-from-du)
- [What could not be read](#what-could-not-be-read)
- [What grows now](#what-grows-now)
- [What grew](#what-grew)
- [Saved scans](#saved-scans)
- [Owners](#owners)
- [What duxt can see](#what-duxt-can-see)
- [A limit for scripts](#a-limit-for-scripts)
- [Exit codes](#exit-codes)
- [JSON](#json)
- [CSV and Prometheus](#csv-and-prometheus)

## The screen

`duxt` with no folder, in a terminal, opens a screen on the folder it is in, and `duxt browse folder` opens it on
another:

<picture>
  <source media="(prefers-color-scheme: dark)" srcset="assets/screen-dark.png">
  <img alt="The duxt screen on a made-up server's /srv: the folders by size on the left with what each made in the last day, and on the right the selected folder, backup, with its space, its growth over time and the folders in it." src="assets/screen-light.png">
</picture>

On the left is the open folder, the largest first. NEW 1D is the space of the files made in the last day, and the bar is
each entry's share of the open folder, with what is new in blue. Under the table are the folders that grew in the last
day, each followed down to where nearly all of its growth is, as `duxt grew` shows them: the new files, and the older
ones that were written to, which grew by their size at most (`≤`).

On the right is the selected entry: a sentence on what it grew, its space, what it grew in the last hour, day, week,
month and year with each bar against its size now, and the largest folders in it. The row of the files right in the open
folder has its largest files there, by name. On a screen narrower than 100 cells the right side is left out: its
sentence is on the status line, and the files are under the table.

The header has the folder that is open, the free space of the filesystem, how fast it filled in the last ten seconds,
and when it is full, if that is within a day at the lower rate of the last ten seconds and the last minute. With no
space free it says `full`. The folders are those of that filesystem too: the screen leaves out other filesystems mounted
inside, as `du -x` does, so `duxt browse /` shows the root disk without `/proc` or a network share, and the status line
says how many were left out. `--cross-file-system` goes into them. On Btrfs every subvolume is a filesystem of its own
here, as for `du -x`, so `/home` and snapshots are left out of `/`, while the free space is that of the whole disk.

| Key | What it does | The same as |
|:---|:---|:---|
| ↑ ↓, PgUp, PgDn, Home, End | select | |
| → or Enter, ← or Backspace | open a folder, go back up | `duxt folder` |
| s | sort by space, by what is new, or by name | |
| n | what fills the disk now, with a new look every 3 seconds | `duxt now folder` |
| r | measure again, and come back to the folder that is open | |
| ? | the keys, and what the numbers are | |
| Esc, while it measures | show what was measured so far; while it measures again, keep the scan before | `--time-limit` |
| q | quit | |

`browse` takes the options of a scan, such as `--exclude` and `--time-limit`, and `--theme dark` or `light` for a
terminal that does not tell its colors. It ends with the exit code of its last scan, as `duxt folder` would. Without a
terminal, `duxt browse` ends with an error, and `duxt` writes lines as du does.

## In a terminal

`duxt folder` shows what is directly in the folder, the largest first:

```
 DISK  LENGTH   ITEMS                         NAME
 182G    181G  92,228                         /srv
 120G    119G   1,204  ███████████░░░░░  66%  backup/
44.1G   43.9G  91,022  ████░░░░░░░░░░░░  24%  git/
18.0G   18.0G       1  ██░░░░░░░░░░░░░░  10%  old.img
```

| Column | What it is |
|:---|:---|
| DISK | the space it takes on the disk |
| LENGTH | the length of its files; more than DISK for files with holes, and less for many small ones |
| FREED | the space that removing it frees; shown when that is less than DISK for some entry |
| ITEMS | the number of files and folders |
| bar and % | its share of the folder, by DISK |

`-x` leaves out other disks mounted inside, so `duxt -x /` shows the root disk alone.

In a narrow terminal the names come first: the bar leaves, and then ITEMS, LENGTH, FREED and the percentage. A path that
is still too long loses its middle.

The words follow the locale, in English or Korean. `DUXT_LANG=en` or `ko` sets them. The reasons that the system gives,
such as `permission denied`, stay in English.

## As du

With one of du's output options, or when the output goes to a file or a program, duxt writes lines as GNU du does:

```sh
duxt -sh /srv/*
duxt /srv | sort -n
```

These options mean the same as in du: `-a` `-b` `-B` `-c` `-d` `-D` `-h` `-k` `-m` `-s` `-t` `-x` `-X` `-0` `--apparent-size`
`--exclude` `--inodes` `--si`. `duxt --help` lists them all with duxt's own.

A folder with the name of a command is given as `./check`.

## Where it differs from du

- A file with links in several folders counts in each of them. GNU du counts it in the folder that it meets first. The
  size of the folder above both is the same in duxt and du.
- Each folder given is measured, even if it is inside another one or was given before. `-c` counts it once.
- What is deleted during the scan is left out, and the exit code stays 0.
- A folder that is mounted somewhere inside itself, as `mount --bind / /mnt/root` does, counts once, as with du. duxt
  shows the folders on the way to the mount without it. `du -s` on one of those counts it.
- `--apparent-size` leaves out the length of folders, as du does from coreutils 9.2 on.
- `--exclude='.*'` leaves out hidden files. With du the pattern also matches the `.` in `./src`, and leaves out everything.
- A wrong option ends with the exit code 2.
- A link given as a folder is followed by the table, the screen, the commands and the formats for programs. The lines
  measure the link itself, as du does, unless `-D` is given.
- The order is always by name.
- `-H`, `-L`, `-l`, `-P`, `-S`, `--time`, `--time-style` and `--files0-from` are not there; `-D` is the same as du's
  `-H`. `DU_BLOCK_SIZE` and the other variables for the block size are not read.

## What could not be read

A size with `≥` in front is the least it can be: part of the folder could not be read, or the scan was stopped. A file
that says it takes more space than any disk has is left out, and the sizes above it have the mark as well. Lines in
du's format have the bare number, as with du. In both cases the reasons are on stderr and the exit code is 1.

`--errors` lists everything that could not be read. Without it, the first five are listed.

`--time-limit=5m` stops after that time, and Ctrl-C stops at once. Both show what was measured until then. The first two
levels of folders are read first, so the large ones are in the result. A server that does not answer delays the result by
half a second.

## What grows now

`duxt now folder` watches the disk that holds the folder, for 5 seconds unless `--for` says otherwise. It shows how fast
the disk fills, the files that grew and the programs that wrote them, and the deleted files that programs still hold
open. It reads no folders, so it takes as long on a full disk of millions of files as on an empty one.

```
$ duxt now /var
/var (ext4, /dev/sda2) grew 420M in 5 seconds, 84.0M a second.
At that rate its 18.2G free is full in 3 minutes.

GREW   DISK  BY                 NAME
300M  12.0G  java 2481          /var/log/app/server.log
106M   106M  backup-agent 3310  /var/tmp/backup/ (1,204 files, 1,204 new)
8.0M   2.0G  java 2481          /var/log/app/server.log.1 (deleted, still open)
  ≥0  16.0M  postgres 907 +1    /var/lib/postgresql/16/main/pg_wal/000000010000000A00000031

The files above explain 414M of the 420M it grew for certain, and those with ≥ can explain the rest.
≥ means at least: the file was first seen during the watch, and may have grown before.
2 older files were deleted. What they freed is not known.

Deleted files that programs still hold open take 2.0G. It comes back when they close them:
2.0G  java 2481  /var/log/app/server.log.1
```

| Column | What it is |
|:---|:---|
| GREW | how much the file grew in the watch |
| DISK | its space on disk at the end |
| BY | the program that wrote it, and how many more did; a program that only reads it is not named, and one that ended before it was looked up is `?` |
| NAME | where the file is at the end |

How it watches:

- Every second it looks at the files that every program holds open. A file open at the start is measured to the byte.
- With root, fanotify also reports each file made, written and closed, moved or deleted on the disk in between. A file
  made in the watch counts in full. An older file first seen during the watch is marked ≥: it grew by at least what
  came after that.
- Without root, the files written and closed between two looks are missing, and so are the programs of other users.
  The lines below the table say so. When a program could not be looked at, the exit code is 1.

Many small files of one folder are one line, as `/var/tmp/backup/` is here. A file that grew a quarter of its folder's
growth keeps a line of its own, and so does a deleted one. The line below the table sets the files against what the
filesystem itself counts, as `df` does. What they do not explain was written by files that were open only between two
looks, or freed by files deleted in the watch. Btrfs counts what is written up to half a minute later, and a line says
so when the files grew by more than the disk.

A file deleted while a program holds it open takes space until the program closes it, and no folder shows it, so du
cannot find it. A program in a container, or a service with a `/tmp` of its own, sees its files at other paths. The
table has the path here, or where there is none the path in the container, marked `(in a container)`. Containers that
keep their changes on the disk, as Docker's overlay storage does, count as the disk. Of a path longer than 4,096 bytes
the kernel tells nothing; the table says that in its place.

`--for` takes `30s`, `2m` and the like, at least a second. Ctrl-C ends the watch early and shows what was seen.

## What grew

`duxt grew folder` shows what was made or written lately. It reads when each file was made and last written, so it needs
no earlier scan.

```
$ duxt grew /srv
         1 hour  6 hours  1 day  3 days  7 days  30 days  90 days  1 year
NEW        1.2G     5.0G  40.2G   41.0G   42.0G    60.0G    80.0G    120G
WRITTEN    200M     1.1G   3.1G    3.2G    3.5G     9.0G    12.0G   15.0G

Since 2026-12-14 15:02 (1 day ago):
  NEW  WRITTEN    NOW                         NAME
40.2G     3.1G   182G                         /srv
40.0G        0  40.1G  ████████████████  99%  backup/daily/2026-12-14/db/
 210M     3.1G  44.1G  ░░░░░░░░░░░░░░░░   1%  git/
WRITTEN is the size of older files written to in the period. Each grew by anything from nothing to its whole size.
```

| Column | What it is |
|:---|:---|
| NEW | the files and folders made in the period |
| WRITTEN | the older files written to in the period; each grew by anything from nothing to its whole size |
| NOW | the space on disk now |

The folder grew by at least NEW, and at most NEW and WRITTEN together. The first lines show this for the whole folder
over several periods. A folder that holds nearly all the growth of the one above it is shown in its place, as
`backup/daily/2026-12-14/db/` is here.

`--since` takes `90m`, `36h`, `7d`, `2w`, `1y`, or a date such as `2026-12-01` or `2026-12-01 14:00`. The default is a
day.

What it cannot see:

- What was deleted in the period leaves nothing behind.
- A file restored from a backup, or copied to another disk, counts as new.
- Where the filesystem does not record when a file was made, as some network filesystems do not, new files count as
  written. So do files that only had their permissions changed there.

## Saved scans

`duxt save folder` keeps the size of every folder in it. `duxt diff folder` scans it again and shows every folder that
changed since, the most first:

```
$ duxt save /srv
Saved /srv: 61,204 folders, 143G, in /home/me/.local/state/duxt/saved/%2Fsrv/20261208T033000.000000000Z.duxt
...
$ duxt diff /srv
Since the scan of 2026-12-08 03:30 (7 days ago):
BEFORE    NOW  CHANGE  NAME
  143G   182G  +39.2G  /srv
     -  40.1G  +40.1G  backup/daily/2026-12-14/ (new)
  1.2G      -   -1.2G  cache/ (gone)
 43.9G  44.1G   +210M  git/
  600M   640M  +40.0M  www/ (moved from site/)
```

Unlike `duxt grew`, this sees what was deleted, and a file restored with an old date counts where it is. The sizes are
exact to the byte, as in the table of a folder.

Scans are kept in `$XDG_STATE_HOME/duxt/saved`, or `~/.local/state/duxt/saved`, in a folder for each folder scanned. `-o
file` writes one elsewhere, and takes the place of a file of that name only once it is whole. A saved scan is
compressed, with about 18 bytes for each folder.

| Option | What it does |
|:---|:---|
| `diff --since 7d` | compares with the newest scan saved 7 days ago or before; it takes the same times as `duxt grew` |
| `diff --from file` | compares with a scan saved with `-o`, and without a folder, with the one that scan is of |
| `diff --from a --to b` | compares two saved scans, and scans nothing |

The scan for `diff` counts what the saved one did: with its `-x` and `--exclude`, unless the command line gives any of
them. When the two scans counted differently, a line under the table says so.

A folder that was moved or renamed is shown where it is now, with where it was. What is in it moved along, and is listed
only where it changed as well. duxt knows it by its inode number and the time it was made, so it finds moves only on
filesystems that record that time, as ext4, XFS, Btrfs and tmpfs do. On others a moved folder is gone from one place and
new in the other.

`diff` takes the newest saved scan that ran to its end. One that was stopped, with Ctrl-C or `--time-limit`, is passed
over, with a line under the table that says so, unless there is no other.

When a scan could not read a part, or was stopped, the sizes are what it measured, and CHANGE is the change between the
two. `≥+900K` means the folder grew by at least that: the later scan missed a part. `≤+900K` is at most that, when the
earlier one did, and `~+900K` can be off either way. A folder that one of the scans did not reach is not listed, as
nothing is known of it: the folder above it has the mark.

A saved scan that was damaged or cut short is refused before anything is shown.

## Owners

`duxt by owner folder` adds up what each user has in it, and `duxt by group folder` what each group has:

```
$ duxt by owner /srv
 DISK  LENGTH   ITEMS                         OWNER
 182G    181G  92,228                         /srv
 120G    119G   1,204  ███████████░░░░░  66%  backup
44.1G   43.9G  91,022  ████░░░░░░░░░░░░  24%  git
18.0G   18.0G       2  ██░░░░░░░░░░░░░░  10%  1003
```

A file with several names counts once, so the owners together have what the folder has. The names come from
`/etc/passwd` and `/etc/group`, and then from `getent`, which knows the users of a directory such as LDAP. An owner
without a name, as 1003 here, is shown by its number. The scan takes the options of one, such as `-x` and `--exclude`.

## What duxt can see

`duxt doctor folder` says what duxt can see of a folder, and how fast its filesystem answers:

```
$ duxt doctor /srv/data
/srv/data is on nas:/export, nfs4, mounted at /srv.

  space      1.0T, 100G of it free
  duxt grew  The filesystem does not record when files are made, so new files count as written to.
  duxt now   fanotify cannot watch (operation not permitted): a file written and closed between two looks is missed.
             The open files of 3 programs of other users cannot be read.
  saved      2 scans of this folder, the latest 2 days ago, in /home/someone/.local/state/duxt/saved.
  answers    150 names asked one at a time: half answered within 750µs, 99 in 100 within 1.5ms, the slowest in 1.5ms.
             Listing the folder took 2.5ms.
```

The space is the filesystem's size, as df has it, and what of it an ordinary user can still write. The answers are the
times of up to 200 names of the folder, asked one after another as a scan with one reader asks them; in a larger folder
the listing is of its first 200. A network filesystem answers each over the network, so they are what a scan of it waits
for. A link to a folder is followed, and every line is about that folder. A name that is refused is counted apart. The
code is 1 when the folder, or every name in it, cannot be read, and 0 otherwise, whatever the filesystem can or cannot
do.

`--json` writes the same as one object: `filesystem` with `mount`, `type` and `source`, `space` with `size`, `used` and
`free`, `dated`, `events`, `refused`, `saved` with `dir` and the times in `at`, and `answers` with `names`, `refused`,
`list_ns`, `middle_ns`, `p99_ns` and `slowest_ns`. A part that could not be found out is `null`, with its error beside
it, as `answers_error`.

## A limit for scripts

```sh
duxt check --max=500G /srv
```

compares the space on disk with a limit, or the length of the files with `--apparent-size`. A limit is a number with
`K`, `M`, `G` or `T` for powers of 1024, or `KB`, `MB`, `GB` or `TB` for powers of 1000.

If part of the folder could not be read, the exit code is 3 when the rest is over the limit already, and 1 when it is not.

## Exit codes

| Code | Meaning |
|---:|:---|
| 0 | everything asked for was measured |
| 1 | part of it could not be measured, or the command failed, as with GNU du; for `duxt now`, a program could not be looked at or the kernel dropped events |
| 2 | the command line is wrong; nothing was done |
| 3 | `duxt check`: measured, and over the limit |

The output format does not change the code.

## JSON

`--json` writes one object on one line for each folder given. This one is broken up for reading:

```json
{
  "schema": 1,
  "top": "/srv",
  "complete": false,
  "folders": [
    {
      "path": ".",
      "disk": {"min": 110592, "max": null, "why": ["unreadable"]},
      "apparent": {"min": 102400, "max": null, "why": ["unreadable"]},
      "freed": {"min": 110592, "max": null, "why": ["unreadable"]},
      "inodes": {"min": 12, "max": null, "why": ["unreadable"]}
    },
    {
      "path": "git",
      "disk": {"min": 20480, "max": 20480},
      "apparent": {"min": 16500, "max": 16500},
      "freed": {"min": 20480, "max": 20480},
      "inodes": {"min": 3, "max": 3}
    }
  ]
}
```

- `top` is the folder as it was given, and `path` is from there, with `"."` for the folder itself.
- An exact size has the same `min` and `max` and no `why`. An unknown end is `null`.
- The reasons are `unreadable`, `interrupted` (the scan was stopped), `too-large` (the sum does not fit in 64 bits)
  and `impossible` (a file says that it takes more space than any disk has, and is left out).
  `duxt grew` and `duxt now` add `rewritten` (older files were written to) and `undated` (the filesystem does not record
  when files were made).
- A path that is not UTF-8 has its bytes in `path_base64` or `top_base64` as well.
- With `-a`, files are in the list too, with `"file": true`. `-d` and `-t` shorten the list.
- A folder that is not there has an `error` and an empty list.
- `duxt check --json` adds `limit` and `over`, which is `null` when the part that was not read decides.

`duxt grew --json` has the same form, with `since`, and `new`, `written`, `grew` and `disk` for each folder that grew.
`grew` is the range from the two others. `periods` has the same three for the whole folder since each moment of the
first lines of the table.

`duxt now --json` writes one object for the watch:

- `path` is the folder given, and `mount`, `type` and `source` are the filesystem's, as the mount table has them.
- `seconds` is how long it watched. `used` has the filesystem's used space `before` and `after`, `free` is what is left
  at the end, and `grew` is the difference.
- `found` is how much the files grew together, as a range. `files` lists each file that grew, the most first, and `held`
  the deleted files still held open at the end, the largest first. A file has `path`, `contained`, `new`, `deleted`,
  `grew` (a range), `disk`, and `by`, the programs as `pid` and `name`. A program that ended before it was looked up has
  an empty name, and a path of more than 4,096 bytes is empty.
- `events` is false when fanotify did not watch, `refused` is how many programs could not be looked at, `lost` is true
  when the kernel dropped events, and `gone` is how many older files were deleted. `complete` is false when `refused` or
  `lost` say part of it was missed.

`duxt by owner --json` and `duxt by group --json` write `by`, which is `owner` or `group`, and `owners`, the most
space first, each with `id`, `name` (`null` without one), and `disk`, `apparent` and `inodes` as ranges.

`duxt diff --json` writes one object for the comparison, with `before` and `after`, each with its `top`, `at` and
`complete`, and the folders that changed. Each has `path`, `was` and `is` for whether it was there in each scan,
`before` and `after` with the four sizes as ranges, and `grew`, the range that the change of the space on disk is in,
with `null` for an end that is not known. A moved folder has `from`, its path before, and `from_base64` when that is not
UTF-8.

`schema` goes up when a field is removed or changes its meaning. New fields can be added at any time.

## CSV and Prometheus

`--csv` writes the columns `path`, `path_base64`, `disk`, `apparent`, `freed`, `inodes` and `at_least_because`. The
sizes are the least they can be when the last column names a reason. With `duxt grew` the columns are `path`,
`path_base64`, `new`, `written`, `disk` and `at_least_because`, and with `duxt diff` they are `path`, `path_base64`,
`before`, `after`, `change`, `state` (`changed`, `new`, `gone` or `moved`), `from`, `at_least_because` and
`from_base64`; `change` is `after` less `before`. With `duxt by` they are `path`, `path_base64`, `id`, `name`, `disk`,
`apparent`, `inodes` and `at_least_because`.

`--prom` writes metrics for node_exporter's textfile collector, for the folders given and with `-d` for those below:

```sh
duxt --prom -d 1 /srv > /var/lib/node_exporter/duxt.prom.new
mv /var/lib/node_exporter/duxt.prom.new /var/lib/node_exporter/duxt.prom
```

| Metric | What it is |
|:---|:---|
| `duxt_disk_bytes` | the space on disk |
| `duxt_apparent_bytes` | the length of the files |
| `duxt_freed_bytes` | the space that removing the folder frees |
| `duxt_inodes` | the number of files and folders |
| `duxt_complete` | 1, or 0 when part of the folder was not measured and the others are the least they can be |

Each has the label `path`. In it a backslash is written as `\\`, and a byte that is not UTF-8 as `\xff`.

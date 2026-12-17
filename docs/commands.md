# Commands

| Command | What it answers |
|:---|:---|
| [`duxt FOLDER`](#duxt) | what is in it, the largest first; and [du's lines](#as-du) |
| [`duxt now`](#duxt-now) | what fills the disk right now, and which program writes it |
| [`duxt grew`](#duxt-grew) | what was made or written lately, without an earlier scan |
| [`duxt save`](#duxt-save-and-duxt-diff) and [`duxt diff`](#duxt-save-and-duxt-diff) | what changed since a saved scan, to the byte |
| [`duxt by`](#duxt-by) | what each owner or group has |
| [`duxt check`](#duxt-check) | whether a folder is over a limit, for scripts |
| [`duxt tape`](#duxt-tape) | on GPFS with Storage Archive: what is on tape, and which files are on the disk, on tape, or both |
| [`duxt delete`](#duxt-delete) | what goes when a folder is deleted, and then deletes it |
| [`duxt doctor`](#duxt-doctor) | what duxt can see of a folder, and how fast its filesystem answers |
| [`duxt browse`](screen.md) | the screen |

Also here: [the options of every scan](#options-of-every-scan), [what could not be read](#what-could-not-be-read) and
[exit codes](#exit-codes). `duxt COMMAND --help` has the options of one command, and `duxt version` prints the version.
A folder with the name of a command is given as `./check`.

<p align="center">
  <picture>
    <source media="(prefers-color-scheme: dark)" srcset="assets/answers-dark.svg">
    <img alt="What each command of duxt counts, on one time line from a year ago to now. Columns of cells are the space of /srv by when its files were made. duxt browse /srv counts all of it, with what the last day made in blue. duxt grew --since 7d counts what the last seven days made, and the older files written to in them apart. duxt diff --since 7d sets it against a scan that duxt save kept then, so it also has what is gone. duxt now counts only what is written while it watches, with the program that writes it." src="assets/answers-light.svg">
  </picture>
</p>

## duxt

`duxt FOLDER` shows what is directly in the folder:

```
$ duxt /srv
 DISK  LENGTH    ITEMS                         NAME
 302G    302G  678,083                         /srv
 148G    148G      462  ████████░░░░░░░░  49%  backup/
45.5G   45.5G   63,522  ██░░░░░░░░░░░░░░  15%  git/
45.3G   45.3G  419,404  ██░░░░░░░░░░░░░░  15%  docker/
31.0G   31.0G    6,201  ██░░░░░░░░░░░░░░  10%  postgres/
13.9G   13.9G   88,001  █░░░░░░░░░░░░░░░   5%  minio/
... and 9 more, 18.1G
```

| Column | What it is |
|:---|:---|
| DISK | the space it takes on the disk |
| LENGTH | the length of its files; more than DISK for files with holes, and less for many small ones |
| ON TAPE | what of LENGTH has no space on the disk, file by file: on GPFS, what is on tape only; shown there, and with `--tape` |
| FREED | the space that removing it frees; shown when that is less than DISK for some entry |
| ITEMS | the number of files and folders |
| bar and % | its share of the folder, by DISK |

<p align="center">
  <picture>
    <source media="(prefers-color-scheme: dark)" srcset="assets/sizes-dark.svg">
    <img alt="The three sizes of a folder. vm.img is a file with holes: its length is 64.0M, it takes 16.0M on the disk, and deleting it frees those 16.0M. mail is a folder of 1,000 files of one kilobyte: 1.0M long, 3.9M on the disk, as each takes a whole block, and 3.9M freed. film.mp4 has a second name in another folder: it is 32.0M long, takes 32.0M, and deleting it here frees nothing." src="assets/sizes-light.svg">
  </picture>
</p>

In a narrow terminal the names come first: the bar leaves, and then ITEMS, LENGTH, FREED, the percentage and ON TAPE. A
path that is still too long loses its middle. `duxt` with no folder, in a terminal, opens [the screen](screen.md), also
with the options of the scan that it takes, such as `--older-than` or `--exclude`.

On IBM Storage Scale, once called GPFS, IBM Storage Archive moves files to tape and leaves stubs of no blocks: a file
there takes less space on the disk than its length. There the table has the column ON TAPE and a line under it with what
of the length is on tape only, the formats for programs have it too, and the scan is [gentle](#options-of-every-scan).
So it is for a folder with GPFS mounted below it, unless `-x` keeps the scan on one filesystem, and then ON TAPE counts
the files on GPFS alone. `--tape` shows ON TAPE on any filesystem, where it is the holes of sparse files, and
`--no-tape` leaves it out on GPFS. The sum is added up file by file, so small files that take more space than their
length do not make it less.

`--older-than 90d` counts only the files that were not read or written in the last 90 days; `90` alone is days, and a
date like `2026-01-01` works as well. The folders stay, and the sizes are of the files that are left. A filesystem
mounted with `noatime` does not record reading, so there it is when they were written. `by`, `check`, `tape` and the
screen take it as well.

The words follow the locale, in English or Korean. `DUXT_LANG=en` or `ko` sets them. The reasons that the system gives,
such as `permission denied`, stay in English.

### As du

With one of these options, or when the output goes to a file or a program, duxt writes lines as GNU du does:

```sh
duxt -sh /srv/*
duxt /srv | sort -n
```

| Option | What it does, as in du |
|:---|:---|
| `-a`, `--all` | show files as well as folders |
| `-s`, `--summarize` | show only the folders given |
| `-d`, `--max-depth` | show folders down to this depth |
| `-c`, `--total` | add up the folders given; what they share counts once |
| `-h`, `--human-readable`; `--si` | sizes like 4.0K and 13G; the same with powers of 1000 |
| `-k`, `--kilobytes`; `-m`, `--megabytes` | blocks of 1K, the default; blocks of 1M |
| `-B`, `--block-size` | blocks of this size, like 4096 or 1M |
| `-b`, `--bytes` | the same as `--apparent-size --block-size=1` |
| `--apparent-size` | the length of the files in place of their space on the disk |
| `--inodes` | the number of files and folders |
| `-t`, `--threshold` | only folders of at least this size, or at most with a `-` before it |
| `-0`, `--null` | end lines with a zero byte |

`-D`, `--dereference-args` makes the lines measure what a link given as a folder points at. It does not ask for lines by
itself.

For programs: [`--json`, `--csv` and `--prom`](formats.md#duxt-folder).

### Where it differs from du

- A file with hard links in several folders counts in each of them. GNU du counts it in the folder that it meets first.
  The size of the folder above both is the same in duxt and du.
- Each folder given is measured, even if it is inside another one or was given before. `-c` counts it once.
- What is deleted during the scan is left out, and the exit code stays 0. What gets another name during the scan counts
  once. GNU du leaves it out when that happens right before it is measured, with an error.
- A folder that is mounted somewhere inside itself, as `mount --bind / /mnt/root` does, counts once, as with du. duxt
  shows the folders on the way to the mount without it. `du -s` on one of those counts it.
- `--apparent-size` leaves out the length of folders, as du does from coreutils 9.2 on.
- `--exclude='.*'` leaves out hidden files. With du the pattern also matches the `.` in `./src`, and leaves out
  everything.
- A wrong option ends with the exit code 2.
- A link given as a folder is followed by the table, the screen, the commands and the formats for programs. The lines
  measure the link itself, as du does, unless `-D` is given.
- The order is always by name.
- `-H`, `-L`, `-l`, `-P`, `-S`, `--time`, `--time-style` and `--files0-from` are not there; `-D` is the same as du's
  `-H`. `DU_BLOCK_SIZE` and the other variables for the block size are not read.

## duxt now

`duxt now FOLDER` watches the disk that holds the folder: how fast it fills, the files that grew and the programs that
wrote them, and the deleted files that programs still hold open. It reads no folders, so it takes as long on a full disk
of millions of files as on an empty one.

```
$ sudo duxt now /var
/var (ext4, /dev/sda2) grew 420M in 5 seconds, 84.0M a second.
At that rate its 18.2G free is full in 3 minutes.

GREW   DISK  BY                 NAME
300M  12.0G  java 2481          /var/log/app/server.log
106M   106M  backup-agent 3310  /var/tmp/backup/ (1,204 files, 1,204 new)
8.0M   2.0G  java 2481          /var/log/app/server.log.1 (deleted, still open)
  ≥0  16.0M  postgres 1180 +1   /var/lib/postgresql/16/main/pg_wal/000000010000000A00000031

The files above explain 414M of the 420M it grew for certain, and those with ≥ can explain the rest.
≥ means at least: the file was first seen during the watch, and may have grown before.
2 older files were deleted. What they freed is not known.

Deleted files that programs still hold open take 2.0G. It comes back when they close them:
2.0G  java 2481  /var/log/app/server.log.1
```

`sudo` does not look in `~/.local/bin`. For duxt installed there, the command is `sudo "$(command -v duxt)" now /var`.

| Column | What it is |
|:---|:---|
| GREW | how much the file grew in the watch |
| DISK | its space on the disk at the end |
| BY | the program that wrote it, and how many more did; `?` is one that ended before it was looked up |
| NAME | where the file is at the end |

| Option | What it does |
|:---|:---|
| `--for` | the time to watch, like `30s` or `2m`, at least a second; 5 seconds without it. Ctrl-C ends the watch early and shows what was seen. |
| `--json` | write it [for a program](formats.md#duxt-now) |

### How it watches

<p align="center">
  <picture>
    <source media="(prefers-color-scheme: dark)" srcset="assets/watch-dark.svg">
    <img alt="What duxt now sees in five seconds. It looks at the files every program holds open once a second, and as root fanotify tells what was made and closed in between. server.log of java is open all the time: it grew 300M, to the byte. 1,204 files of backup-agent are each made and closed between two looks: fanotify names them, and they count in full, 106M. An older file of postgres, first written to after two seconds, grew by at least what came after it was first seen. server.log.1 was deleted and is held open by java: 2.0G that no folder shows. The filesystem's own count before and after says 420M, which the files are set against." src="assets/watch-light.svg">
  </picture>
</p>

Every second it looks at the files that every program holds open. With root, fanotify also reports each file made,
written and closed, moved or deleted in between. Without root, files that are closed between two looks are missing, and
so are those of other users' programs. Lines below the table say so, and the exit code is 1 when a program could not be
looked at.

The line below the table sets the files against what the filesystem itself counts, as `df` does. What they do not
explain was written by files that were open only between two looks, or freed in the watch: by files that were deleted,
replaced by another one as `mv` does, or cut short before they were first seen. Btrfs counts what is written up to half
a minute later, and a line says so when the files grew by more than the disk.

### What the names say

- Many small files of one folder are one line, as `/var/tmp/backup/` is here. A file that grew a quarter of its folder's
  growth keeps a line of its own, and so does a deleted one.
- A deleted file that a program holds open takes space until the program closes it. No folder shows it, so du cannot
  find it.
- A program in a container, or a service with a `/tmp` of its own, sees its files at other paths. The table has the path
  here, or where there is none the path in the container, marked `(in a container)`. Containers that keep their changes
  on the disk, as Docker's overlay storage does, count as the disk.
- A new hard link to an older file, as `cp -al`, `rsync --link-dest` and pnpm make them, takes no space and is not
  listed.
- Of a path longer than 4,096 bytes the kernel tells nothing. The table says that in its place.

## duxt grew

`duxt grew FOLDER` shows what was made or written lately. It reads when each file was made and last written, so it needs
no earlier scan.

```
$ duxt grew --since 7d /srv
         1 hour  6 hours  1 day  3 days  7 days  30 days  90 days  1 year
NEW        824M     2.2G  43.3G    116G    121G     131G     171G    294G
WRITTEN   37.3G    44.2G  44.2G   44.2G   44.2G    44.2G    81.4G       0

Since 2026-12-08 15:02 (7 days ago):
 NEW  WRITTEN    NOW                         NAME
121G    44.2G   302G                         /srv
110G        0   110G  ██████████████░░  90%  backup/daily/
3.0G        0   3.0G  ░░░░░░░░░░░░░░░░   2%  cache/
1.4G        0   1.4G  ░░░░░░░░░░░░░░░░   1%  git/lfs/objects/
600M        0   600M  ░░░░░░░░░░░░░░░░   0%  tmp/
310M     2.8G   4.2G  ░░░░░░░░░░░░░░░░   0%  www/
   0    31.0G  31.0G  ░░░░░░░░░░░░░░░░   0%  postgres/
...
WRITTEN is the size of older files written to in the period. Each grew by anything from nothing to its whole size.
```

| Column | What it is |
|:---|:---|
| NEW | the files and folders made in the period |
| WRITTEN | the older files written to in the period; each grew by anything from nothing to its whole size |
| NOW | the space on the disk now |
| bar and % | its share of NEW, or of WRITTEN when nothing is new |

The files that are there now grew by at least NEW, and at most NEW and WRITTEN together. What was deleted in the period
is not counted, so the folder itself can have grown by less. The first lines show the two for the whole folder over
several periods; in a longer one more files count as new, so WRITTEN can get smaller. A folder that holds nearly all the
growth of the one above it is shown in its place, as `backup/daily/` is here.

| Option | What it does |
|:---|:---|
| `--since` | the time to count from: `90m`, `36h`, `7d`, `2w`, `1y`, or a date such as `2026-12-01` or `2026-12-01 14:00`; a day without it |
| `-d`, `--max-depth` | with `--json` and `--csv`, show folders down to this depth |
| `--json`, `--csv` | write it [for a program](formats.md#duxt-grew) |

### What it cannot see

- What was deleted in the period leaves nothing behind. [`duxt diff`](#duxt-save-and-duxt-diff) sees it.
- A file restored from a backup, or copied to another disk, counts as new.
- Where the filesystem does not record when a file was made, as some network filesystems do not, new files count as
  written. So do files that only had their permissions changed there. [`duxt doctor`](#duxt-doctor) says which it is.

## duxt save and duxt diff

`duxt save FOLDER` keeps the size of every folder in it. `duxt diff FOLDER` scans it again and shows every folder that
changed since, the most first:

```
$ duxt save /srv
Saved /srv: 30 folders, 202G, in /home/me/.local/state/duxt/saved/%2Fsrv/20261208T060012.000000000Z.duxt
...
$ duxt diff /srv
Since the scan of 2026-12-08 15:00 (7 days ago):
BEFORE    NOW  CHANGE  NAME
  202G   302G  +99.8G  /srv
 12.3G   110G  +97.5G  backup/daily/
     -   1.4G   +1.4G  git/lfs/objects/ (new)
  4.0K   600M   +600M  tmp/
  3.9G   4.2G   +308M  www/ (moved from site/)
```

Unlike `duxt grew`, this sees what was deleted, and a file restored with an old date counts where it is. The sizes are
exact to the byte, as in the table of a folder.

| Option | What it does |
|:---|:---|
| `save -o`, `--output` | write the scan to this file once it is whole; one that has other names, is another user's or has an ACL keeps them, and the scan is copied into it |
| `diff --since` | compare with the newest scan saved at this time or before; it takes the same times as `duxt grew` |
| `diff --from` | compare with a scan saved with `-o`. Without a folder, it measures the folder that the scan is of. |
| `diff --from` and `--to` | compare two saved scans, and scan nothing |
| `diff --json`, `--csv` | write it [for a program](formats.md#duxt-diff) |

### Where scans are kept

In `$XDG_STATE_HOME/duxt/saved`, or `~/.local/state/duxt/saved`, in a folder for each folder scanned. A saved scan is
compressed, with about 18 bytes for each folder. With `sudo` the home is that of root. One that was damaged or cut short
is refused before anything is shown.

### What is compared

- The scan for `diff` counts what the saved one did: with its `-x` and `--exclude`, unless the command line gives any of
  them. A pattern with a slash leaves out the same files, also when the folder is given by another path this time. When
  the two scans counted differently, a line under the table says so.
- `diff` takes the newest saved scan that ran to its end. One that was stopped, with Ctrl-C or `--time-limit`, or that
  cannot be read to its end, is passed over, with a line under the table that says so, unless there is no other.
- A folder that was moved or renamed is shown where it is now, with where it was. What is in it moved along, and is
  listed only where it changed as well. duxt knows it by its inode number and the time it was made, so it finds moves on
  filesystems that record that time, as ext4, XFS, Btrfs and tmpfs do. On others a moved folder is gone from one place
  and new in the other.

### When a scan missed a part

The sizes are what was measured, and CHANGE is the change between the two:

| CHANGE | What it means |
|:---|:---|
| `≥+900K` | the folder grew by at least that: the later scan missed a part |
| `≤+900K` | it grew by at most that: the earlier scan missed a part |
| `~+900K` | it can be off either way: both did |

A folder that one of the scans did not reach is not listed, as nothing is known of it. The folder above it has the mark.

## duxt by

`duxt by owner FOLDER` adds up what each user has in it, and `duxt by group FOLDER` what each group has:

```
$ duxt by owner /srv
 DISK  LENGTH    ITEMS                         OWNER
 302G    302G  678,083                         /srv
 148G    148G      462  ████████░░░░░░░░  49%  backup
73.1G   73.1G  589,454  ████░░░░░░░░░░░░  24%  root
45.5G   45.5G   63,522  ██░░░░░░░░░░░░░░  15%  git
31.0G   31.0G    6,201  ██░░░░░░░░░░░░░░  10%  999
 4.2G    4.2G   18,444  ░░░░░░░░░░░░░░░░   1%  www-data
```

A file with several names counts once, so the owners together have what the folder has. The names come from
`/etc/passwd` and `/etc/group`, and then from `getent`, which knows the users of a directory such as LDAP. An owner
without a name is shown by its number, as 999 here, which is often the user inside a container. `--older-than 1y`
adds up only the files not used in a year, as [the table](#duxt) does.

For programs: [`--json` and `--csv`](formats.md#duxt-by).

## duxt check

```sh
duxt check --max=500G /srv
```

compares the space on the disk with a limit, or the length of the files with `--apparent-size`. A limit is a number with
`K`, `M`, `G` or `T` for powers of 1024, or `KB`, `MB`, `GB` or `TB` for powers of 1000. With `--older-than 90d` only
the files not used in that time count.

The exit code is 0 within the limit and 3 over it. If part of the folder could not be read, it is 3 when the rest is
over the limit already, and 1 when it is not.

`--min-tape=80` compares the share of the length that is on tape only, on GPFS with Storage Archive. It is 3 when less
of it is, and 1 when part of the folder could not be read, as that part can be on the disk or on tape. Elsewhere the
share is that of the holes of sparse files, as ON TAPE is. With `--max` as well, both are told:

```
$ duxt check --min-tape=80 /gpfs/archive/2025 /gpfs/archive/2026
/gpfs/archive/2025: 99% on tape only (31.6T), at least 80%
/gpfs/archive/2026: 68% on tape only (8.2T), below 80%
```

A share that would round to the other side of the least, or to 0% or 100% when it is neither, is written with one or
two decimals, as 79.7%, and past them as `>99.99%` or `<0.01%`. A folder of no length passes: nothing of it is on the
disk only.

For programs: [`--json`](formats.md#duxt-check).

## duxt tape

`duxt tape FOLDER` shows what of a folder on IBM Storage Scale is on tape, for each entry right in it. On another
filesystem ON TAPE is the holes of sparse files, as with `--tape`, and the line under the table calls them that. M, P
and R need `mmlsattr`:

```
$ duxt tape /gpfs/archive
 DISK  LENGTH  ON TAPE   M  P  R  NAME
 4.1T   46.0T    41.9T  24  2  5  /gpfs/archive
 3.9T   12.1T     8.2T   3  2  5  2026/
 210G   31.8T    31.6T  10  0  0  2025/
19.4G    2.1T     2.1T  10  0  0  2024/
    0   12.0G    12.0G   1  0  0  index.tar
On tape only: 41.9T, 91% of the length.
M, P and R count up to 10 files of each: M on tape only, P on the disk and on tape, R on the disk only, - none known.
```

DISK, LENGTH and ON TAPE are those of [the table](#duxt). M, P and R come from `mmlsattr -L` of IBM Storage Scale, for
the first files found in each entry, up to `--sample` of them, 10 by default; a file is asked about itself, and a link
is not asked about. The sample leaves out what the sizes leave out, with `--exclude`, `-x` and `--older-than`. They are
a sample: a folder of a million files with R 0 can have some on the disk only. An entry with no file that `mmlsattr`
told of has `-` in M, P and R: an empty folder, one whose files are all left out, or one that `mmlsattr` told nothing
of, for which a line under the table says why. Without `mmlsattr` in `PATH` or `/usr/lpp/mmfs/bin` the
table has no M, P and R, and says so. In a narrow terminal ON TAPE stays longest, then M, P and R.

| Option | What it does |
|:---|:---|
| `--sample` | ask about up to this many files of each entry |
| `--resident` | show only the entries with files on the disk only, R above 0 |
| `--tasks` | add the tasks of Storage Archive that run, from `eeadm task list` |
| `--tasks-cmd` | the command that prints `eeadm task list`, such as `ssh tape1 eeadm task list`; `DUXT_EE_TASKS_CMD` sets it as well |
| `--punch`, `--pool` | write a script that gives back the space on the disk of the P files, for the tape pools given as `pool@library` |
| `--older-than` | count and ask about only the files not used for that long; the script takes the files not read or written for that many whole days, rounded up |

A P file is on tape already, so its space on the disk can be given back without a copy.
`--punch stub.sh --pool pool1@lib1` writes a script with a policy for `mmapplypolicy` that migrates the premigrated
files below the folder to that pool, which leaves stubs. Storage Archive has to know the pool. The script is for root on
a node of Storage Archive, and duxt does not run it. The file has to be new, and the folders that Storage Scale and
Storage Archive keep for themselves, such as `.SpaceMan` and `.snapshots`, are left out. The policy is for all of the
folder, so `--punch` takes no `--exclude`. It is written also when the scan reached `--time-limit` or could not read a
part, and not when Ctrl-C or a signal stopped duxt, which says so and ends with 1.

duxt reads `mmlsattr` and `eeadm` as IBM documents their output, and it was tested with programs that write the same,
not on a Storage Scale cluster.

For programs: [`--json` and `--csv`](formats.md#duxt-tape).

## duxt delete

`duxt delete PATH ...` measures what is to go, shows it, and deletes it when you type `yes`:

```
$ duxt delete node_modules /srv/old/logs /usr
DISK  FREED   ITEMS  LAST WRITTEN   NAME
1.2G   1.2G  48,210  96 days ago    /srv/app/node_modules/
410M   4.0K       7  2 minutes ago  /srv/old/logs/ (in use by java 2481)

Cannot be deleted:
  /usr: the system needs it

/srv: 18.0G of 322G free, and 1.2G comes back.

Type yes to delete 48,217 files and folders for good:
```

| Column | What it is |
|:---|:---|
| DISK | the space it takes on the disk |
| FREED | the space that comes back when this one is deleted alone; less than DISK where files have [another name](full-disk.md#what-deleting-gives-back) that stays, and with `≤` where something in it cannot be deleted |
| ITEMS | the number of files and folders, itself included |
| LAST WRITTEN | when anything in it was last written to, made or deleted |
| NAME | the path from the root, without links and never cut; a program that has files in it open, or runs from it, is named behind it |

The name in the list is exact: a space at its end and the characters that only look like a space, or like nothing, are
written out, as `\x20` and `\u00a0`, and a backslash is two.

The sum under the table counts all of them together: a file with one name in each of two folders gives its space back
when both go. It says "up to" where less can come back: when something in a folder stays, on Btrfs, XFS, ZFS, bcachefs
and OCFS2, where files can share their space with a copy or a snapshot, and in a container, where a file can be one of
the image.

Files and folders that you cannot delete are counted under the table: those locked with `chattr +i` and those of other
users in a folder such as `/tmp`, with the path of the first, and those in a folder you may not write to, with the path
of that folder.

**Nothing is deleted before the word.** Any other answer, Ctrl-C, and what was typed before the question delete
nothing. Ctrl-C while it deletes stops it, and what was deleted until then stays deleted.

**Only the entries that were shown are deleted.** Each path is looked up once, and its folder is kept open from then on.
If something else has the name by the time you answer, it stays. A folder goes with all that is in it by then, also what
was made in it after the list was shown.

**Links are deleted and never followed,** neither the ones given nor those in a folder. Only a link on the way to a path
is, as everywhere: with `current` a link to `v2`, `current/cache` is `v2/cache`, and that is the path in the list.

**What is refused:**

- folders that the system needs, such as `/usr`, `/etc`, `/home` or `/var/lib`, also by way of a link, and what has one
  in it. In WSL those of Windows are among them, such as `/mnt/c/Users` and each user's folder in it. What is in them
  can be deleted;
- your home folder, with `sudo` too;
- a folder with another filesystem, a bind mount or a Btrfs subvolume in it, as a whole, and one that a bind mount shows
  at another place. That can be in a container or a service that runs, as with `docker run -v`: it is named then.
  Without `sudo` those of other users may not be seen;
- what is locked with `chattr +i` or `+a`, and what is in a folder you may not write to;
- everything on a filesystem that the system does not list as mounted, as in a `chroot` to a folder that is none: what
  else shows it is not known there;
- `.`, `..` and `/`. There is no default: `duxt delete` alone is an error.

| Option | What it does |
|:---|:---|
| `-n`, `--dry-run` | show what would be deleted, and delete nothing |
| `--yes` | do not ask. Nothing is deleted then unless all of it can be, as nobody reads the list first |
| `--json` | [write JSON](formats.md#duxt-delete); with `--yes` or `--dry-run` |
| `--errors` | after deleting, list everything that could not be, and not the first five |

Without a terminal it does not ask, and needs `--yes` or `--dry-run`.

At the end it says what is gone, how much is free now, what could not be deleted and why, and which deleted files
programs still hold open: their space comes back when the programs close them. The exit code is 0 when everything that
was asked for is gone, and 1 otherwise.

[Internals](internals.md#deleting) says how it is kept from deleting anything else.

## duxt doctor

`duxt doctor FOLDER` says what duxt can see of a folder, and how fast its filesystem answers:

```
$ duxt doctor /srv/data
/srv/data is on nas:/export, nfs4, mounted at /srv.

  space      1.0T, 100G of it free
  duxt grew  The filesystem does not record when files are made, so new files count as written to.
  duxt now   fanotify cannot watch (operation not permitted): a file written and closed between two looks is missed.
             The open files of 3 programs of other users cannot be read.
  saved      2 scans of this folder, the latest 2 days ago, in /home/me/.local/state/duxt/saved.
  answers    150 names asked one at a time: half answered within 750µs, 99 in 100 within 1.5ms, the slowest in 1.5ms.
             Listing the folder took 2.5ms.
```

- **space** is the filesystem's size, as `df` has it, and what of it an ordinary user can still write.
- **duxt grew** and **duxt now** say what those commands can tell here.
- **saved** are the scans that `duxt save` kept of this folder.
- **answers** are the times of up to 200 names of the folder, asked one after another as a scan with one reader asks
  them. A network filesystem answers each over the network, so they are what a scan of it waits for.

On GPFS a line **duxt tape** says whether `mmlsattr` and `eeadm` are there.

A link to a folder is followed, and every line is about that folder. The exit code is 1 when the folder, or every name
in it, cannot be read, and 0 otherwise, whatever the filesystem can or cannot do.

For programs: [`--json`](formats.md#duxt-doctor).

## Options of every scan

`duxt FOLDER`, `browse`, `grew`, `save`, `diff`, `by`, `check` and `tape` read folders, and take these:

| Option | What it does |
|:---|:---|
| `-x`, `--one-file-system` | leave out other filesystems mounted inside, so `duxt -x /` shows the root disk alone; the screen does so by itself |
| `--exclude` | leave out files and folders that match the pattern |
| `-X`, `--exclude-from` | the same for every pattern in a file, one on each line |
| `-j`, `--jobs` | read this many folders at once; [by default](internals.md#scanning) 16, and up to 32 with more CPUs |
| `--time-limit` | stop after this time, like `30s` or `5m`, and show what was measured |
| `--errors` | list everything that could not be read; the screen has no such option |
| `--gentle`, `--no-gentle` | a gentle scan, or not: on by itself on GPFS, which every computer that mounts it shares, and with GPFS below unless `-x` is given |

A gentle scan runs at the lowest CPU priority and in the idle I/O class, as `nice -n 19` and `ionice -c 3` do, and reads
as many folders at once as there are CPUs that nobody uses, up to 8, or one when more than 60% of the memory is in use.
`-j` still sets how many. Fewer readers ask less of a filesystem that other computers use as well. It lasts until duxt
ends.

## What could not be read

A size with `≥` in front is the least it can be: part of the folder could not be read, or the scan was stopped. A file
that says it takes more space than any disk has is left out, and the sizes above it have the mark as well. Lines in
du's format have the bare number, as with du. In both cases the reasons are on stderr and the exit code is 1.

`--errors` lists everything that could not be read. Without it, the first five are listed.

`--time-limit=5m` stops after that time, and Ctrl-C stops at once. Both show what was measured until then. A terminal
that is closed stops it as Ctrl-C does, unless `nohup` started duxt. The first two levels of folders are read first, so
the large ones are in the result. A server that does not answer delays the result by half a second.

## Exit codes

| Code | Meaning |
|---:|:---|
| 0 | everything asked for was measured, or deleted |
| 1 | part of it could not be measured, or the command failed, as with GNU du; for `duxt now`, a program could not be looked at or the kernel dropped events; for `duxt delete`, something is still there |
| 2 | the command line is wrong; nothing was done |
| 3 | `duxt check`: measured, and over the limit, or with less on tape only than `--min-tape` |

The output format does not change the code.

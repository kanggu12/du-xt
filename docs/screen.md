# The screen

- [Its parts](#its-parts)
- [Keys](#keys)
- [What fills the disk now](#what-fills-the-disk-now)
- [Which disk it shows](#which-disk-it-shows)
- [Options](#options)

`duxt` in a terminal opens the screen on the folder you are in, and `duxt browse /srv` opens it on another one.

## Its parts

<p align="center">
  <picture>
    <source media="(prefers-color-scheme: dark)" srcset="assets/parts-dark.png">
    <img alt="The duxt screen on a made-up server's /srv, with numbers from 1 to 8 on its parts: 1 the header with the free space, 2 the table of folders, 3 what grew in the last day, 4 the selected folder backup, 5 its space, 6 its growth, 7 the folders inside it, 8 the status line and the keys." src="assets/parts-light.png">
  </picture>
</p>

1. **The disk.** Its free space, how fast it filled in the last ten seconds, and when it is full, if that is within a
   day. The time is counted at the lower rate of the last ten seconds and the last minute. With no space free it says
   `full`.
2. **The open folder,** the largest entry first. NEW 1D is the space of the files made in the last day. The bar is each
   entry's share of the open folder, with what is new in blue.
3. **What grew in the last day,** each line followed down to the folder that has nearly all of the growth. *new* is the
   space of files made in that time. *written* are older files that were written to: each grew by its size at most,
   which the `≤` says.
4. **The selected entry,** and a sentence on what it grew.
5. **Its space:** on the disk, with its share of the open folder, the length of its files, and what deleting it
   [gives back](full-disk.md#what-deleting-gives-back).
6. **Its growth** in the last hour, day, week, month and year, each bar against its size now.
7. **The largest folders in it.** For the row of files, such as `(3 files)`, it lists the largest files by name.
8. **The status line and the keys.** The line says how much was measured, when, and what could not be read.

A terminal narrower than 100 columns has no right side. Its sentence is on the status line then, and the files are under
the table. The smallest terminal it draws in has 40 columns and 12 rows.

## Keys

| Key | What it does | The same as |
|:---|:---|:---|
| <kbd>↑</kbd> <kbd>↓</kbd> <kbd>PgUp</kbd> <kbd>PgDn</kbd> <kbd>Home</kbd> <kbd>End</kbd> | select | |
| <kbd>→</kbd> or <kbd>Enter</kbd> | open the selected folder | `duxt FOLDER` |
| <kbd>←</kbd> or <kbd>Backspace</kbd> | go back up | |
| <kbd>s</kbd> | sort by space, by what is new, or by name | |
| <kbd>n</kbd> | what fills the disk now | `duxt now FOLDER` |
| <kbd>r</kbd> | measure again, and come back to the folder that is open | |
| <kbd>?</kbd> | the keys, and what the numbers are | |
| <kbd>Esc</kbd> | back from the help and from what fills the disk now; while it measures, show what was measured so far, or keep the scan before | `--time-limit` |
| <kbd>q</kbd> | quit | |

## What fills the disk now

<kbd>n</kbd> opens [`duxt now`](commands.md#duxt-now) on the same disk, with a new look every three seconds and what
each look found below.

<p align="center">
  <picture>
    <source media="(prefers-color-scheme: dark)" srcset="assets/now-dark.png">
    <img alt="The now screen on the made-up /srv: it grew 6.0M in 3 seconds, 2.0M a second, and at that rate its 18.0G free is full in 2 hours. The files that grew, each with the program that writes it: incoming.tmp of git-lfs, access.log of java, a new part of the night's backup of backup-agent, and access.log.1, deleted and still held open by java. Under them the deleted files held open take 900M, and each look of the last 18 seconds with how much it grew." src="assets/now-light.png">
  </picture>
</p>

## Which disk it shows

The screen stays on the disk that the folder is on, as `du -x` does, since the free space in the header is that disk's.
So `duxt browse /` shows the root disk without `/proc` or a network share, and the status line says how many
filesystems were left out. `--cross-file-system` goes into them.

On Btrfs every subvolume is a filesystem of its own here, as for `du -x`. `/home`, where it is a subvolume, and
snapshots are left out of `/`, and the free space is that of the whole disk.

## Options

| Option | What it does |
|:---|:---|
| `--cross-file-system` | go into the other filesystems mounted inside too, as du does |
| `--theme dark` or `light` | the colors, for a terminal that does not tell its own |
| `--exclude`, `-X`, `-j`, `--time-limit` | as for [every scan](commands.md#options-of-every-scan) |

The screen ends with the exit code of its last scan, as `duxt FOLDER` would. Without a terminal `duxt browse` ends with
an error, and `duxt` alone writes lines as du does. The words follow the locale, in English or Korean, and
`DUXT_LANG=en` or `ko` sets them.

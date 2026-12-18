# The screen

- [Its parts](#its-parts)
- [Keys](#keys)
- [Deleting](#deleting)
- [What fills the disk now](#what-fills-the-disk-now)
- [Which disk it shows](#which-disk-it-shows)
- [Options](#options)

`duxt` in a terminal opens the screen on the folder you are in, and `duxt browse /srv` opens it on another one.

`duxt browse --demo` opens it on the `/srv` of a made-up server, where every key can be tried, deleting as well: nothing
of the computer is read or deleted, and its clock and disk go on as a real one would. Without installing anything,
`docker run --rm -it ghcr.io/kanggu12/du-xt-demo` opens the same, and `-e DUXT_LANG=ko` before the image's name shows it
in Korean.

## Its parts

<p align="center">
  <picture>
    <source media="(prefers-color-scheme: dark)" srcset="assets/parts-dark.png">
    <img alt="The duxt screen on a made-up server's /srv, with numbers from 1 to 8 on its parts: 1 the header with the free space, 2 the table of folders, 3 what grew in the last day, 4 the selected folder backup, 5 its space, 6 its growth, 7 the folders inside it, 8 the status line and the keys." src="assets/parts-light.png">
  </picture>
</p>

1. **The disk.** Its free space, how fast it filled in the last ten seconds, and when it is full, if that is within a
   day. The time is counted at the lower rate of the last ten seconds and the last minute, and only once the disk has
   grown for a few seconds in a row, or again and again. With no space free it says `full`.
2. **The open folder,** the largest entry first. NEW 1D is the space of the files made in the last day. The bar is each
   entry's share of the open folder, with what is new in blue.
3. **What grew in the last day,** each line followed down to the folder that has nearly all of the growth. *new* is the
   space of files made in that time. *written* are older files that were written to: each grew by its size at most,
   which the `≤` says.
4. **The selected entry,** and a sentence on what it grew.
5. **Its space:** on the disk, with its share of the open folder, the length of its files, and what deleting it
   [gives back](full-disk.md#what-deleting-gives-back). On GPFS with Storage Archive, or with `--tape`, *tape only* is
   the part of the length that is [on tape only](commands.md#duxt).
6. **Its growth** in the last hour, day, week, month and year, each bar against its size now.
7. **The largest folders in it.** For the row of files, such as `(3 files)`, it lists the largest files by name. That
   row has all that is right in the folder, also the space of its own list of names, so it can be a little more than
   its files together.
8. **The status line and the keys.** The line says how much was measured, when, and what could not be read.

A terminal narrower than 100 columns has no right side. Its sentence is on the status line then, and the files are under
the table. The smallest terminal it draws in has 40 columns and 12 rows.

## Keys

| Key | What it does | The same as |
|:---|:---|:---|
| <kbd>↑</kbd> <kbd>↓</kbd> <kbd>PgUp</kbd> <kbd>PgDn</kbd> <kbd>Home</kbd> <kbd>End</kbd> | select | |
| <kbd>→</kbd> or <kbd>Enter</kbd> | open the selected folder, or the list of the files right in it, with the 1,000 largest | `duxt FOLDER` |
| <kbd>←</kbd> or <kbd>Backspace</kbd> | go back up | |
| <kbd>s</kbd> | sort by space, by what is new, or by name | |
| <kbd>d</kbd> | [mark](#deleting) the selected entry to delete it, or take the mark off | |
| <kbd>c</kbd> | show what is marked, to delete it | `duxt delete PATH` |
| <kbd>n</kbd> | what fills the disk now | `duxt now FOLDER` |
| <kbd>r</kbd> | measure again, and come back to the folder that is open | |
| <kbd>?</kbd> | the keys, and what the numbers are | |
| <kbd>Esc</kbd> | back from the help and from what fills the disk now; while it measures, show what was measured so far, or keep the scan before | `--time-limit` |
| <kbd>q</kbd> | quit | |

<kbd>Ctrl-Z</kbd> gives the terminal back to the shell, and `fg` returns to the screen. A word typed in the question of
a deletion is gone then, and a deletion that runs is not suspended.

## Deleting

It takes three steps, and only the last one deletes.

1. **Mark.** <kbd>d</kbd> puts a `✗` at the selected folder. For a file, open the row of the files, such as `(3 files)`,
   with <kbd>→</kbd> and mark it there. Marks stay while you go through other folders, sort or measure again. A folder
   with a marked one in it has a `•`, and what is in a marked folder has a gray `✗`.
2. **Look.** <kbd>c</kbd> measures everything that is marked again and lists it: its size, what comes back, when it was
   last written to, and the programs that use it. What cannot be deleted is in the list as one that stays; select it to
   see why. <kbd>d</kbd> takes an entry out of the list, and <kbd>Esc</kbd> goes back.
3. **Type `yes`,** in small letters, and press <kbd>Enter</kbd>. <kbd>Esc</kbd> or <kbd>q</kbd> stops the deletion; what
   was deleted until then stays deleted.

<p align="center">
  <picture>
    <source media="(prefers-color-scheme: dark)" srcset="assets/delete-dark.png">
    <img alt="The page that shows what is to be deleted, on the made-up /srv: 2 entries to delete and 1 that stays. /srv/backup/monthly takes 22.0G and was last written to 40 days ago, /srv/docker stays, and /srv/www takes 4.2G, was written to 10 minutes ago and is in use by java 2481. /srv has 18.0G free now, and 26.2G comes back. On the right the selected folder www, measured now, with the program that uses it. Under them the question to type yes to delete 18,453 files and folders for good, with the letters y and e typed." src="assets/delete-light.png">
  </picture>
</p>

After it the screen says how much is free, what could not be deleted and why, which deleted files programs still hold
open, and what is gone. <kbd>↑</kbd> <kbd>↓</kbd> go through it where it is longer than the screen. Then the folders are
measured again, while the table stays.

What it deletes and refuses is what [`duxt delete`](commands.md#duxt-delete) does. `--read-only` opens a screen
without these keys.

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
| `--read-only` | take the keys away that delete |
| `--demo` | open it on a made-up server's `/srv`, to try it; it takes no other folder |
| `--theme dark` or `light` | the colors, for a terminal that does not tell its own |
| `--older-than` | count only the files not used for that long, as [`duxt FOLDER`](commands.md#duxt) does |
| `--tape`, `--no-tape` | show what is on tape only beside the length, or not; on GPFS it is shown by itself, and elsewhere it is the holes of sparse files |
| `--exclude`, `-X`, `-j`, `--time-limit`, `--gentle` | as for [every scan](commands.md#options-of-every-scan) |

The screen ends with the exit code of its last scan, as `duxt FOLDER` would. Without a terminal, or in one that only
adds text (`TERM=dumb`), `duxt browse` ends with an error, and `duxt` alone writes what `duxt .` does. `duxt` with
no folder takes the options of the scan in this table as well, and opens the screen with them. The words follow
the locale, in English or Korean, and `DUXT_LANG=en` or `ko` sets them.

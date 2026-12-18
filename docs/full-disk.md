# When a disk is full

From "no space left on device" to the file, the program or the folder behind it. The examples are of one made-up
server, whose `/srv` is the one in the pictures too.

| The question | The command |
|:---|:---|
| [What fills it right now, and which program?](#what-fills-it-right-now) | `duxt now /srv` |
| [Why does `df` say more than `du` finds?](#deleted-files-that-are-still-open) | `duxt now /srv` |
| [What came in lately?](#what-came-in-lately) | `duxt grew /srv` |
| [What is large?](#what-is-large) | `duxt browse /srv` |
| [Would deleting it help?](#what-deleting-gives-back) | FREED in `duxt /srv` |
| [How does it go away?](#deleting-it) | `duxt delete /srv/tmp` |
| [Whose is it?](commands.md#duxt-by) | `duxt by owner /srv` |
| [What changed since last week?](#the-next-time) | `duxt diff --since 7d /srv` |
| [Can duxt see all of it here?](commands.md#duxt-doctor) | `duxt doctor /srv` |

<p align="center">
  <picture>
    <source media="(prefers-color-scheme: dark)" srcset="assets/answers-dark.svg">
    <img alt="What each command of duxt counts, on one time line from a year ago to now. Columns of cells are the space of /srv by when its files were made. duxt browse /srv counts all of it, with what the last day made in blue. duxt grew --since 7d counts what the last seven days made, and the older files written to in them apart. duxt diff --since 7d sets it against a scan that duxt save kept then, so it also has what is gone. duxt now counts only what is written while it watches, with the program that writes it." src="assets/answers-light.svg">
  </picture>
</p>

## With no space left at all

duxt needs no space on the disk to run. When there is no space to install it, it can go into memory. On most systems
`/dev/shm` is a folder in memory:

```sh
curl -fsSL \
  https://github.com/kanggu12/du-xt/releases/download/v0.5.0/du-xt-0.5.0-linux-installer.sh |
  TMPDIR=/dev/shm DUXT_BIN_DIR=/dev/shm sh
/dev/shm/duxt now /
```

## What fills it right now

```
$ sudo duxt now /srv
/srv (ext4, /dev/sdb1) grew 15.0M in 5 seconds, 3.0M a second.
At that rate its 18.0G free is full in 102 minutes.

GREW  DISK  BY                 NAME
7.5M  7.5M  git-lfs 907        /srv/git/lfs/objects/incoming.tmp (new)
3.8M  2.0G  java 2481          /srv/www/logs/access.log
1.9M  1.9M  backup-agent 3310  /srv/backup/daily/2026-12-15/db/part-0001 (new)
1.9M  900M  java 2481          /srv/www/logs/access.log.1 (deleted, still open)

The files above explain all of it.

Deleted files that programs still hold open take 900M. It comes back when they close them:
900M  java 2481  /srv/www/logs/access.log.1
```

This takes five seconds on a disk of any size, as it reads no folders. The first two lines say whether there is an hour
left or a minute. The table names each file that grew and the program that wrote it, with its process number. With
`sudo` it also sees files that are made and closed within a moment, and the files of other users' programs.

`sudo` does not look in `~/.local/bin`. For duxt installed there, the command is `sudo "$(command -v duxt)" now /srv`.

A disk that grows in bursts can be quiet for five seconds. `--for 2m` watches longer, and Ctrl-C ends it with what was
seen until then.

## Deleted files that are still open

The last lines above are of a log that was deleted, or rotated away, while `java` still writes to it. Its space is in
use until the program closes it, and no folder shows it. That is how `df` can say a disk is full when `du` finds far
less on it. When the program is restarted, or opens its log again, the 900M come back.

## What came in lately

When nothing fills the disk at the moment, the question is what filled it since yesterday:

```
$ duxt grew /srv
         1 hour  6 hours  1 day  3 days  7 days  30 days  90 days  1 year
NEW        824M     2.2G  43.3G    116G    121G     131G     171G    294G
WRITTEN   37.3G    44.2G  44.2G   44.2G   44.2G    44.2G    81.4G       0

Since 2026-12-14 15:02 (1 day ago):
  NEW  WRITTEN    NOW                         NAME
43.3G    44.2G   302G                         /srv
40.2G        0  40.2G  ███████████████░  93%  backup/daily/2026-12-14/db/
 1.4G        0   1.4G  █░░░░░░░░░░░░░░░   3%  git/lfs/objects/
 600M        0   600M  ░░░░░░░░░░░░░░░░   1%  tmp/
 310M     2.8G   4.2G  ░░░░░░░░░░░░░░░░   1%  www/
    0    31.0G  31.0G  ░░░░░░░░░░░░░░░░   0%  postgres/
...
WRITTEN is the size of older files written to in the period. Each grew by anything from nothing to its whole size.
```

No earlier scan is needed. The first lines say when it happened: 43.3G came within the last day, and only 824M of it in
the last hour. The table says where: last night's backup of the database. `--since 7d` asks about the last week.

## What is large

`duxt browse /srv` opens [the screen](screen.md). It has the folders by size, what each made in the last day, and how
fast the disk fills, and goes into a folder with the arrow keys. `duxt /srv` shows the same folders as a table.

## What deleting gives back

The size of a folder and the space that deleting it frees are two numbers. They differ where files have a second name
elsewhere (a hard link), as in backups linked from day to day, in package stores and in container layers. The table has
a FREED column where that is so, and the screen says it under "if deleted".

<p align="center">
  <picture>
    <source media="(prefers-color-scheme: dark)" srcset="assets/sizes-dark.svg">
    <img alt="The three sizes of a folder. vm.img is a file with holes: its length is 64.0M, it takes 16.0M on the disk, and deleting it frees those 16.0M. mail is a folder of 1,000 files of one kilobyte: 1.0M long, 3.9M on the disk, as each takes a whole block, and 3.9M freed. film.mp4 has a second name in another folder: it is 32.0M long, takes 32.0M, and deleting it here frees nothing." src="assets/sizes-light.svg">
  </picture>
</p>

## Deleting it

`duxt delete` takes folders and files, shows what goes, and deletes it when you type `yes`:

```
$ duxt delete /srv/backup/monthly /srv/www/logs
 DISK  FREED  ITEMS  LAST WRITTEN    NAME
22.0G  22.0G      9  40 days ago     /srv/backup/monthly/
 2.8G   2.8G      7  10 minutes ago  /srv/www/logs/ (in use by java 2481)

/srv: 18.0G of 322G free, and 24.8G comes back.

Type yes to delete 16 files and folders for good:
```

The list has what helps to decide. FREED counts what comes back, also for files with a second name elsewhere. LAST
WRITTEN says when something last wrote to the folder; what only reads it does not show there. A program that has files
in it open, or runs from it, is named: the space comes back only when the program closes them, so a log is better
rotated or emptied than deleted. `-n` shows the list and ends there.

On [the screen](screen.md#deleting), <kbd>d</kbd> marks folders and files as you find them, and <kbd>c</kbd> shows the
same list. [Commands](commands.md#duxt-delete) has what is refused, and the options.

## The next time

A saved scan makes the next answer exact: it also has what was deleted and what was moved.

```sh
duxt save /srv                # now, and from a timer once a day
duxt diff --since 7d /srv     # what changed since the scan of a week ago
```

```
$ duxt diff --since 7d /srv
Since the scan of 2026-12-08 15:00 (7 days ago):
BEFORE    NOW  CHANGE  NAME
  202G   302G  +99.8G  /srv
 12.3G   110G  +97.5G  backup/daily/
     -   1.4G   +1.4G  git/lfs/objects/ (new)
  4.0K   600M   +600M  tmp/
  3.9G   4.2G   +308M  www/ (moved from site/)
```

`duxt check --max=350G /srv` ends with the exit code 3 once the folder is over the limit, for a timer or a monitor, and
`duxt --prom` writes the sizes for [Prometheus](formats.md#prometheus).

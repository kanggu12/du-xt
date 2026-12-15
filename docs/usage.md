# Using duxt

- [In a terminal](#in-a-terminal)
- [As du](#as-du)
- [Where it differs from du](#where-it-differs-from-du)
- [What could not be read](#what-could-not-be-read)
- [What grew](#what-grew)
- [A limit for scripts](#a-limit-for-scripts)
- [Exit codes](#exit-codes)
- [JSON](#json)
- [CSV and Prometheus](#csv-and-prometheus)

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

For a whole disk, add `-x`, which leaves out other disks mounted in it: `duxt -x /`.

The words follow the locale, in English or Korean. `DUXT_LANG=en` or `ko` sets them.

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
- `--apparent-size` leaves out the length of folders, as du does from coreutils 9.2 on.
- `--exclude='.*'` leaves out hidden files. With du the pattern also matches the `.` in `./src`, and leaves out everything.
- A wrong option ends with the exit code 2.
- The order is always by name.
- `-L`, `-l`, `-P`, `-S`, `--time` and `--files0-from` are not there, and `DU_BLOCK_SIZE` and the other variables for the
  block size are not read.

## What could not be read

A size with `≥` in front is the least it can be: part of the folder could not be read, or the scan was stopped. Lines in
du's format have the bare number, as with du. In both cases the reasons are on stderr and the exit code is 1.

`--errors` lists everything that could not be read instead of the first few.

`--time-limit=5m` stops after that time, and Ctrl-C stops at once. Both show what was measured until then. The first two
levels of folders are read first, so the large ones are in the result. A server that does not answer delays the result by
half a second.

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
40.0G        0   120G  ████████████████  99%  backup/daily/2026-12-14/db/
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
| 1 | part of it could not be measured, or the command failed, as with GNU du |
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
- The reasons are `unreadable`, `interrupted` (the scan was stopped) and `too-large` (the sum does not fit in 64 bits).
  `duxt grew` adds `rewritten` (older files were written to) and `undated` (the filesystem does not record when files
  were made).
- A path that is not UTF-8 has its bytes in `path_base64` or `top_base64` as well.
- With `-a`, files are in the list too, with `"file": true`. `-d` and `-t` shorten the list.
- A folder that is not there has an `error` and an empty list.
- `duxt check --json` adds `limit` and `over`, which is `null` when the part that was not read decides.

`duxt grew --json` has the same form, with `since`, and `new`, `written`, `grew` and `disk` for each folder that grew.
`grew` is the range from the two others. `periods` has the same three for the whole folder since each moment of the
first lines of the table.

`schema` goes up when a field is removed or changes its meaning. New fields can be added at any time.

## CSV and Prometheus

`--csv` writes the columns `path`, `path_base64`, `disk`, `apparent`, `freed`, `inodes` and `at_least_because`. The sizes
are the least they can be when the last column names a reason. With `duxt grew` the columns are `path`, `path_base64`,
`new`, `written`, `disk` and `at_least_because`.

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

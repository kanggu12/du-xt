# Output for programs

| | `--json` | `--csv` | `--prom` |
|:---|:---:|:---:|:---:|
| [`duxt FOLDER`](#duxt-folder) | yes | yes | yes |
| [`duxt grew`](#duxt-grew) | yes | yes | |
| [`duxt diff`](#duxt-diff) | yes | yes | |
| [`duxt now`](#duxt-now) | yes | | |
| [`duxt by`](#duxt-by) | yes | yes | |
| [`duxt check`](#duxt-check) | yes | | |
| [`duxt tape`](#duxt-tape) | yes | yes | |
| [`duxt delete`](#duxt-delete) | yes | | |
| [`duxt doctor`](#duxt-doctor) | yes | | |

- [What all JSON has in common](#what-all-json-has-in-common)
- [CSV](#csv)
- [Prometheus](#prometheus)

The [exit code](commands.md#exit-codes) is the same in every form.

## What all JSON has in common

Each command writes one object on one line, and `duxt`, `grew`, `by` and `check` one for each folder given. The examples
here are broken up and shortened for reading.

When nothing could be measured, as with a folder that is not there, the object has `"complete": false` and an `error`.
In that of `delete` each item has its own `error`, and `doctor` has one beside each answer that it lacks, such as
`space_error`. Errors are in English in every language. A wrong command line, with exit code 2, writes no object.

**A size is a range.** An exact one has the same `min` and `max`. When part could not be measured, the unknown end is
`null`, and `why` has the reasons:

```json
"disk": {"min": 20480, "max": 20480}
"disk": {"min": 110592, "max": null, "why": ["unreadable"]}
```

| Reason | What it means |
|:---|:---|
| `unreadable` | a folder or a file could not be read |
| `interrupted` | the scan was stopped |
| `too-large` | the sum does not fit in 64 bits |
| `impossible` | a file says that it takes more space than any disk has, and is left out |
| `rewritten` | older files were written to, and grew by anything up to their size |
| `undated` | the filesystem does not record when files were made |

**These fields are in every object,** except that `doctor` has no `complete`:

| Field | What it is |
|:---|:---|
| `schema` | 1. It goes up when a field is removed or changes its meaning; new fields can be added at any time. |
| `top`, or `path` with `now` and `doctor` | the folder as it was given; `doctor` has the full path. `delete` has `items` in its place |
| `complete` | whether everything asked for was measured; with `delete`, whether it was deleted, or could be |

**Paths** in a list are from the folder given, with `"."` for the folder itself. One that is not UTF-8 has its bytes in
`path_base64`, `top_base64` or `from_base64` as well.

## duxt FOLDER

```json
{
  "schema": 1, "top": "/srv", "complete": false,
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

`disk`, `apparent`, `freed` and `inodes` are the table's DISK, LENGTH, FREED and ITEMS. `-d` and `-t` shorten the list.
With `-a` files are in it too, with `"file": true`. A folder that is not there has an `error` and an empty list. On
GPFS, or with `--tape`, each folder has `tape` as well, the table's ON TAPE.

## duxt grew

```json
{
  "schema": 1, "top": "/srv", "complete": true,
  "since": "2026-12-14T15:02:00+09:00",
  "periods": [
    {"since": "2026-12-15T14:02:00+09:00", "new": {…}, "written": {…}, "grew": {…}}
  ],
  "folders": [
    {
      "path": "www",
      "new": {"min": 325058560, "max": 325058560},
      "written": {"min": 3006477107, "max": 3006477107},
      "grew": {"min": 325058560, "max": 3331535667, "why": ["rewritten"]},
      "disk": {"min": 4509715660, "max": 4509715660}
    }
  ]
}
```

`new` and `written` are the table's columns, and `grew` is the range of what these files added. `periods` has the same
three for the whole folder, one for each moment of the table's first lines. `-d` shortens the list.

## duxt diff

```json
{
  "schema": 1, "top": "/srv", "complete": true,
  "before": {"top": "/srv", "at": "2026-12-08T15:00:12+09:00", "complete": true},
  "after": {"top": "/srv", "at": "2026-12-15T15:02:00+09:00", "complete": true},
  "folders": [
    {
      "path": "www", "was": true, "is": true, "from": "site",
      "before": {"disk": {…}, "apparent": {…}, "freed": {…}, "inodes": {…}},
      "after": {"disk": {…}, "apparent": {…}, "freed": {…}, "inodes": {…}},
      "grew": {"min": 322961408, "max": 322961408}
    }
  ]
}
```

The folders are those that changed. `was` and `is` say whether a folder was there in each scan, and `from` is the path
of a moved one before. `grew` is the range that the change of the space on the disk is in. When `--from` names a file
that cannot be read and no folder was given, `top` is `null` beside the `error`.

## duxt now

```json
{
  "schema": 1, "path": "/srv", "complete": true,
  "mount": "/srv", "type": "ext4", "source": "/dev/sdb1",
  "seconds": 5.01,
  "used": {"before": 324270030848, "after": 324285759488}, "free": 19327352832, "grew": 15728640,
  "found": {"min": 15728640, "max": 15728640},
  "files": [
    {
      "path": "/srv/www/logs/access.log",
      "contained": false, "new": false, "deleted": false,
      "grew": {"min": 3932160, "max": 3932160}, "disk": 2147483648,
      "by": [{"pid": 2481, "name": "java"}]
    }
  ],
  "held": [{…}],
  "events": true, "refused": 0, "lost": false, "gone": 0
}
```

| Field | What it is |
|:---|:---|
| `mount`, `type`, `source` | the filesystem, as the mount table has it |
| `seconds` | how long it watched |
| `used`, `free`, `grew` | the filesystem's own count: used before and after, what is left at the end, and the difference |
| `found` | how much the files grew together |
| `files` | each file that grew, the most first |
| `held` | the deleted files still held open at the end, the largest first |
| `contained` | the path is the one inside a container |
| `by` | the programs that wrote it, those seen writing first, then those that only hold it open for that; one that ended before it was looked up has an empty name |
| `events` | whether fanotify watched, which takes root |
| `refused` | how many programs could not be looked at |
| `lost` | whether the kernel dropped events |
| `gone` | how many older files were deleted |

`complete` is false when `refused` or `lost` say that part was missed. The path of a file is empty when it is longer
than 4,096 bytes.

## duxt by

```json
{
  "schema": 1, "top": "/srv", "complete": true, "by": "owner",
  "owners": [
    {"id": 34, "name": "backup", "disk": {…}, "apparent": {…}, "inodes": {…}}
  ]
}
```

`by` is `owner` or `group`. The one with the most space is first, and `name` is `null` for one without a name.

## duxt check

The object is that of [`duxt FOLDER`](#duxt-folder) with the folder alone, and has `limit` in bytes and `over`. `over`
is `null` when the part that was not read decides. With `--min-tape` it has `min_tape` in percent and `below` in the
same way, and the folder has `tape`; without `--max` there is no `limit` and `over`.

## duxt tape

```json
{
  "schema": 1, "top": "/gpfs/archive", "complete": true, "mmlsattr": true, "sample": 10,
  "tasks": {"running": 2, "ids": ["7168", "7170"]},
  "folders": [
    {
      "path": ".", "disk": {…}, "apparent": {…}, "tape": {…},
      "migrated": 24, "premigrated": 2, "resident": 5, "unknown": 0
    },
    {
      "path": "index.tar", "file": true, "disk": {…}, "apparent": {…}, "tape": {…},
      "migrated": 1, "premigrated": 0, "resident": 0, "unknown": 0
    }
  ]
}
```

The folder itself comes first, then what is right in it, the largest first. `migrated`, `premigrated` and `resident` are
M, P and R, and `unknown` the files of the sample that `mmlsattr` told nothing of. `mmlsattr` says whether it is there.
`sample` is 0 without it or with `--sample 0`, and the counts are left out then. `tasks` is there with `--tasks` or
`--tasks-cmd`, and `tasks_error` in its place when they could not be found out; `ids` are the first three.

## duxt delete

```json
{
  "schema": 1, "dry_run": false, "complete": true,
  "items": [
    {
      "given": "node_modules", "path": "/srv/app/node_modules", "kind": "folder",
      "disk": {…}, "apparent": {…}, "freed": {…}, "inodes": {…},
      "written": "2026-09-12T08:14:00+02:00", "unread": 0, "fixed": 0,
      "programs": [{"pid": 2481, "name": "java", "files": 1}]
    },
    {"given": "node_modules/a", "path": "/srv/app/node_modules/a", "in": "/srv/app/node_modules"}
  ],
  "freed": {…}, "at_most": false, "unseen": 0,
  "disks": [{"mount": "/srv", "freed": {…}, "at_most": false, "free": {"before": 19327352832, "after": 20615843021}}],
  "deleted": {
    "inodes": 48210, "disk": 1288490189, "seconds": 0.84, "stopped": false,
    "left": [], "left_more": 0,
    "held": [{"path": "/srv/app/node_modules/log", "disk": 4096, "by": [{"pid": 2481, "name": "java", "files": 1}]}]
  }
}
```

With a path that is refused, as `/usr`, nothing is deleted: `complete` is `false`, `deleted` is `null`, and the item has
the reason:

```json
{"given": "/usr", "path": "/usr", "error": "the system needs it"}
```

| Field | What it is |
|:---|:---|
| `items` | one for each path, in the order given |
| `kind` | `folder`, `file` or `link` |
| `written` | when anything in it was last written to; left out where that is not known |
| `unread` | how many folders in it could not be read; they stay, unless they are empty |
| `fixed` | how many files and folders in it this user cannot delete, which stay with the folders they are in; `fixed_at` is the path of the first, or of the folder that has it when that is closed to changes |
| `programs` | the programs with files open in it, or that run from it; one with `pid` 0 is a disk such as `loop0` whose content is a file in it |
| `in` | the other one given that this one is in, and goes with |
| `error` | why it cannot be deleted; `where` is the place that is the reason, as a mount, and `programs` are the containers and services that have it mounted |
| `freed` | the space that comes back, all taken together; `at_most` is `true` where less can come back |
| `unseen` | how many programs of other users could not be asked for their open files |
| `disks` | the same for each filesystem, with the space free before and, when something was deleted, after |
| `deleted` | how it went, or `null` when nothing was deleted: with `--dry-run`, or when something cannot be |
| `left`, `left_more` | what could not be deleted all the same, each with its `error`, up to 10,000, and how many more |
| `held` | the deleted files that programs hold open, the largest first |

## duxt doctor

```json
{
  "schema": 1, "path": "/srv/data",
  "filesystem": {"mount": "/srv", "type": "nfs4", "source": "nas:/export"},
  "space": {"size": 1099511627776, "used": 992137445376, "free": 107374182400},
  "dated": false, "events": false, "refused": 3,
  "saved": {"dir": "/home/me/.local/state/duxt/saved", "at": ["2026-12-13T09:30:00Z"]},
  "answers": {"names": 150, "refused": 0, "list_ns": 2500000, "middle_ns": 750000, "p99_ns": 1500000, "slowest_ns": 1500000},
  "archive": false
}
```

`dated` says whether the filesystem records when files are made, and `events` whether fanotify can watch it. `refused`
is how many programs' open files cannot be read. `archive` says whether it is GPFS, and there `mmlsattr` and `eeadm` are
the paths of those programs, or `null`. A part that could not be found out is `null`, with its error beside it,
as `answers_error`.

## CSV

Every table starts with `path` and `path_base64`. The sizes are in bytes, and they are the least they can be when
`at_least_because` names a reason. With `grew`, the reason `rewritten` is about the growth: `new`, `written` and `disk`
are exact. The paths start with the folder as it was given.

| Command | Columns after the first two |
|:---|:---|
| `duxt FOLDER` | `disk`, `apparent`, `freed`, `inodes`, `at_least_because`, and `tape` on GPFS or with `--tape` |
| `duxt grew` | `new`, `written`, `disk`, `at_least_because` |
| `duxt diff` | `before`, `after`, `change`, `state`, `from`, `at_least_because`, `from_base64` |
| `duxt by` | `id`, `name`, `disk`, `apparent`, `inodes`, `at_least_because` |
| `duxt tape` | `disk`, `apparent`, `tape`, `migrated`, `premigrated`, `resident`, `unknown` |

With `diff`, `change` is `after` less `before`, and `state` is `changed`, `new`, `gone` or `moved`.

## Prometheus

`--prom` writes metrics for node_exporter's textfile collector, for the folders given and with `-d` for those below. The
file is moved into place whole, so the collector never reads half of one:

```sh
duxt --prom -d 1 /srv > /var/lib/node_exporter/duxt.prom.new
mv /var/lib/node_exporter/duxt.prom.new /var/lib/node_exporter/duxt.prom
```

| Metric | What it is |
|:---|:---|
| `duxt_disk_bytes` | the space on the disk |
| `duxt_apparent_bytes` | the length of the files |
| `duxt_freed_bytes` | the space that removing the folder frees |
| `duxt_inodes` | the number of files and folders |
| `duxt_tape_bytes` | the length that has no space on the disk, on tape only; on GPFS or with `--tape` |
| `duxt_complete` | 1, or 0 when part of the folder was not measured and the others are the least they can be |

Each has the label `path`. In its value a backslash is `\\` and a byte that is not UTF-8 is `\xff`, so that two
paths never have one label. The file escapes the backslashes once more, as Prometheus asks: `\\\\` and `\\xff`.

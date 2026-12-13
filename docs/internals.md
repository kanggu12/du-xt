# du-xt internals

- [Layout](#layout)
- [Sizes](#sizes)
- [Ranges](#ranges)
- [Exit codes](#exit-codes)
- [JSON](#json)
- [Tests](#tests)

## Layout

The packages are in layers, and a package imports from its own layer and the ones below it.
`internal/layers_test.go` checks this, and fails on a folder that is in no layer.

| Layer | Package | What it holds |
|:---|:---|:---|
| cmd | `cmd/duxt` | `main` |
| front | `cli` | the commands and their exit codes |
| core | `ledger` | sizes as ranges, and the comparison with what the filesystem reports; no I/O |
| any | `version` | the version of the build |
| tests only | `testutil/fstree` | folders of files for tests, by hand and at random |
| | `testutil/reference` | the reference measurement, its faults, and GNU du |

Between core and front come `machine`, `settings`, `engine` and `app`, which have no packages yet.

## Sizes

Every folder has three sizes:

| Size | What it is | GNU du |
|:---|:---|:---|
| disk | the space the folder takes on disk; a file with several links in the folder counts once | `du -s folder` |
| apparent | the length of its files and symbolic links | `du -s --apparent-size folder`, from coreutils 9.2 on |
| freed | the space that removing the folder frees; files with a link elsewhere are left out | not shown |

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

## Exit codes

| Code | Meaning |
|---:|:---|
| 0 | everything asked for was measured |
| 1 | part of it could not be measured, or the command failed, as with GNU du |
| 2 | the command line is wrong; nothing was done |
| 3 | `duxt check`: measured, and over the limit |

The output format does not change the code.

## JSON

`--json` prints one object. The folder asked about has the path `"."`.

```json
{
  "schema": 1,
  "complete": false,
  "folders": [
    {
      "path": ".",
      "disk": {"min": 110592, "max": null, "why": ["unreadable"]},
      "apparent": {"min": 102400, "max": null, "why": ["unreadable"]},
      "freed": {"min": 110592, "max": null, "why": ["unreadable"]}
    }
  ]
}
```

An exact size has the same `min` and `max` and no `why`. An unknown end is `null`. A path that is not UTF-8 has its bytes
in `path_base64` as well. `schema` goes up when a field is removed or changes its meaning. New fields can be added at any
time.

## Tests

`make check` runs the unit tests and checks the comparison itself. `make compare` compares duxt.

`test/compare` has folders that disk usage tools have measured wrong, and random trees made by writing, appending,
cutting, linking, moving and deleting files. Each is measured by:

1. **GNU du**, with one run per folder.
2. **The reference** (`testutil/reference`), which lists every file and computes each folder from the whole list. Its
   sizes have to match GNU du's to the byte. It also computes `freed`.
3. **duxt**, read from its JSON and its exit code.

Each case lists the faults it has to notice, such as a linked file counted twice, a mount crossed, or a name cut at a
line break. The reference can make each of these mistakes, and the suite fails when a case does not notice one it lists.

Cases with a mount run in a mount namespace of their own. The case with a closed folder runs as a user without root's
rights. With `COMPARE_ALL=1`, as in CI, a case that cannot run is a failure.

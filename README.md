<p align="center">
  <picture>
    <source media="(prefers-color-scheme: dark)" srcset="docs/assets/logo-dark.svg">
    <img alt="du-xt" src="docs/assets/logo-light.svg" width="294">
  </picture>
</p>

<p align="center">
  <b>Disk usage for a disk that is filling up.</b><br>
  What fills it, what grew in it lately, and what grows it right now, with the program that writes.
</p>

<p align="center">
  <a href="https://github.com/kanggu12/du-xt/actions/workflows/ci.yml"><img alt="CI" src="https://github.com/kanggu12/du-xt/actions/workflows/ci.yml/badge.svg"></a>
  <a href="https://github.com/kanggu12/du-xt/releases"><img alt="Release v0.1.0" src="docs/assets/badges/release.svg"></a>
  <a href="LICENSE"><img alt="License: MIT" src="docs/assets/badges/license.svg"></a>
  <img alt="Runs on Linux, x64 and arm64" src="docs/assets/badges/runs-on.svg">
</p>

<p align="center">
  <a href="#quick-start">Quick start</a> |
  <a href="#what-it-does">What it does</a> |
  <a href="#how-it-works">How it works</a> |
  <a href="#documentation">Documentation</a> |
  <a href="#contributing">Contributing</a>
</p>

<picture>
  <source media="(prefers-color-scheme: dark)" srcset="docs/assets/screen-dark.png">
  <img alt="The duxt screen on a made-up server's /srv. The header says 18.0G is free, the disk fills at 2.0M a second, and it is full in 2 hours. On the left, the folders by size with what each made in the last day: backup has 148G, 41.0G of it new. Under them, where the new files are: backup/daily/2026-12-14/db, git/lfs/incoming, tmp and www/uploads/2026-12. On the right, backup: its space, its growth over the last hour, day, week, month and year, each bar against its 148G now, and the four folders in it." src="docs/assets/screen-light.png">
</picture>

When a disk fills up, the question is what is new. duxt shows the folders by size with what each made in the last day,
how fast the disk fills, and which files grow it right now and which program writes them, on the first run, with no
scan saved before. Each folder's size is the one GNU `du -s` gives for it, to the byte, and duxt takes du's common
options and writes its lines, so it also works in place of du in scripts.

## Quick start

Linux on x64 or arm64:

```sh
# 1. Install v0.1.0 into ~/.local/bin.
curl -fsSL https://github.com/kanggu12/du-xt/releases/download/v0.1.0/du-xt-0.1.0-linux-installer.sh | sh
export PATH="$HOME/.local/bin:$PATH"   # this shell; the installer says if your PATH needs it

# 2. Open the screen on the root disk: its folders by size, with what each made in the last day.
duxt browse /

# 3. What grows the disk right now, and which program writes it.
duxt now /
sudo "$(command -v duxt)" now /   # as root, also the files written and closed between its looks
```

The same answers as lines, for a terminal or a script:

```sh
duxt -sh /srv/*                  # as du -sh
duxt grew --since 7d /srv        # what was made or written in the last 7 days
duxt save /srv                   # keep the size of every folder, to compare with later
duxt diff --since 7d /srv        # what changed since the scan saved a week ago
duxt check --max=500G /srv       # exit code 3 when it is over the limit
duxt --json /srv                 # every folder, for a program; also --csv and --prom
```

With Go, `go install github.com/kanggu12/du-xt/cmd/duxt@latest` builds it from source.

## What it does

- **What fills the disk.** The folders by size, the same bytes as GNU du
  ([where it differs](docs/usage.md#where-it-differs-from-du) is on purpose), and the space that deleting a folder
  gives back. A size that misses what could not be read is marked "at least".
- **What grew lately, on the first run.** `duxt grew` tells the files made in the last days from older files written
  to, from the times the filesystem keeps, with no scan saved before.
- **What grows it right now.** `duxt now` reads none of the disk's folders. It watches the disk for a few seconds and
  names the files that grew, the programs that wrote them, and the deleted files that programs still hold open.
- **Against a saved scan.** `duxt save` and `duxt diff` give what changed to the byte, with the folders made, deleted
  or moved.
- **For scripts.** du's lines and common options, `--json`, `--csv` and `--prom`, and exit codes that tell "over the
  limit" from "could not measure".
- **Light.** It changes nothing it measures, opens no connection of its own, and keeps one size for each folder.

<picture>
  <source media="(prefers-color-scheme: dark)" srcset="docs/assets/now-dark.png">
  <img alt="The now screen on the made-up /srv: it grew 6.0M in 3 seconds, 2.0M a second, and at that rate its 18.0G free is full in 2 hours. The files that grew, each with the program that writes it: incoming.tmp of git-lfs, which is new, access.log of java, a part of the night's backup of backup-agent, and access.log.1, deleted and still held open by java. Under them the deleted files held open take 900M, and each look of the last 18 seconds with how much it grew." src="docs/assets/now-light.png">
</picture>

## How it works

<picture>
  <source media="(prefers-color-scheme: dark)" srcset="docs/assets/answers-dark.svg">
  <img alt="Where each answer of duxt comes from, on a time axis from a year ago to now. duxt /srv: what is there, from one scan of the folders, the same bytes as GNU du. duxt grew --since 7d /srv: the last seven days, from the times of the files in that scan, made in the period or older and written to. duxt diff --since 7d /srv: the same seven days against a scan duxt save kept then, every folder to the byte, with what was deleted or moved. duxt now /srv: the last seconds, without a scan: the files written, the programs that write them, and the free space." src="docs/assets/answers-light.svg">
</picture>

A scan reads every folder once, several at a time, and asks the filesystem about each file with one call that also gives
the time it was made. That is how one scan answers both what is there and what is new: a file made in the last seven
days counts as new, and an older one written to since counts as written. `duxt now` asks the kernel instead: `/proc` has
the files each program holds open, with root fanotify reports each file made, written and closed, moved or deleted, and
the used space is read before the first look and after the last. [Internals](docs/internals.md) has the layers, each
size's meaning, and the tests that compare duxt with GNU du.

## What it runs on

Linux on x64 or arm64. `duxt grew` tells new files from older ones where the filesystem records when each file was
made; elsewhere it says so and counts them as written to. `duxt now` sees each file written and closed when it runs as
root on Linux 5.9 or newer, and otherwise the files programs hold open. `duxt doctor` says which of these work on a
folder. macOS and Windows are planned.

## Documentation

| Guide | What it covers |
|:---|:---|
| [Usage](docs/usage.md) | the screen, the table, what grows now and what grew, saved scans, owners, what duxt can see, du's options, exit codes, JSON, CSV and Prometheus |
| [Internals](docs/internals.md) | the layers, what each size means, how a scan works, saved scans, how `duxt now` watches, the screen, the tests |

## Contributing

[CONTRIBUTING.md](.github/CONTRIBUTING.md) has how to build and test, and what a change needs. Report a problem in
[Issues](https://github.com/kanggu12/du-xt/issues/new/choose), which asks for the output that helps; see what changed
in [CHANGELOG.md](CHANGELOG.md), and report security problems as [SECURITY.md](.github/SECURITY.md) says.

## License

MIT ([LICENSE](LICENSE)). The libraries duxt is built from and the font its logo and figures are drawn from are listed
with their licenses in [THIRD_PARTY_NOTICES.md](docs/THIRD_PARTY_NOTICES.md).

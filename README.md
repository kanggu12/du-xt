<p align="center">
  <picture>
    <source media="(prefers-color-scheme: dark)" srcset="docs/assets/logo-dark.svg">
    <img alt="du-xt" src="docs/assets/logo-light.svg" width="290">
  </picture>
</p>

<p align="center">
  <b>The du for a disk that is filling up.</b><br>
  What fills it, what grew in it lately, and which program writes to it right now.
</p>

<p align="center">
  <a href="https://github.com/kanggu12/du-xt/actions/workflows/ci.yml"><img alt="CI" src="https://github.com/kanggu12/du-xt/actions/workflows/ci.yml/badge.svg"></a>
  <a href="https://github.com/kanggu12/du-xt/releases"><img alt="Release v0.5.1" src="docs/assets/badges/release.svg"></a>
  <a href="LICENSE"><img alt="License: MIT" src="docs/assets/badges/license.svg"></a>
  <a href="https://github.com/kanggu12/du-xt/pkgs/container/du-xt-demo"><img alt="Demo image" src="docs/assets/badges/demo.svg"></a>
  <img alt="Runs on Linux, x64 and arm64" src="docs/assets/badges/runs-on.svg">
</p>

<p align="center">
  <a href="#quick-start">Quick start</a> |
  <a href="#what-it-does">What it does</a> |
  <a href="#how-it-works">How it works</a> |
  <a href="#how-it-compares">How it compares</a> |
  <a href="#documentation">Documentation</a> |
  <a href="#contributing">Contributing</a>
</p>

<p align="center">
  <picture>
    <source media="(prefers-color-scheme: dark)" srcset="docs/assets/demo-dark.gif">
    <img alt="The duxt screen on a made-up server's /srv, in motion. The header says 18.0G is free, the disk fills at 2.0M a second, and it is full in 2 hours. On the left are the folders by size with what each made in the last day, and under them what grew; on the right the selected folder, its space and its growth over the last hour, day, week, month and year. The arrow keys go down to postgres, then into backup and its daily folder, where last night's backup made 40.2G. The key n shows what fills the disk now: the files that grow, each with the program that writes it." src="docs/assets/demo-light.gif">
  </picture>
</p>

When a disk fills up, the question is what is new. duxt answers it on the first run, with no scan saved before: the
folders by size with what each made in the last day, how fast the disk fills, and the files that grow right now with the
program that writes each. A folder has the size that GNU `du -s` gives it, to the byte, and duxt takes du's common
options and writes its lines, so it also works in place of du in scripts.

## Quick start

Linux on x64 or arm64:

```sh
# 1. Install v0.5.1 into ~/.local/bin.
curl -fsSL https://github.com/kanggu12/du-xt/releases/download/v0.5.1/du-xt-0.5.1-linux-installer.sh | sh
export PATH="$HOME/.local/bin:$PATH"   # this shell; the installer says if your PATH needs it

# 2. Open the screen on the root disk.
duxt browse /

# 3. What fills the disk right now, and which program writes it.
sudo "$(command -v duxt)" now /        # without sudo, what your own programs write
```

The same answers as lines, for a terminal or a script:

```sh
duxt -sh /srv/*               # as du -sh
duxt grew --since 7d /srv     # what was made or written in the last 7 days
duxt save /srv                # keep the size of every folder, to compare with later
duxt diff /srv                # what changed since then; --since 7d: since a week ago
duxt check --max=500G /srv    # exit code 3 when it is over the limit
duxt delete /srv/old          # show what goes and what comes back, and delete it when you type yes
duxt tape /gpfs/archive       # on GPFS: what is on tape, and which files are on the disk, on tape or both
duxt --json /srv              # every folder, for a program; also --csv and --prom
```

Is it full already? [When a disk is full](docs/full-disk.md) goes from "no space left on device" to the file behind it.
To try the screen first, deleting as well, on a made-up server: `docker run --rm -it ghcr.io/kanggu12/du-xt-demo`, or
`duxt browse --demo` once it is installed. Nothing of the computer is read or deleted.
To remove what the script installed, delete `~/.local/bin/duxt`, and `~/.local/state/duxt` with the scans that `duxt
save` kept. With Go, `go install github.com/kanggu12/du-xt/cmd/duxt@latest` builds duxt from source.

## What it does

- **What fills the disk right now.** `duxt now` watches for five seconds and names the files that grew, the programs
  that wrote them, and the deleted files that programs still hold open. It reads no folders, so the size of the disk
  does not matter.
- **What grew lately, on the first run.** `duxt grew` shows the files made in the last days, and separately the older
  files written to. The filesystem keeps both times.
- **What is large.** The folders by size, the same bytes as GNU du, and the space that deleting one gives back. When
  part of a folder could not be read, its size has `≥` in front.
- **Deletes what you have looked at.** Mark folders and files on the screen, or name them to `duxt delete`. It measures
  them again, shows what goes, what comes back and which programs use them, and deletes when you type `yes`.
  A folder that the system needs, or with another disk mounted in it, stays.
- **What changed, to the byte.** `duxt save` and `duxt diff` compare two scans, with the folders made, deleted or moved.
- **GPFS with tape.** On IBM Storage Scale with Storage Archive the table has what is on tape only, `duxt tape` tells
  which files of each folder are on the disk, on tape or both, and writes the policy that gives back the space of those
  on both. A scan there runs at the lowest priority, with at most 8 readers unless `-j` sets how many.
- **For scripts.** du's lines and options, JSON, CSV and Prometheus, and exit codes that tell "over the limit" from
  "could not measure".
- **Light.** One program of 8 MB. Measuring changes nothing, and it opens no connection.

## How it works

<p align="center">
  <picture>
    <source media="(prefers-color-scheme: dark)" srcset="docs/assets/answers-dark.svg">
    <img alt="What each command of duxt counts, on one time line from a year ago to now. Columns of cells are the space of /srv by when its files were made. duxt browse /srv counts all of it, with what the last day made in blue. duxt grew --since 7d counts what the last seven days made, and the older files written to in them apart. duxt diff --since 7d sets it against a scan that duxt save kept then, so it also has what is gone. duxt now counts only what is written while it watches, with the program that writes it." src="docs/assets/answers-light.svg">
  </picture>
</p>

One scan answers both what is there and what is new, as the filesystem tells when each file was made along with its
size. `duxt now` asks the kernel instead: `/proc` has the files each program holds open, and as root fanotify reports
each file made, written and closed, moved or deleted in between.

<p align="center">
  <picture>
    <source media="(prefers-color-scheme: dark)" srcset="docs/assets/pieces-dark.svg">
    <img alt="How duxt is put together. On the left what it reads: every folder once, with getdents64 and statx; the scans duxt save kept; and the kernel, with /proc, fanotify and the filesystem's own count. In the middle the parts that work with it: the scan with 16 to 32 readers, the comparison of two scans side by side, and the watch that looks every second. All of them give sizes that are exact or say what they are at least. On the right where those go: the screen, tables for people, du's lines, JSON, CSV and Prometheus, and the exit code." src="docs/assets/pieces-light.svg">
  </picture>
</p>

[Internals](docs/internals.md) has the layers, the meaning of each size, and the tests that compare duxt with GNU du.

## How it compares

Other tools find what is large. duxt is for what is new.

| | duxt | du | ncdu | gdu | dua | dust |
|:---|:---:|:---:|:---:|:---:|:---:|:---:|
| Files that grow now, and the program | yes | | | | | |
| What grew lately | files made, files written to | | | files written to | | files written to |
| Compares two scans | yes | | | | yes | |
| Space that deleting gives back | yes, for hard links | | yes, for hard links | yes, for reflinks | | |
| du's options and lines | yes | yes | | | | |
| A screen to go through the folders | yes | | yes | yes | yes | |
| Deletes from its screen | yes | | yes | yes | yes | |
| What is on tape, on GPFS | yes | | | | | |

GNU du 9.7, ncdu 2.9.1, gdu 6.0.0, dua 3.2.0 and dust 1.2.8, in December 2026.

The first scan of a disk, with nothing of it in the cache:

<p align="center">
  <picture>
    <source media="(prefers-color-scheme: dark)" srcset="docs/assets/speed-dark.svg">
    <img alt="The first scan of a disk, with nothing of it in the cache, in seconds, as the middle of three runs on 4 CPUs. SSD, 580,000 files and folders: duxt 2.3, gdu 2.5, dua 5.3, dust 6.1, GNU du 18.1, ncdu 18.2. a disk over a network, 45,000, each answer after 1 ms: duxt 0.5, gdu 1.0, dua 1.7, dust 1.7, GNU du 6.0, ncdu 6.0." src="docs/assets/speed-light.svg">
  </picture>
</p>

[Speed](docs/internals.md#speed) says how this was measured, with duxt 0.2.1, and that 0.4.2 reads as fast.

## What it runs on

Linux on x64 or arm64. `duxt grew` tells new files from older ones where the filesystem records when each file was made,
as ext4, XFS, Btrfs and tmpfs do; elsewhere it says so and counts them as written to. `duxt now` sees each file written
and closed when it runs as root on Linux 5.9 or newer, and otherwise the files programs hold open. On IBM Storage Scale,
`duxt tape` reads `mmlsattr` and `eeadm` as IBM documents them, and was tested with programs that write the same, not on
a Storage Scale cluster.
`duxt doctor` says which of these work on a folder.

## Documentation

| Guide | What it covers |
|:---|:---|
| [When a disk is full](docs/full-disk.md) | from the error to the file, the program or the folder, question by question |
| [The screen](docs/screen.md) | its parts, its keys, deleting from it, which disk it shows, and a demo to try it |
| [Commands](docs/commands.md) | every command and option, how to read each table, where duxt differs from du, exit codes |
| [Output for programs](docs/formats.md) | JSON, CSV and Prometheus |
| [Internals](docs/internals.md) | the layers, what each size means, how a scan, a watch and a deletion work, the speed, the tests |

## Contributing

[CONTRIBUTING.md](.github/CONTRIBUTING.md) has how to build and test, and what a change needs. Report a problem in
[Issues](https://github.com/kanggu12/du-xt/issues/new/choose), which asks for the output that helps; see what changed
in [CHANGELOG.md](CHANGELOG.md), and report security problems as [SECURITY.md](.github/SECURITY.md) says.

## License

MIT ([LICENSE](LICENSE)). The libraries duxt is built from and the font its logo and figures are drawn from are listed
with their licenses in [THIRD_PARTY_NOTICES.md](docs/THIRD_PARTY_NOTICES.md).

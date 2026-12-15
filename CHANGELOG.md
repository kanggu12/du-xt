# Changelog

All notable changes are listed here. The format follows [Keep a Changelog](https://keepachangelog.com/en/1.1.0/), and
versions follow [semantic versioning](https://semver.org/): a release that adds something raises the minor number, one
that only fixes raises the patch number. Each release's section here is its release notes.

## [Unreleased]

## [0.1.0] - 2026-12-15

The first release, for Linux on x64 and arm64: what fills a disk, what grew in it lately, and what grows it right now.

### Added

- `duxt folder` shows what is in a folder, the largest first, with the space on disk, the length of the files, and the
  space that removing each entry frees.
- du's lines and its common options, for scripts and pipes.
- `--json`, `--csv` and `--prom`.
- `duxt check --max=SIZE` compares folders with a limit and ends with the exit code 3 when one is over it.
- `duxt now` shows what fills a disk right now: how fast, the files that grew and the programs that wrote them, and
  the deleted files that programs still hold open. It reads none of the disk's folders.
- `duxt grew` shows what was made or written lately, from the times of the files, without an earlier scan.
- `duxt save` keeps the size of every folder, and `duxt diff` shows what changed since, to the byte, with the folders
  that were made, deleted or moved.
- `duxt by owner` and `duxt by group` show what each user or group has, with the names from the system's directory.
- `--time-limit` and Ctrl-C end a scan with what was measured until then. Sizes that are not exact are marked.
- `duxt` alone in a terminal, or `duxt browse folder`, opens a screen: the folders by size with what each made in the
  last day, how fast the disk fills, and what grows it now. It stays on the folder's filesystem, as `du -x` does;
  `--cross-file-system` goes into the others.
- The words are English or Korean, from the locale or `DUXT_LANG`.
- `duxt doctor` says what duxt can see of a folder: whether the filesystem records when files are made, whether
  fanotify can watch it, the programs whose files cannot be read, the saved scans, and how fast it answers.

[Unreleased]: https://github.com/kanggu12/du-xt/compare/v0.1.0...HEAD
[0.1.0]: https://github.com/kanggu12/du-xt/releases/tag/v0.1.0

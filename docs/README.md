<p align="center">
  <picture>
    <source media="(prefers-color-scheme: dark)" srcset="assets/logo-dark.svg">
    <img alt="du-xt" src="assets/logo-light.svg" width="230">
  </picture>
</p>

# Documentation

| Guide | What it covers |
|:---|:---|
| [When a disk is full](full-disk.md) | from "no space left on device" to what is behind it: what fills it now, deleted files still open, what came in lately, what deleting gives back, deleting it, and the next time |
| [The screen](screen.md) | its eight parts, the keys, deleting, what fills the disk now, which disk it shows, a demo to try it |
| [Commands](commands.md) | every command and option, how to read each table, where duxt differs from du, GPFS with tape, what could not be read, exit codes |
| [Output for programs](formats.md) | the JSON of each command, CSV, Prometheus |
| [Internals](internals.md) | the layers, what each size means, how a scan works on an SSD, a network and a hard disk, files with several names, saved scans, a shared filesystem and what is on tape, how `duxt now` watches, what keeps `duxt delete` in its folder, the speed, the tests |
| [Third-party notices](THIRD_PARTY_NOTICES.md) | the libraries duxt is built from, and the font of its logo and figures, with their licenses |

For working on the code, see [CONTRIBUTING](../.github/CONTRIBUTING.md).

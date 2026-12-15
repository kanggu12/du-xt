# du-xt

**Disk usage for a disk that is filling up.**

du-xt (du, extended) shows what is in a folder, the largest first, and works in place of du in scripts. It also shows
which files are growing right now and which program writes them, and which folders grew in the last days, without an
earlier scan, or since a scan it saved. When part of a disk cannot be read, it says so and gives the size as "at least".

The command is `duxt`. In a terminal, `duxt` alone opens a screen on the folder it is in:

<picture>
  <source media="(prefers-color-scheme: dark)" srcset="docs/assets/screen-dark.png">
  <img alt="The duxt screen on a made-up server's /srv. The header says 18.0G is free, the disk fills at 2.0M a second, and it is full in 2 hours. On the left, the folders by size with what each made in the last day: backup has 148G, 41.0G of it new. Under them, where the new files are: backup/daily/2026-12-14/db, git/lfs/incoming, tmp and www/uploads/2026-12. On the right, backup: its space, its growth over the last hour, day, week, month and year, each bar against its 148G now, and the four folders in it." src="docs/assets/screen-light.png">
</picture>

Or with a folder, a table:

```
$ duxt /srv
 DISK  LENGTH   ITEMS                         NAME
 182G    181G  92,228                         /srv
 120G    119G   1,204  ███████████░░░░░  66%  backup/
44.1G   43.9G  91,022  ████░░░░░░░░░░░░  24%  git/
18.0G   18.0G       1  ██░░░░░░░░░░░░░░  10%  old.img
```

## Status

In development, with no release yet. Measuring folders, what grows now, what grew lately, saving a scan to compare with
later, totals by owner, and a screen to browse them work on Linux.

## Build and use

Go (the version in `go.mod`), on Linux:

```sh
make build                            # dist/duxt
dist/duxt                             # the screen, on the folder you are in
dist/duxt browse /                    # the screen, on the root disk
dist/duxt -x /                        # the root disk, without other disks mounted in it
dist/duxt -sh /srv/*                  # as du -sh
dist/duxt now /srv                    # what grows right now, and which program writes it
dist/duxt grew --since 7d /srv        # what was made or written in the last 7 days
dist/duxt save /srv                   # keep the size of every folder
dist/duxt diff --since 7d /srv        # what changed since the scan saved a week ago
dist/duxt by owner /home              # what each user has
dist/duxt doctor /srv                 # what duxt can see there, and how fast the filesystem answers
dist/duxt check --max=500G /srv       # exit code 3 when it is over the limit
dist/duxt --json /srv                 # every folder, for a program; also --csv and --prom
```

The sizes are the same as GNU du's to the byte, and `make compare` checks that on folders that disk usage tools have
measured wrong. [Where it differs](docs/usage.md#where-it-differs-from-du) is on purpose.

## Documentation

| Guide | What it covers |
|:---|:---|
| [Usage](docs/usage.md) | the screen, the table, what grows now and what grew, saved scans, owners, what duxt can see, du's options, exit codes, JSON, CSV and Prometheus |
| [Internals](docs/internals.md) | the layers, what each size means, how a scan works, the screen, the tests |

## Contributing

[CONTRIBUTING.md](.github/CONTRIBUTING.md) has how to build, test and change it. Security problems go as
[SECURITY.md](.github/SECURITY.md) says; [CHANGELOG.md](CHANGELOG.md) lists what changed.

## License

MIT ([LICENSE](LICENSE)).

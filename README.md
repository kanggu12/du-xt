# du-xt

**Disk usage for a disk that is filling up.**

du-xt (du, extended) will show which files are growing right now and which program writes them, and which folders grew
in the last days. It needs no earlier scan for either. When part of a disk cannot be read, it says so and gives the size
as "at least".

The command is `duxt`.

## Status

In development, with nothing to install yet. The tests that compare duxt with GNU du are written; the scan is next.

## Build and test

Go (the version in `go.mod`), GNU du and shellcheck, on Linux:

```sh
make check     # gofmt, vet, staticcheck, shellcheck and the tests
make compare   # duxt compared with GNU du; fails until the scan is written
```

## Documentation

| Guide | What it covers |
|:---|:---|
| [Internals](docs/internals.md) | the layers, what each size means, exit codes, the JSON output, the tests |

## Contributing

[CONTRIBUTING.md](.github/CONTRIBUTING.md) has how to build, test and change it. Security problems go as
[SECURITY.md](.github/SECURITY.md) says; [CHANGELOG.md](CHANGELOG.md) lists what changed.

## License

MIT ([LICENSE](LICENSE)).

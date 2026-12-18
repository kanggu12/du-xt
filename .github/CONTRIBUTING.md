# Contributing to du-xt

- [Build and test](#build-and-test)
- [Make a change](#make-a-change)
- [Release](#release)
- [Style](#style)
- [Report a problem](#report-a-problem)

## Build and test

You need Go (the version in `go.mod`; `go` fetches it if yours is older), shellcheck, a C compiler for the race
detector, GNU du, and Docker for `make throwaway` and `make demo`, on Linux.

```sh
git clone https://github.com/kanggu12/du-xt && cd du-xt
make check     # gofmt, go mod tidy, go vet, staticcheck, shellcheck, go test -race
make compare   # compare dist/duxt with GNU du and the reference
make fuzz      # every fuzz target, 30s each; a failing input lands in testdata/fuzz
make demo      # build the demo image from this work tree and open it in this terminal
```

The tests of `duxt delete` delete files, and a fault in what they test could delete any file they can reach. So
`make check` leaves them out, and they refuse to run outside of a container:

```sh
make throwaway   # needs Docker: a copy of the sources in a container that is gone after
```

Do not run a changed `duxt delete` on your own machine either, not even on a folder made for it:
`scripts/throwaway.sh bash -c 'go build -o /tmp/duxt ./cmd/duxt && ...'` runs any command the same way.

[Internals](../docs/internals.md) has the layers, what each size means and how the comparison works.

## Make a change

A change to how something is measured needs a case that fails without it.

- **A folder that is measured wrong** goes into `cases` in `test/compare/cases_test.go`, as a function that builds it
  and the options to measure it with. This runs one alone, measured by duxt too:

  ```sh
  make build && DUXT=$PWD/dist/duxt go test ./test/compare -run '(Agrees|Catches).*/a_sparse_file'
  ```

- **A new way of measuring wrong** goes into `reference.Faults` and `faults`, and into the `catches` of a case. The
  tests then check that the case notices it.
- **A new reason for a size that is not exact** goes into `ledger.Reason` with its name. The name is part of the JSON
  output and does not change after a release.
- **A new option or command** goes into [Commands](../docs/commands.md) as well, under its command or under "Options of
  every scan", and an option of `duxt browse` into [The screen](../docs/screen.md). A test looks for each of them there.
- **Words on the screen or in a table** go into `internal/front/i18n`, in English and in Korean.

Links between the pages of the docs, and the light and the dark version of each picture, are checked by
`internal/docs_test.go`.

## Release

A release is a `## [X.Y.Z] - date` section in `CHANGELOG.md` that opens with a sentence on what the release is, its
link at the bottom, `make badges` (the badges, and the release in the install commands of the docs), `make notices` when
the dependencies changed, a commit, and an annotated `vX.Y.Z` tag on it once CI is green. The section is the release's
notes: `.github/workflows/release.yml` refuses a tag without one, and `internal/changelog_test.go` checks the file's
shape. `make snapshot` builds the release's files in `dist/` as the release workflow does. Versions follow
[semantic versioning](https://semver.org/).

The workflow runs all of CI. Then goreleaser builds the files of the release: `du-xt-X.Y.Z-linux-x64.tar.gz` and
`-linux-arm64.tar.gz`, `du-xt-X.Y.Z-linux-installer.sh`, which installs that release, and `du-xt-X.Y.Z-checksums.txt`.
Each file the checksums list gets build provenance. The demo image then goes to `ghcr.io/kanggu12/du-xt-demo`, for x64
and arm64, as `X.Y.Z` and, unless the release is a pre-release, as `latest`. Last, `.github/workflows/installers.yml`
installs the published release and pulls the image as people do.

### A coreutils release

The weekly canary (`.github/workflows/canary.yml`) runs the comparison, with every case, against the GNU du of Debian
sid, Fedora Rawhide and Arch Linux, so a coreutils release that changes what du writes usually shows up there first. It
can also be started by hand from the Actions tab. A failure there blocks nothing: it says what to look at, and the fix
goes out as any other.

## Style

- Comment nearly every step, saying why it is there.
- Names of tests and cases are sentences about the behavior.
- Commits: a short subject in the imperative ("Count a linked file once"), then what was wrong, what changed and how it
  was checked.

By contributing you agree that your contribution is licensed under the [MIT License](../LICENSE), and to follow the
[code of conduct](CODE_OF_CONDUCT.md).

## Report a problem

- **A wrong number:** open an [issue](https://github.com/kanggu12/du-xt/issues/new/choose) with the command, its output,
  what `du` says for the same folder, and what `duxt doctor folder` says.
- **A security problem:** report it privately, as [SECURITY.md](SECURITY.md) says.

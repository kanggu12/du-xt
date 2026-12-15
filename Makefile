# Everyday tasks. CI runs `make check`.

STATICCHECK := honnef.co/go/tools/cmd/staticcheck@v0.8.2
GOVULNCHECK := golang.org/x/vuln/cmd/govulncheck@v1.9.0

# The project's own packages, without the ones in ignored folders.
PKGS := ./cmd/... ./internal/... ./test/...

.PHONY: build check fmt vet lint test compare vuln fuzz notices badges snapshot clean

## build: the binary, in dist/
build:
	CGO_ENABLED=0 go build -trimpath -o dist/duxt ./cmd/duxt

## check: everything CI checks
check: fmt vet lint test

fmt:
	@out=$$(gofmt -l cmd internal test); if [ -n "$$out" ]; then echo "not gofmt'ed:"; echo "$$out"; exit 1; fi

# macOS and Windows too, so that code for Linux only has to say so in its file
# name or a build tag.
vet:
	go vet $(PKGS)
	GOOS=darwin go vet $(PKGS)
	GOOS=windows go vet $(PKGS)
	# A 32-bit machine has no release, but go install builds there too.
	GOARCH=386 go vet $(PKGS)

lint:
	go run $(STATICCHECK) $(PKGS)
	shellcheck scripts/*.sh

test:
	go test -race -count=1 $(PKGS)

## compare: duxt with GNU du and the reference, on folders that tools have measured wrong
compare: build
	DUXT=$(CURDIR)/dist/duxt go test -count=1 -run Duxt ./test/compare

## vuln: known vulnerabilities in the code paths the program reaches
vuln:
	go run $(GOVULNCHECK) $(PKGS)

## fuzz: every fuzz target for FUZZTIME each (default 30s); failures land in testdata/fuzz
FUZZTIME ?= 30s
fuzz:
	@sh scripts/fuzz.sh $(FUZZTIME)

## notices: docs/THIRD_PARTY_NOTICES.md from what the binary is built from
notices:
	sh scripts/third-party-notices.sh

## badges: the README's badges in docs/assets/badges, and the newest release in its install command
badges:
	sh scripts/badges.sh

## snapshot: a local release build in dist/, as the release workflow makes it
snapshot:
	go run github.com/goreleaser/goreleaser/v2@v2.19.0 release --snapshot --clean --config .github/goreleaser.yaml

clean:
	rm -rf dist build

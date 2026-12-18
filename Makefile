# Everyday tasks. CI runs `make check`.

STATICCHECK := honnef.co/go/tools/cmd/staticcheck@v0.8.2
GOVULNCHECK := golang.org/x/vuln/cmd/govulncheck@v1.9.0

# The project's own packages, without the ones in ignored folders.
PKGS := ./cmd/... ./internal/... ./test/...

.PHONY: build check fmt tidy vet lint test throwaway compare vuln fuzz notices badges snapshot demo clean

## build: the binary, in dist/
build:
	CGO_ENABLED=0 go build -trimpath -o dist/duxt ./cmd/duxt

## check: the checks CI runs first; it then runs compare, fuzz and vuln
check: fmt tidy vet lint test

fmt:
	@out=$$(gofmt -l cmd internal test); if [ -n "$$out" ]; then echo "not gofmt'ed:"; echo "$$out"; exit 1; fi

# go.mod and go.sum name what the code uses, and nothing is changed here.
tidy:
	go mod tidy -diff

# macOS and Windows too, so that code for Linux only has to say so in its file
# name or a build tag.
vet:
	go vet $(PKGS)
	go vet -tags throwaway $(PKGS)
	GOOS=darwin go vet $(PKGS)
	GOOS=windows go vet $(PKGS)
	# A 32-bit machine has no release, but go install builds there too.
	GOARCH=386 go vet $(PKGS)

lint:
	go run $(STATICCHECK) $(PKGS)
	go run $(STATICCHECK) -tags throwaway $(PKGS)
	shellcheck scripts/*.sh

test:
	go test -race -count=1 $(PKGS)

## throwaway: the tests that delete files, on a copy in a container that is gone after. `make test` leaves them out
throwaway:
	sh scripts/throwaway.sh --mounts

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

## badges: the README's badges in docs/assets/badges, and the newest release in the docs' install commands
badges:
	sh scripts/badges.sh

## snapshot: a local release build in dist/, as the release workflow makes it
# goreleaser needs a newer Go than duxt. Run with go run, it would pass that Go
# on to the build of duxt, so it is installed on its own first and duxt is
# built with the Go this repository asks for, as in CI.
snapshot:
	GOBIN=$(CURDIR)/build/tools go install github.com/goreleaser/goreleaser/v2@v2.19.0
	build/tools/goreleaser release --snapshot --clean --config .github/goreleaser.yaml

## demo: the demo image from this work tree, opened in this terminal (needs Docker)
demo:
	docker build -f docker/demo.Dockerfile -t du-xt-demo .
	docker run --rm -it du-xt-demo

clean:
	rm -rf dist build

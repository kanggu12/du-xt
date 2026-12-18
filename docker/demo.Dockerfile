# The demo image: duxt's screen on a made-up server's /srv, in any terminal with
# Docker, before anything is installed. Every key can be tried, deleting as
# well, and nothing real is read or deleted:
#
#   docker run --rm -it ghcr.io/kanggu12/du-xt-demo
#   docker run --rm -it -e DUXT_LANG=ko ghcr.io/kanggu12/du-xt-demo
#
# Built from the repository root by .github/workflows/release.yml for every
# release, for linux/amd64 and linux/arm64; `make demo` builds and opens it
# from a working tree. The program is the one the release archives carry.
ARG GO_VERSION=1.26
# What `duxt version` reports inside the image; the release workflow passes the
# tag. A local build leaves them empty and the program says what Go knows.
ARG VERSION=
ARG COMMIT=
ARG DATE=

# The build runs on the builder's own platform and cross-compiles for the
# image's, so no emulation is needed for arm64.
FROM --platform=$BUILDPLATFORM golang:${GO_VERSION}-bookworm AS build
WORKDIR /src
# The modules first, so a change to the code reuses their layer.
COPY go.mod go.sum ./
RUN go mod download
COPY . .
ARG TARGETARCH
ARG VERSION
ARG COMMIT
ARG DATE
# Static, as in the release archives: the image needs no C library.
RUN v=github.com/kanggu12/du-xt/internal/version; \
    CGO_ENABLED=0 GOOS=linux GOARCH=$TARGETARCH go build -trimpath \
      -ldflags "-s -w -X $v.Version=$VERSION -X $v.Commit=$COMMIT -X $v.Date=$DATE" \
      -o /out/duxt ./cmd/duxt

# Nothing but the program and the licenses that cover it.
FROM scratch
COPY --from=build /out/duxt /usr/local/bin/duxt
COPY LICENSE /usr/share/licenses/du-xt/LICENSE
COPY docs/THIRD_PARTY_NOTICES.md /usr/share/licenses/du-xt/THIRD_PARTY_NOTICES.md
# A terminal with colors, UTF-8 for the screen's bars and lines, and a home for
# the folder of saved scans; the demo writes none.
ENV TERM=xterm-256color LANG=C.UTF-8 HOME=/home/demo
# Any user will do: the demo reads nothing of the system.
USER 65532:65532
ENTRYPOINT ["/usr/local/bin/duxt"]
# Bare, the image opens the demo; given a command (version, --help), it runs
# that instead.
CMD ["browse", "--demo"]

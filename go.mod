module github.com/kanggu12/du-xt

go 1.26.0

// The newest patch when this was written: it carries the standard library's
// security fixes, so an older Go fetches it before building. CI and the
// release build take the newest 1.26 patch whatever this says.
toolchain go1.26.12

require (
	github.com/spf13/cobra v1.10.2
	golang.org/x/sys v0.50.0
)

require (
	github.com/inconshreveable/mousetrap v1.1.0 // indirect
	github.com/spf13/pflag v1.0.9 // indirect
)

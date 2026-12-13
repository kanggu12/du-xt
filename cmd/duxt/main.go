// Command duxt shows what fills a disk: where the bytes are, what is growing
// right now, and what grew lately.
package main

import (
	"os"

	"github.com/kanggu12/du-xt/internal/front/cli"
)

func main() { os.Exit(cli.Execute()) }

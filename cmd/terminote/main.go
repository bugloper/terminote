// Command terminote is a local-first terminal app for projects and notes.
package main

import (
	"context"
	"fmt"
	"os"
	_ "time/tzdata" // named time zones also work where the OS ships none

	"github.com/bugloper/terminote/internal/cli"
)

// version is set at build time with -ldflags "-X main.version=...".
var version = "dev"

func main() {
	if err := cli.New(version).ExecuteContext(context.Background()); err != nil {
		fmt.Fprintln(os.Stderr, "Error:", err)
		os.Exit(1)
	}
}

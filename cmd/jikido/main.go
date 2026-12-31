// jikido organizes Claude Code sessions into nested groups.
package main

import (
	"os"
	"runtime"
	"time"

	"github.com/phansen314/jikido/internal/cli"
	"github.com/phansen314/jikido/internal/clock"
)

func main() {
	app := &cli.App{
		Env:            os.Environ(),
		GOOS:           runtime.GOOS,
		Clock:          clock.System{},
		Stdout:         os.Stdout,
		SesshinTimeout: 10 * time.Second,
	}
	os.Exit(app.Run(os.Args[1:]))
}

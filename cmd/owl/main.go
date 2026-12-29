// Command owl controls WiZ smart lights over the local network.
package main

import (
	"context"
	"fmt"
	"os"
	"os/signal"
	"syscall"

	"github.com/rottencandy/openwizlight-cli/internal/cli"
	"github.com/rottencandy/openwizlight-cli/internal/store"
	"github.com/rottencandy/openwizlight-cli/internal/wiz"
)

// version is set at build time by the flake.
var version = "dev"

func main() {
	files, err := store.Default()
	if err != nil {
		fmt.Fprintln(os.Stderr, "owl:", err)
		os.Exit(1)
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	app := cli.App{
		Stdin:     os.Stdin,
		Stdout:    os.Stdout,
		Stderr:    os.Stderr,
		Store:     files,
		NewClient: wiz.NewClient,
		Version:   version,
	}
	code := app.Run(ctx, os.Args[1:])
	stop()
	os.Exit(code)
}

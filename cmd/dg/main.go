package main

import (
	"context"
	"fmt"
	"os"
	"os/signal"

	"github.com/7Lavero/darkguardian/internal/cli"
)

func main() {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt)
	defer stop()
	app := &cli.App{}
	if err := cli.NewRootCmd(app).ExecuteContext(ctx); err != nil {
		fmt.Fprintln(os.Stderr, "dg:", err)
		os.Exit(2)
	}
	os.Exit(app.ExitCode)
}

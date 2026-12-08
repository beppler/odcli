package main

import (
	"context"
	"fmt"
	"os"
	"os/signal"
	"syscall"

	"go.beppler.dev.br/odcli/internal/cmd"
)

func main() {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	if err := cmd.Execute(ctx); err != nil {
		fmt.Fprintln(os.Stderr, "odcli:", err)
		os.Exit(1)
	}
}

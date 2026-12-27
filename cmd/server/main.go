package main

import (
	"log/slog"
	"os"

	"mfncanvas/internal/bootstrap"
	"mfncanvas/internal/platform/config"
	"mfncanvas/internal/platform/kernel"
)

func main() {
	if err := config.Load(); err != nil {
		slog.Error("server config load failed", "err", err)
		os.Exit(1)
	}
	if err := bootstrap.Run(kernel.RootContext()); err != nil {
		slog.Error("server run failed", "err", err)
		os.Exit(1)
	}
}

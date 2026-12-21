package main

import (
	"log"

	"mfncanvas/internal/bootstrap"
	"mfncanvas/internal/platform/config"
	"mfncanvas/internal/platform/kernel"
)

func main() {
	if err := config.Load(); err != nil {
		log.Fatal(err)
	}
	if err := bootstrap.Run(kernel.RootContext()); err != nil {
		log.Fatal(err)
	}
}

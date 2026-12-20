package main

import (
	"context"
	"log"
	"net/mail"
	"os"

	"github.com/urfave/cli/v3"
)

func main() {
	app := &cli.Command{
		Name:        "ilo-fan-webui",
		Usage:       "A small web app for ILO4 fan control.",
		Description: "",
		Authors: []any{
			mail.Address{Name: "Shane Clark", Address: "sclark.dev.d@proton.me"},
		},
		Action: run,
	}

	if err := app.Run(context.Background(), os.Args); err != nil {
		log.Fatalf("Failed to start application: %v", err)
	}
}

// SPDX-FileCopyrightText: 2026 Shane Clark
// SPDX-License-Identifier: AGPL-3.0-or-later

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
		Commands: []*cli.Command{
			{
				Name:   "healthcheck",
				Usage:  "Checks whether the local web server responds.",
				Action: healthcheck,
			},
		},
	}

	if err := app.Run(context.Background(), os.Args); err != nil {
		log.Fatalf("Error: %v", err)
	}
}

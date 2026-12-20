// SPDX-FileCopyrightText: 2026 Shane Clark
// SPDX-License-Identifier: AGPL-3.0-or-later

package main

import (
	"context"
	"errors"
	"fmt"
	"log"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/urfave/cli/v3"

	"ilo-fan-webui/internal/config"
	"ilo-fan-webui/internal/fans"
	"ilo-fan-webui/internal/ilo"
	"ilo-fan-webui/internal/presets"
)

func run(ctx context.Context, _ *cli.Command) error {
	cfg, err := config.Load()
	if err != nil {
		return fmt.Errorf("load config: %w", err)
	}

	redfish := ilo.NewRedfishClient(cfg.Host, cfg.Username, cfg.Password, cfg.InsecureTLS)
	sshClient := ilo.NewSSHClient(cfg.Host, cfg.Username, cfg.Password)
	fanService := fans.NewService(redfish, sshClient, fans.Options{MinSpeed: cfg.MinFanSpeed})
	store := presets.NewStore(cfg.PresetsFile)

	handler, err := routes(cfg, fanService, store)
	if err != nil {
		return fmt.Errorf("build routes: %w", err)
	}

	httpServer := &http.Server{
		Addr:              cfg.ListenAddr,
		Handler:           handler,
		ReadHeaderTimeout: 10 * time.Second,
		ReadTimeout:       15 * time.Second,
		IdleTimeout:       60 * time.Second,
	}

	ctx, stop := signal.NotifyContext(ctx, os.Interrupt, syscall.SIGTERM)
	defer stop()

	errCh := make(chan error, 1)
	go func() {
		log.Printf("listening on %s", cfg.ListenAddr)
		errCh <- httpServer.ListenAndServe()
	}()

	select {
	case err := <-errCh:
		if errors.Is(err, http.ErrServerClosed) {
			return nil
		}
		return fmt.Errorf("serve HTTP: %w", err)
	case <-ctx.Done():
	}

	shutdownCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	if err := httpServer.Shutdown(shutdownCtx); err != nil {
		return fmt.Errorf("shutdown HTTP server: %w", err)
	}
	return nil
}

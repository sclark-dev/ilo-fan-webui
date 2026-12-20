// SPDX-FileCopyrightText: 2026 Shane Clark
// SPDX-License-Identifier: AGPL-3.0-or-later

// Package config loads runtime settings from environment variables.
package config

import (
	"errors"
	"fmt"
	"os"
	"strconv"
	"strings"
)

// Defaults used when optional environment variables are unset.
const (
	DefaultMinFanSpeed = 10
	DefaultListenAddr  = ":8080"
	DefaultPresetsFile = "presets.json"
)

// Config holds the settings needed by the application.
type Config struct {
	Host              string
	Username          string
	Password          string
	MinFanSpeed       int
	ListenAddr        string
	PresetsFile       string
	InsecureTLS       bool
	BasicAuthUser     string
	BasicAuthPassword string
}

// Load reads configuration from the process environment.
func Load() (Config, error) {
	return LoadFrom(os.Getenv)
}

// LoadFrom reads configuration using the given environment lookup function.
func LoadFrom(lookup func(string) string) (Config, error) {
	cfg := Config{
		Host:        strings.TrimSpace(lookup("ILO_HOST")),
		Username:    lookup("ILO_USERNAME"),
		Password:    lookup("ILO_PASSWORD"),
		MinFanSpeed: DefaultMinFanSpeed,
		ListenAddr:  DefaultListenAddr,
		PresetsFile: DefaultPresetsFile,
		InsecureTLS: true,
	}

	var missing []string
	if cfg.Host == "" {
		missing = append(missing, "ILO_HOST")
	}
	if cfg.Username == "" {
		missing = append(missing, "ILO_USERNAME")
	}
	if cfg.Password == "" {
		missing = append(missing, "ILO_PASSWORD")
	}
	if len(missing) > 0 {
		return Config{}, fmt.Errorf("missing required environment variables: %s", strings.Join(missing, ", "))
	}

	if raw := strings.TrimSpace(lookup("MINIMUM_FAN_SPEED")); raw != "" {
		speed, err := strconv.Atoi(raw)
		if err != nil {
			return Config{}, fmt.Errorf("MINIMUM_FAN_SPEED must be an integer: %w", err)
		}
		if speed < 0 || speed > 100 {
			return Config{}, errors.New("MINIMUM_FAN_SPEED must be between 0 and 100")
		}
		cfg.MinFanSpeed = speed
	}

	if raw := strings.TrimSpace(lookup("LISTEN_ADDR")); raw != "" {
		cfg.ListenAddr = raw
	}
	if raw := strings.TrimSpace(lookup("PRESETS_FILE")); raw != "" {
		cfg.PresetsFile = raw
	}
	if raw := strings.TrimSpace(lookup("ILO_INSECURE_TLS")); raw != "" {
		insecure, err := strconv.ParseBool(raw)
		if err != nil {
			return Config{}, fmt.Errorf("ILO_INSECURE_TLS must be a boolean: %w", err)
		}
		cfg.InsecureTLS = insecure
	}

	cfg.BasicAuthUser = lookup("BASIC_AUTH_USER")
	cfg.BasicAuthPassword = lookup("BASIC_AUTH_PASSWORD")
	if (cfg.BasicAuthUser == "") != (cfg.BasicAuthPassword == "") {
		return Config{}, errors.New("BASIC_AUTH_USER and BASIC_AUTH_PASSWORD must be set together")
	}

	return cfg, nil
}

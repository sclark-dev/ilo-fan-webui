// SPDX-FileCopyrightText: 2026 Shane Clark
// SPDX-License-Identifier: AGPL-3.0-or-later

package config

import (
	"strings"
	"testing"
)

func env(values map[string]string) func(string) string {
	return func(key string) string {
		return values[key]
	}
}

func TestLoadFromDefaults(t *testing.T) {
	cfg, err := LoadFrom(env(map[string]string{
		"ILO_HOST":     "192.168.1.69",
		"ILO_USERNAME": "Administrator",
		"ILO_PASSWORD": "secret",
	}))
	if err != nil {
		t.Fatalf("LoadFrom() error = %v", err)
	}

	if cfg.Host != "192.168.1.69" {
		t.Errorf("Host = %q, want %q", cfg.Host, "192.168.1.69")
	}
	if cfg.Username != "Administrator" || cfg.Password != "secret" {
		t.Errorf("credentials = %q/%q, want Administrator/secret", cfg.Username, cfg.Password)
	}
	if cfg.MinFanSpeed != DefaultMinFanSpeed {
		t.Errorf("MinFanSpeed = %d, want %d", cfg.MinFanSpeed, DefaultMinFanSpeed)
	}
	if cfg.ListenAddr != DefaultListenAddr {
		t.Errorf("ListenAddr = %q, want %q", cfg.ListenAddr, DefaultListenAddr)
	}
	if cfg.PresetsFile != DefaultPresetsFile {
		t.Errorf("PresetsFile = %q, want %q", cfg.PresetsFile, DefaultPresetsFile)
	}
	if !cfg.InsecureTLS {
		t.Error("InsecureTLS = false, want true")
	}
	if cfg.BasicAuthUser != "" || cfg.BasicAuthPassword != "" {
		t.Error("basic auth should be empty by default")
	}
}

func TestLoadFromCustomValues(t *testing.T) {
	cfg, err := LoadFrom(env(map[string]string{
		"ILO_HOST":            " ilo.example.com ",
		"ILO_USERNAME":        "user",
		"ILO_PASSWORD":        "pass",
		"MINIMUM_FAN_SPEED":   "25",
		"LISTEN_ADDR":         "127.0.0.1:9000",
		"PRESETS_FILE":        "/data/custom.json",
		"ILO_INSECURE_TLS":    "false",
		"BASIC_AUTH_USER":     "admin",
		"BASIC_AUTH_PASSWORD": "hunter2",
	}))
	if err != nil {
		t.Fatalf("LoadFrom() error = %v", err)
	}

	if cfg.Host != "ilo.example.com" {
		t.Errorf("Host = %q, want trimmed host", cfg.Host)
	}
	if cfg.MinFanSpeed != 25 {
		t.Errorf("MinFanSpeed = %d, want 25", cfg.MinFanSpeed)
	}
	if cfg.ListenAddr != "127.0.0.1:9000" {
		t.Errorf("ListenAddr = %q, want 127.0.0.1:9000", cfg.ListenAddr)
	}
	if cfg.PresetsFile != "/data/custom.json" {
		t.Errorf("PresetsFile = %q, want /data/custom.json", cfg.PresetsFile)
	}
	if cfg.InsecureTLS {
		t.Error("InsecureTLS = true, want false")
	}
	if cfg.BasicAuthUser != "admin" || cfg.BasicAuthPassword != "hunter2" {
		t.Errorf("basic auth = %q/%q, want admin/hunter2", cfg.BasicAuthUser, cfg.BasicAuthPassword)
	}
}

func TestLoadFromErrors(t *testing.T) {
	tests := []struct {
		name    string
		values  map[string]string
		wantErr string
	}{
		{
			name:    "missing all required",
			values:  map[string]string{},
			wantErr: "ILO_HOST, ILO_USERNAME, ILO_PASSWORD",
		},
		{
			name: "missing host",
			values: map[string]string{
				"ILO_USERNAME": "u",
				"ILO_PASSWORD": "p",
			},
			wantErr: "ILO_HOST",
		},
		{
			name: "missing password",
			values: map[string]string{
				"ILO_HOST":     "h",
				"ILO_USERNAME": "u",
			},
			wantErr: "ILO_PASSWORD",
		},
		{
			name: "invalid minimum speed text",
			values: map[string]string{
				"ILO_HOST":          "h",
				"ILO_USERNAME":      "u",
				"ILO_PASSWORD":      "p",
				"MINIMUM_FAN_SPEED": "abc",
			},
			wantErr: "integer",
		},
		{
			name: "minimum speed below zero",
			values: map[string]string{
				"ILO_HOST":          "h",
				"ILO_USERNAME":      "u",
				"ILO_PASSWORD":      "p",
				"MINIMUM_FAN_SPEED": "-1",
			},
			wantErr: "between 0 and 100",
		},
		{
			name: "minimum speed above 100",
			values: map[string]string{
				"ILO_HOST":          "h",
				"ILO_USERNAME":      "u",
				"ILO_PASSWORD":      "p",
				"MINIMUM_FAN_SPEED": "101",
			},
			wantErr: "between 0 and 100",
		},
		{
			name: "invalid insecure tls",
			values: map[string]string{
				"ILO_HOST":         "h",
				"ILO_USERNAME":     "u",
				"ILO_PASSWORD":     "p",
				"ILO_INSECURE_TLS": "sometimes",
			},
			wantErr: "boolean",
		},
		{
			name: "basic auth user without password",
			values: map[string]string{
				"ILO_HOST":        "h",
				"ILO_USERNAME":    "u",
				"ILO_PASSWORD":    "p",
				"BASIC_AUTH_USER": "admin",
			},
			wantErr: "BASIC_AUTH_PASSWORD",
		},
		{
			name: "basic auth password without user",
			values: map[string]string{
				"ILO_HOST":            "h",
				"ILO_USERNAME":        "u",
				"ILO_PASSWORD":        "p",
				"BASIC_AUTH_PASSWORD": "secret",
			},
			wantErr: "BASIC_AUTH_USER",
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			_, err := LoadFrom(env(tc.values))
			if err == nil {
				t.Fatal("LoadFrom() error = nil, want error")
			}
			if !strings.Contains(err.Error(), tc.wantErr) {
				t.Errorf("error = %q, want it to contain %q", err, tc.wantErr)
			}
		})
	}
}

// SPDX-FileCopyrightText: 2026 Shane Clark
// SPDX-License-Identifier: AGPL-3.0-or-later

package main

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestHealthcheckURL(t *testing.T) {
	tests := []struct {
		name    string
		values  map[string]string
		want    string
		wantErr bool
	}{
		{
			name:   "default listen address",
			values: map[string]string{},
			want:   "http://127.0.0.1:8080/healthz",
		},
		{
			name:   "empty host",
			values: map[string]string{"LISTEN_ADDR": ":9000"},
			want:   "http://127.0.0.1:9000/healthz",
		},
		{
			name:   "unspecified ipv4 host",
			values: map[string]string{"LISTEN_ADDR": "0.0.0.0:9000"},
			want:   "http://127.0.0.1:9000/healthz",
		},
		{
			name:   "unspecified ipv6 host",
			values: map[string]string{"LISTEN_ADDR": "[::]:9000"},
			want:   "http://127.0.0.1:9000/healthz",
		},
		{
			name:   "specific host",
			values: map[string]string{"LISTEN_ADDR": "127.0.0.2:7000"},
			want:   "http://127.0.0.2:7000/healthz",
		},
		{
			name:   "explicit url overrides listen address",
			values: map[string]string{"LISTEN_ADDR": ":9000", "HEALTHCHECK_URL": "http://example.test/healthz"},
			want:   "http://example.test/healthz",
		},
		{
			name:    "invalid listen address",
			values:  map[string]string{"LISTEN_ADDR": "8080"},
			wantErr: true,
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			got, err := healthcheckURL(func(key string) string {
				return tc.values[key]
			})
			if (err != nil) != tc.wantErr {
				t.Fatalf("healthcheckURL() error = %v, wantErr %v", err, tc.wantErr)
			}
			if !tc.wantErr && got != tc.want {
				t.Errorf("healthcheckURL() = %q, want %q", got, tc.want)
			}
		})
	}
}

func TestCheckHealth(t *testing.T) {
	var status int
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/healthz" {
			t.Errorf("path = %s, want /healthz", r.URL.Path)
		}
		w.WriteHeader(status)
	}))
	defer server.Close()

	status = http.StatusOK
	if err := checkHealth(context.Background(), server.URL+"/healthz"); err != nil {
		t.Errorf("checkHealth() error = %v, want nil", err)
	}

	status = http.StatusServiceUnavailable
	if err := checkHealth(context.Background(), server.URL+"/healthz"); err == nil || !strings.Contains(err.Error(), "503") {
		t.Errorf("checkHealth() error = %v, want status error", err)
	}

	server.Close()
	if err := checkHealth(context.Background(), server.URL+"/healthz"); err == nil {
		t.Error("checkHealth() on closed server error = nil, want error")
	}
}

func TestHealthcheckActionUsesEnvURL(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
	}))
	defer server.Close()
	t.Setenv("HEALTHCHECK_URL", server.URL+"/healthz")

	if err := healthcheck(context.Background(), nil); err != nil {
		t.Errorf("healthcheck() error = %v, want nil", err)
	}
}

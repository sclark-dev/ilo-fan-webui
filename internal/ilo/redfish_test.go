// SPDX-FileCopyrightText: 2026 Shane Clark
// SPDX-License-Identifier: AGPL-3.0-or-later

package ilo

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestRedfishClientFans(t *testing.T) {
	server := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet {
			t.Errorf("method = %s, want GET", r.Method)
		}
		if r.URL.Path != thermalPath {
			t.Errorf("path = %s, want %s", r.URL.Path, thermalPath)
		}
		user, pass, ok := r.BasicAuth()
		if !ok || user != "admin" || pass != "secret" {
			t.Errorf("basic auth = %q/%q (ok=%v), want admin/secret", user, pass, ok)
		}
		w.Header().Set("Content-Type", "application/json")
		w.Write([]byte(`{"Fans":[
			{"FanName":"Fan 1","CurrentReading":35},
			{"FanName":"Fan 2","CurrentReading":42.0},
			{"FanName":"Fan 3","CurrentReading":0}
		]}`))
	}))
	defer server.Close()

	client := NewRedfishClient(server.URL, "admin", "secret", true)
	fans, err := client.Fans(context.Background())
	if err != nil {
		t.Fatalf("Fans() error = %v", err)
	}

	if len(fans) != 3 {
		t.Fatalf("len(fans) = %d, want 3", len(fans))
	}
	want := []Fan{
		{Name: "Fan 1", Reading: 35},
		{Name: "Fan 2", Reading: 42},
		{Name: "Fan 3", Reading: 0},
	}
	for i := range want {
		if fans[i] != want[i] {
			t.Errorf("fans[%d] = %+v, want %+v", i, fans[i], want[i])
		}
	}

	m := fans.Map()
	if m["Fan 2"] != 42 || len(m) != 3 {
		t.Errorf("Map() = %v, want Fan 2=42 and 3 entries", m)
	}
	idx, ok := fans.Index("Fan 3")
	if !ok || idx != 2 {
		t.Errorf("Index(Fan 3) = %d, %v; want 2, true", idx, ok)
	}
	if _, ok := fans.Index("missing"); ok {
		t.Error("Index(missing) found a fan, want not found")
	}
}

func TestRedfishClientErrors(t *testing.T) {
	tests := []struct {
		name    string
		handler http.HandlerFunc
		wantErr string
	}{
		{
			name: "non-2xx status",
			handler: func(w http.ResponseWriter, r *http.Request) {
				http.Error(w, "denied", http.StatusUnauthorized)
			},
			wantErr: "unexpected status",
		},
		{
			name: "invalid json",
			handler: func(w http.ResponseWriter, r *http.Request) {
				w.Write([]byte(`{"Fans":`))
			},
			wantErr: "decode thermal data",
		},
		{
			name: "reading wrong type",
			handler: func(w http.ResponseWriter, r *http.Request) {
				w.Write([]byte(`{"Fans":[{"FanName":"Fan 1","CurrentReading":"bad"}]}`))
			},
			wantErr: "decode thermal data",
		},
		{
			name: "response too large",
			handler: func(w http.ResponseWriter, r *http.Request) {
				w.Write([]byte(`{"Fans":[]}` + strings.Repeat(" ", maxResponseBytes)))
			},
			wantErr: "response too large",
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			server := httptest.NewTLSServer(tc.handler)
			defer server.Close()

			client := NewRedfishClient(server.URL, "admin", "secret", true)
			_, err := client.Fans(context.Background())
			if err == nil {
				t.Fatal("Fans() error = nil, want error")
			}
			if !strings.Contains(err.Error(), tc.wantErr) {
				t.Errorf("error = %q, want it to contain %q", err, tc.wantErr)
			}
		})
	}
}

func TestRedfishClientRejectsUntrustedCertificate(t *testing.T) {
	server := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Write([]byte(`{"Fans":[]}`))
	}))
	defer server.Close()

	client := NewRedfishClient(server.URL, "admin", "secret", false)
	if _, err := client.Fans(context.Background()); err == nil {
		t.Fatal("Fans() error = nil, want certificate error")
	}
}

func TestParseReading(t *testing.T) {
	tests := []struct {
		raw     string
		want    int
		wantErr bool
	}{
		{raw: "", want: 0},
		{raw: "35", want: 35},
		{raw: "42.6", want: 43},
		{raw: "bad", wantErr: true},
	}
	for _, tc := range tests {
		got, err := parseReading(json.Number(tc.raw))
		if (err != nil) != tc.wantErr {
			t.Fatalf("parseReading(%q) error = %v, wantErr %v", tc.raw, err, tc.wantErr)
		}
		if !tc.wantErr && got != tc.want {
			t.Errorf("parseReading(%q) = %d, want %d", tc.raw, got, tc.want)
		}
	}
}

func TestNewRedfishClientAddsHTTPS(t *testing.T) {
	client := NewRedfishClient(" ilo.local/ ", "u", "p", true)
	if client.baseURL != "https://ilo.local" {
		t.Errorf("baseURL = %q, want https://ilo.local", client.baseURL)
	}
}

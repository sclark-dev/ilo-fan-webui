// SPDX-FileCopyrightText: 2026 Shane Clark
// SPDX-License-Identifier: AGPL-3.0-or-later

// Package ilo talks to the iLO REST API and patched SSH interface.
package ilo

import (
	"context"
	"crypto/tls"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math"
	"net/http"
	"strings"
	"time"
)

const (
	thermalPath      = "/redfish/v1/chassis/1/Thermal"
	redfishTimeout   = 10 * time.Second
	maxResponseBytes = 1 << 20
)

// Fan is one fan entry from the iLO thermal response.
type Fan struct {
	Name    string
	Reading int
}

// Fans is the ordered list of fans reported by iLO.
type Fans []Fan

// Map returns fan readings keyed by fan name.
func (f Fans) Map() map[string]int {
	out := make(map[string]int, len(f))
	for _, fan := range f {
		out[fan.Name] = fan.Reading
	}
	return out
}

// Index returns the first index of a fan with the given name.
func (f Fans) Index(name string) (int, bool) {
	for i, fan := range f {
		if fan.Name == name {
			return i, true
		}
	}
	return 0, false
}

// RedfishClient reads fan readings from the iLO REST API.
type RedfishClient struct {
	baseURL  string
	username string
	password string
	client   *http.Client
}

// NewRedfishClient creates a client for the given iLO host.
// Host may include a scheme; otherwise HTTPS is used.
func NewRedfishClient(host, username, password string, insecureTLS bool) *RedfishClient {
	baseURL := strings.TrimRight(strings.TrimSpace(host), "/")
	if baseURL != "" && !strings.Contains(baseURL, "://") {
		baseURL = "https://" + baseURL
	}

	transport := http.DefaultTransport.(*http.Transport).Clone()
	transport.TLSClientConfig = &tls.Config{
		// iLO devices use self-signed certificates by default.
		InsecureSkipVerify: insecureTLS,
	}

	return &RedfishClient{
		baseURL:  baseURL,
		username: username,
		password: password,
		client: &http.Client{
			Timeout:   redfishTimeout,
			Transport: transport,
		},
	}
}

// Fans fetches the current fan readings from the iLO thermal endpoint.
func (c *RedfishClient) Fans(ctx context.Context) (Fans, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, c.baseURL+thermalPath, nil)
	if err != nil {
		return nil, fmt.Errorf("build thermal request: %w", err)
	}
	req.SetBasicAuth(c.username, c.password)

	resp, err := c.client.Do(req)
	if err != nil {
		return nil, fmt.Errorf("fetch thermal data: %w", err)
	}
	defer resp.Body.Close()

	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		io.Copy(io.Discard, io.LimitReader(resp.Body, 4096))
		return nil, fmt.Errorf("fetch thermal data: unexpected status %s", resp.Status)
	}

	body, err := io.ReadAll(io.LimitReader(resp.Body, maxResponseBytes+1))
	if err != nil {
		return nil, fmt.Errorf("read thermal data: %w", err)
	}
	if len(body) > maxResponseBytes {
		return nil, errors.New("read thermal data: response too large")
	}

	var payload struct {
		Fans []struct {
			FanName        string      `json:"FanName"`
			CurrentReading json.Number `json:"CurrentReading"`
		} `json:"Fans"`
	}
	if err := json.Unmarshal(body, &payload); err != nil {
		return nil, fmt.Errorf("decode thermal data: %w", err)
	}

	fans := make(Fans, 0, len(payload.Fans))
	for _, raw := range payload.Fans {
		reading, err := parseReading(raw.CurrentReading)
		if err != nil {
			return nil, fmt.Errorf("decode reading for fan %q: %w", raw.FanName, err)
		}
		fans = append(fans, Fan{Name: raw.FanName, Reading: reading})
	}
	return fans, nil
}

func parseReading(raw json.Number) (int, error) {
	if raw == "" {
		return 0, nil
	}
	if value, err := raw.Int64(); err == nil {
		return int(value), nil
	}
	value, err := raw.Float64()
	if err != nil {
		return 0, fmt.Errorf("invalid number %q", raw)
	}
	return int(math.Round(value)), nil
}

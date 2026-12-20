// SPDX-FileCopyrightText: 2026 Shane Clark
// SPDX-License-Identifier: AGPL-3.0-or-later

package web

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"sync"
	"testing"
	"time"

	"ilo-fan-webui/internal/config"
	"ilo-fan-webui/internal/ilo"
	"ilo-fan-webui/internal/presets"
)

type fakeService struct {
	mu           sync.Mutex
	fansQueue    []ilo.Fans
	fansErrQueue []error
	fansCalls    int

	applyResult   ilo.Fans
	applyErr      error
	applyCalls    []map[string]int
	applyAllCalls []int
}

func (f *fakeService) Fans(ctx context.Context) (ilo.Fans, error) {
	f.mu.Lock()
	defer f.mu.Unlock()

	call := f.fansCalls
	f.fansCalls++
	if call < len(f.fansErrQueue) && f.fansErrQueue[call] != nil {
		return nil, f.fansErrQueue[call]
	}
	if len(f.fansQueue) == 0 {
		return nil, nil
	}
	if call >= len(f.fansQueue) {
		call = len(f.fansQueue) - 1
	}
	return f.fansQueue[call], nil
}

func (f *fakeService) Apply(ctx context.Context, speeds map[string]int) (ilo.Fans, error) {
	f.mu.Lock()
	defer f.mu.Unlock()

	copied := make(map[string]int, len(speeds))
	for k, v := range speeds {
		copied[k] = v
	}
	f.applyCalls = append(f.applyCalls, copied)
	if f.applyErr != nil {
		return nil, f.applyErr
	}
	return f.applyResult, nil
}

func (f *fakeService) ApplyAll(ctx context.Context, speed int) (ilo.Fans, error) {
	f.mu.Lock()
	defer f.mu.Unlock()

	f.applyAllCalls = append(f.applyAllCalls, speed)
	if f.applyErr != nil {
		return nil, f.applyErr
	}
	return f.applyResult, nil
}

func testConfig() config.Config {
	return config.Config{
		Host:        "ilo.local",
		MinFanSpeed: 10,
	}
}

func newTestHandler(t *testing.T, service FanService, cfg config.Config) http.Handler {
	t.Helper()
	store := presets.NewStore(filepath.Join(t.TempDir(), "presets.json"))
	return newTestHandlerWithStore(t, service, cfg, store)
}

func newTestHandlerWithStore(t *testing.T, service FanService, cfg config.Config, store PresetStore) http.Handler {
	t.Helper()
	handler, err := NewHandler(cfg, service, store)
	if err != nil {
		t.Fatalf("NewHandler() error = %v", err)
	}
	return handler
}

func formRequest(t *testing.T, values url.Values) *http.Request {
	t.Helper()
	req := httptest.NewRequest(http.MethodPost, "/_ui/fans", strings.NewReader(values.Encode()))
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	return req
}

func TestIndexRendersFans(t *testing.T) {
	service := &fakeService{fansQueue: []ilo.Fans{{
		{Name: "Fan 1", Reading: 35},
		{Name: "Fan 2", Reading: 50},
	}}}
	handler := newTestHandler(t, service, testConfig())

	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/", nil))

	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200", rec.Code)
	}
	body := rec.Body.String()
	for _, want := range []string{
		"Fan 1",
		"Fan 2",
		"fan-reading-0",
		"35%",
		"Fan 2 speed",
		`name="speed_1"`,
		`min="10"`,
		"Set speeds",
		"/static/htmx.min.js",
		"/static/pico.min.css",
		`href="https://ilo.local"`,
		"Silent Mode",
		"Normal Mode",
		"Turbo Mode",
		`data-speeds="15"`,
		`hx-delete="/_ui/presets/0"`,
		"Save preset",
	} {
		if !strings.Contains(body, want) {
			t.Errorf("body missing %q", want)
		}
	}
	if strings.Contains(body, "alert-error") {
		t.Error("body contains error alert, want none")
	}
	if rec.Header().Get("Cache-Control") != "no-store" {
		t.Errorf("Cache-Control = %q, want no-store", rec.Header().Get("Cache-Control"))
	}
}

func TestIndexShowsReadError(t *testing.T) {
	service := &fakeService{fansErrQueue: []error{errors.New("rest failed")}}
	handler := newTestHandler(t, service, testConfig())

	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/", nil))

	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200", rec.Code)
	}
	body := rec.Body.String()
	if !strings.Contains(body, "alert-error") {
		t.Error("body missing error alert")
	}
	if !strings.Contains(body, "rest failed") {
		t.Error("body missing error text")
	}
	if strings.Contains(body, "Set speeds") {
		t.Error("body contains fan form despite read error")
	}
	if !strings.Contains(body, "Reload") {
		t.Error("body missing reload button")
	}
}

func TestApplySuccess(t *testing.T) {
	initial := ilo.Fans{
		{Name: "Fan 1", Reading: 35},
		{Name: "Fan 2", Reading: 40},
	}
	updated := ilo.Fans{
		{Name: "Fan 1", Reading: 50},
		{Name: "Fan 2", Reading: 55},
	}
	service := &fakeService{
		fansQueue:   []ilo.Fans{initial},
		applyResult: updated,
	}
	handler := newTestHandler(t, service, testConfig())

	req := formRequest(t, url.Values{
		"fan_0":   {"Fan 1"},
		"speed_0": {"50"},
		"fan_1":   {"Fan 2"},
		"speed_1": {"55"},
	})
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, req)

	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200", rec.Code)
	}
	if len(service.applyCalls) != 1 {
		t.Fatalf("Apply calls = %d, want 1", len(service.applyCalls))
	}
	got := service.applyCalls[0]
	if len(got) != 2 || got["Fan 1"] != 50 || got["Fan 2"] != 55 {
		t.Errorf("Apply speeds = %v, want Fan 1=50 Fan 2=55", got)
	}
	body := rec.Body.String()
	for _, want := range []string{"Executed in", "fan-reading-0\">50%", "fan-reading-1\">55%"} {
		if !strings.Contains(body, want) {
			t.Errorf("body missing %q", want)
		}
	}
	if strings.Contains(body, "alert-error") {
		t.Error("body contains error alert, want none")
	}
}

func TestApplyInvalidNumberShowsError(t *testing.T) {
	initial := ilo.Fans{{Name: "Fan 1", Reading: 35}}
	service := &fakeService{fansQueue: []ilo.Fans{initial}}
	handler := newTestHandler(t, service, testConfig())

	req := formRequest(t, url.Values{
		"fan_0":   {"Fan 1"},
		"speed_0": {"abc"},
	})
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, req)

	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200", rec.Code)
	}
	body := rec.Body.String()
	if !strings.Contains(body, "invalid speed for Fan 1") {
		t.Error("body missing validation error")
	}
	if !strings.Contains(body, "Fan 1") {
		t.Error("body missing fan row after validation error")
	}
	if len(service.applyCalls) != 0 {
		t.Errorf("Apply calls = %d, want 0", len(service.applyCalls))
	}
}

func TestApplyMissingSpeedsShowsError(t *testing.T) {
	initial := ilo.Fans{{Name: "Fan 1", Reading: 35}}
	service := &fakeService{fansQueue: []ilo.Fans{initial}}
	handler := newTestHandler(t, service, testConfig())

	req := formRequest(t, url.Values{})
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, req)

	if !strings.Contains(rec.Body.String(), "no fan speeds submitted") {
		t.Errorf("body = %s, want missing speeds error", rec.Body.String())
	}
}

func TestApplyServiceErrorShowsErrorAndRefreshesFans(t *testing.T) {
	initial := ilo.Fans{{Name: "Fan 1", Reading: 35}}
	refreshed := ilo.Fans{{Name: "Fan 1", Reading: 45}}
	service := &fakeService{
		fansQueue: []ilo.Fans{initial, refreshed},
		applyErr:  errors.New("ssh unavailable"),
	}
	handler := newTestHandler(t, service, testConfig())

	req := formRequest(t, url.Values{
		"fan_0":   {"Fan 1"},
		"speed_0": {"50"},
	})
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, req)

	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200", rec.Code)
	}
	body := rec.Body.String()
	if !strings.Contains(body, "ssh unavailable") {
		t.Error("body missing apply error")
	}
	if !strings.Contains(body, "fan-reading-0\">45%") {
		t.Error("body missing refreshed reading")
	}
}

func TestApplyInitialReadError(t *testing.T) {
	service := &fakeService{fansErrQueue: []error{errors.New("rest failed")}}
	handler := newTestHandler(t, service, testConfig())

	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, formRequest(t, url.Values{
		"fan_0":   {"Fan 1"},
		"speed_0": {"50"},
	}))

	body := rec.Body.String()
	if !strings.Contains(body, "rest failed") {
		t.Error("body missing read error")
	}
	if len(service.applyCalls) != 0 {
		t.Errorf("Apply calls = %d, want 0", len(service.applyCalls))
	}
}

func TestReadingsReturnsOOBUpdates(t *testing.T) {
	service := &fakeService{fansQueue: []ilo.Fans{{
		{Name: "Fan 1", Reading: 35},
		{Name: "Fan 2", Reading: 48},
	}}}
	handler := newTestHandler(t, service, testConfig())

	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/_ui/readings", nil))

	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200", rec.Code)
	}
	body := rec.Body.String()
	for _, want := range []string{
		`id="fan-reading-0"`,
		`hx-swap-oob="outerHTML"`,
		"35%",
		"48%",
	} {
		if !strings.Contains(body, want) {
			t.Errorf("body missing %q: %s", want, body)
		}
	}
}

func TestReadingsErrorReturnsBadGateway(t *testing.T) {
	service := &fakeService{fansErrQueue: []error{errors.New("rest failed")}}
	handler := newTestHandler(t, service, testConfig())

	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/_ui/readings", nil))

	if rec.Code != http.StatusBadGateway {
		t.Errorf("status = %d, want 502", rec.Code)
	}
}

func TestBasicAuth(t *testing.T) {
	service := &fakeService{fansQueue: []ilo.Fans{{{Name: "Fan 1", Reading: 35}}}}
	cfg := testConfig()
	cfg.BasicAuthUser = "admin"
	cfg.BasicAuthPassword = "secret"
	handler := newTestHandler(t, service, cfg)

	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/", nil))
	if rec.Code != http.StatusUnauthorized {
		t.Fatalf("no auth status = %d, want 401", rec.Code)
	}
	if !strings.Contains(rec.Header().Get("WWW-Authenticate"), "Basic") {
		t.Errorf("WWW-Authenticate = %q, want Basic challenge", rec.Header().Get("WWW-Authenticate"))
	}

	req := httptest.NewRequest(http.MethodGet, "/", nil)
	req.SetBasicAuth("admin", "wrong")
	rec = httptest.NewRecorder()
	handler.ServeHTTP(rec, req)
	if rec.Code != http.StatusUnauthorized {
		t.Errorf("wrong password status = %d, want 401", rec.Code)
	}

	req = httptest.NewRequest(http.MethodGet, "/", nil)
	req.SetBasicAuth("admin", "secret")
	rec = httptest.NewRecorder()
	handler.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Errorf("correct password status = %d, want 200", rec.Code)
	}

	rec = httptest.NewRecorder()
	handler.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/static/app.css", nil))
	if rec.Code != http.StatusUnauthorized {
		t.Errorf("static without auth status = %d, want 401", rec.Code)
	}
}

func TestHealthzBypassesBasicAuth(t *testing.T) {
	service := &fakeService{}
	cfg := testConfig()
	cfg.BasicAuthUser = "admin"
	cfg.BasicAuthPassword = "secret"
	handler := newTestHandler(t, service, cfg)

	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/healthz", nil))

	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200", rec.Code)
	}
	if rec.Body.String() != "ok\n" {
		t.Errorf("body = %q, want ok\\n", rec.Body.String())
	}
	if ct := rec.Header().Get("Content-Type"); !strings.Contains(ct, "text/plain") {
		t.Errorf("Content-Type = %q, want text/plain", ct)
	}
	if rec.Header().Get("Cache-Control") != "no-store" {
		t.Errorf("Cache-Control = %q, want no-store", rec.Header().Get("Cache-Control"))
	}
}

func TestStaticAssetsAndSecurityHeaders(t *testing.T) {
	service := &fakeService{}
	handler := newTestHandler(t, service, testConfig())

	for _, path := range []string{
		"/static/app.css",
		"/static/app.js",
		"/static/htmx.min.js",
		"/static/pico.min.css",
	} {
		t.Run(path, func(t *testing.T) {
			rec := httptest.NewRecorder()
			handler.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, path, nil))
			if rec.Code != http.StatusOK {
				t.Fatalf("status = %d, want 200", rec.Code)
			}
			if !strings.Contains(rec.Header().Get("Cache-Control"), "max-age") {
				t.Errorf("Cache-Control = %q, want max-age", rec.Header().Get("Cache-Control"))
			}
			if rec.Header().Get("X-Content-Type-Options") != "nosniff" {
				t.Errorf("X-Content-Type-Options = %q, want nosniff", rec.Header().Get("X-Content-Type-Options"))
			}
		})
	}

	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/missing", nil))
	if rec.Code != http.StatusNotFound {
		t.Errorf("missing route status = %d, want 404", rec.Code)
	}
}

func TestPresetCreate(t *testing.T) {
	store := presets.NewStore(filepath.Join(t.TempDir(), "presets.json"))
	handler := newTestHandlerWithStore(t, &fakeService{}, testConfig(), store)

	req := formRequest(t, url.Values{
		"name":    {"Quiet"},
		"fan_0":   {"Fan 1"},
		"speed_0": {"20"},
		"fan_1":   {"Fan 2"},
		"speed_1": {"30"},
	})
	req.URL.Path = "/_ui/presets"
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, req)

	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200", rec.Code)
	}
	body := rec.Body.String()
	if !strings.Contains(body, "Quiet") {
		t.Error("body missing new preset")
	}
	if !strings.Contains(body, `hx-delete="/_ui/presets/3"`) {
		t.Error("body missing delete action for new preset")
	}
	if strings.Contains(body, "alert-error") {
		t.Errorf("body contains error alert: %s", body)
	}

	saved, err := store.Load()
	if err != nil {
		t.Fatalf("Load() error = %v", err)
	}
	want := presets.Preset{Name: "Quiet", Speeds: []int{20, 30}}
	if len(saved) != 4 || !reflect.DeepEqual(saved[3], want) {
		t.Errorf("saved presets = %+v, want new preset %+v", saved, want)
	}
}

func TestPresetCreateValidation(t *testing.T) {
	tests := []struct {
		name    string
		values  url.Values
		wantErr string
	}{
		{
			name: "empty name",
			values: url.Values{
				"name":    {"  "},
				"fan_0":   {"Fan 1"},
				"speed_0": {"20"},
			},
			wantErr: "preset name is required",
		},
		{
			name: "name too long",
			values: url.Values{
				"name":    {strings.Repeat("a", 101)},
				"fan_0":   {"Fan 1"},
				"speed_0": {"20"},
			},
			wantErr: "100 characters or fewer",
		},
		{
			name: "missing speeds",
			values: url.Values{
				"name": {"Quiet"},
			},
			wantErr: "no fan speeds submitted",
		},
		{
			name: "speed below minimum",
			values: url.Values{
				"name":    {"Quiet"},
				"fan_0":   {"Fan 1"},
				"speed_0": {"5"},
			},
			wantErr: "fan speed out of range",
		},
		{
			name: "duplicate single-speed preset",
			values: url.Values{
				"name":    {"Silent Copy"},
				"fan_0":   {"Fan 1"},
				"speed_0": {"15"},
				"fan_1":   {"Fan 2"},
				"speed_1": {"15"},
			},
			wantErr: "already exists (Silent Mode)",
		},
		{
			name: "duplicate per-fan preset",
			values: url.Values{
				"name":    {"Normal Copy"},
				"fan_0":   {"Fan 1"},
				"speed_0": {"50"},
				"fan_1":   {"Fan 2"},
				"speed_1": {"50"},
			},
			wantErr: "already exists (Normal Mode)",
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			path := filepath.Join(t.TempDir(), "presets.json")
			store := presets.NewStore(path)
			handler := newTestHandlerWithStore(t, &fakeService{}, testConfig(), store)

			req := formRequest(t, tc.values)
			req.URL.Path = "/_ui/presets"
			rec := httptest.NewRecorder()
			handler.ServeHTTP(rec, req)

			body := rec.Body.String()
			if !strings.Contains(body, tc.wantErr) {
				t.Errorf("body = %s, want error %q", body, tc.wantErr)
			}
			if _, err := os.Stat(path); !os.IsNotExist(err) {
				t.Errorf("presets file was written on validation error (stat err = %v)", err)
			}
		})
	}
}

func TestPresetDelete(t *testing.T) {
	store := presets.NewStore(filepath.Join(t.TempDir(), "presets.json"))
	handler := newTestHandlerWithStore(t, &fakeService{}, testConfig(), store)

	req := httptest.NewRequest(http.MethodDelete, "/_ui/presets/1", nil)
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, req)

	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200", rec.Code)
	}
	body := rec.Body.String()
	if !strings.Contains(body, "Silent Mode") || !strings.Contains(body, "Turbo Mode") {
		t.Error("body missing remaining presets")
	}
	if strings.Contains(body, "Normal Mode") {
		t.Error("body still contains deleted preset")
	}
	if strings.Contains(body, "alert-error") {
		t.Errorf("body contains error alert: %s", body)
	}

	saved, err := store.Load()
	if err != nil {
		t.Fatalf("Load() error = %v", err)
	}
	if len(saved) != 2 || saved[0].Name != "Silent Mode" || saved[1].Name != "Turbo Mode" {
		t.Errorf("saved presets = %+v, want Silent Mode and Turbo Mode", saved)
	}
}

func TestPresetDeleteErrors(t *testing.T) {
	store := presets.NewStore(filepath.Join(t.TempDir(), "presets.json"))
	handler := newTestHandlerWithStore(t, &fakeService{}, testConfig(), store)

	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, httptest.NewRequest(http.MethodDelete, "/_ui/presets/abc", nil))
	if rec.Code != http.StatusBadRequest {
		t.Errorf("invalid index status = %d, want 400", rec.Code)
	}

	rec = httptest.NewRecorder()
	handler.ServeHTTP(rec, httptest.NewRequest(http.MethodDelete, "/_ui/presets/99", nil))
	if rec.Code != http.StatusOK {
		t.Fatalf("missing preset status = %d, want 200", rec.Code)
	}
	if !strings.Contains(rec.Body.String(), "preset not found") {
		t.Errorf("body = %s, want preset not found error", rec.Body.String())
	}
}

func TestIndexShowsPresetsLoadError(t *testing.T) {
	path := filepath.Join(t.TempDir(), "presets.json")
	if err := os.WriteFile(path, []byte("{bad"), 0o644); err != nil {
		t.Fatalf("WriteFile() error = %v", err)
	}
	store := presets.NewStore(path)
	service := &fakeService{fansQueue: []ilo.Fans{{{Name: "Fan 1", Reading: 35}}}}
	handler := newTestHandlerWithStore(t, service, testConfig(), store)

	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/", nil))

	body := rec.Body.String()
	if !strings.Contains(body, "decode presets file") {
		t.Error("body missing presets decode error")
	}
	if !strings.Contains(body, "Fan 1") {
		t.Error("body missing fan panel when presets fail to load")
	}
}

func TestFormatElapsed(t *testing.T) {
	tests := []struct {
		d    time.Duration
		want string
	}{
		{d: 0, want: "0ms"},
		{d: 250 * time.Millisecond, want: "250ms"},
		{d: 1500 * time.Millisecond, want: "1.50s"},
	}
	for _, tc := range tests {
		if got := formatElapsed(tc.d); got != tc.want {
			t.Errorf("formatElapsed(%v) = %q, want %q", tc.d, got, tc.want)
		}
	}
}

func TestILOURL(t *testing.T) {
	tests := []struct {
		host string
		want string
	}{
		{host: "ilo.local", want: "https://ilo.local"},
		{host: "ilo.local/", want: "https://ilo.local"},
		{host: "http://ilo.local", want: "http://ilo.local"},
		{host: "", want: "#"},
	}
	for _, tc := range tests {
		if got := iloURL(tc.host); got != tc.want {
			t.Errorf("iloURL(%q) = %q, want %q", tc.host, got, tc.want)
		}
	}
}

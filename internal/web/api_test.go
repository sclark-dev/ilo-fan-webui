// SPDX-FileCopyrightText: 2026 Shane Clark
// SPDX-License-Identifier: AGPL-3.0-or-later

package web

import (
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"ilo-fan-webui/internal/fans"
	"ilo-fan-webui/internal/ilo"
	"ilo-fan-webui/internal/presets"
)

func jsonRequest(t *testing.T, body string) *http.Request {
	t.Helper()
	req := httptest.NewRequest(http.MethodPost, "/", strings.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	return req
}

func TestAPIGetFans(t *testing.T) {
	service := &fakeService{fansQueue: []ilo.Fans{{
		{Name: "Fan 1", Reading: 35},
		{Name: "Fan 2", Reading: 42},
	}}}
	handler := newTestHandler(t, service, testConfig())

	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/?api=fans", nil))

	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200", rec.Code)
	}
	if ct := rec.Header().Get("Content-Type"); !strings.Contains(ct, "application/json") {
		t.Errorf("Content-Type = %q, want application/json", ct)
	}
	if got, want := rec.Body.String(), `{"Fan 1":35,"Fan 2":42}`; got != want {
		t.Errorf("body = %q, want %q", got, want)
	}
}

func TestAPIGetFansEmptyAndError(t *testing.T) {
	service := &fakeService{fansQueue: []ilo.Fans{{}}}
	handler := newTestHandler(t, service, testConfig())

	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/?api=fans", nil))
	if got := rec.Body.String(); got != "[]" {
		t.Errorf("empty body = %q, want []", got)
	}

	serviceErr := &fakeService{fansErrQueue: []error{errors.New("rest failed")}}
	handlerErr := newTestHandler(t, serviceErr, testConfig())
	rec = httptest.NewRecorder()
	handlerErr.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/?api=fans", nil))
	if rec.Code != http.StatusBadGateway {
		t.Errorf("error status = %d, want 502", rec.Code)
	}
	if !strings.Contains(rec.Body.String(), "rest failed") {
		t.Errorf("error body = %q, want rest failed", rec.Body.String())
	}
}

func TestAPIGetPresets(t *testing.T) {
	path := filepath.Join(t.TempDir(), "presets.json")
	store := presets.NewStore(path)
	handler := newTestHandlerWithStore(t, &fakeService{}, testConfig(), store)

	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/?api=presets", nil))
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200", rec.Code)
	}

	var got []presets.Preset
	if err := json.Unmarshal(rec.Body.Bytes(), &got); err != nil {
		t.Fatalf("decode response: %v", err)
	}
	if !reflect.DeepEqual(got, presets.DefaultPresets()) {
		t.Errorf("presets = %+v, want %+v", got, presets.DefaultPresets())
	}

	custom := []presets.Preset{{Name: "Custom", Speeds: []int{20, 60}}}
	if err := store.Save(custom); err != nil {
		t.Fatalf("Save() error = %v", err)
	}
	rec = httptest.NewRecorder()
	handler.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/?api=presets", nil))
	if err := json.Unmarshal(rec.Body.Bytes(), &got); err != nil {
		t.Fatalf("decode custom response: %v", err)
	}
	if !reflect.DeepEqual(got, custom) {
		t.Errorf("presets = %+v, want %+v", got, custom)
	}
}

func TestAPIGetPresetsError(t *testing.T) {
	path := filepath.Join(t.TempDir(), "presets.json")
	if err := os.WriteFile(path, []byte("{bad"), 0o644); err != nil {
		t.Fatalf("WriteFile() error = %v", err)
	}
	handler := newTestHandlerWithStore(t, &fakeService{}, testConfig(), presets.NewStore(path))

	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/?api=presets", nil))
	if rec.Code != http.StatusInternalServerError {
		t.Errorf("status = %d, want 500", rec.Code)
	}
}

func TestAPISetFansAll(t *testing.T) {
	service := &fakeService{
		applyResult: ilo.Fans{
			{Name: "Fan 1", Reading: 50},
			{Name: "Fan 2", Reading: 50},
		},
	}
	handler := newTestHandler(t, service, testConfig())

	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, jsonRequest(t, `{"action":"fans","fans":50}`))

	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200, body = %s", rec.Code, rec.Body.String())
	}
	if len(service.applyAllCalls) != 1 || service.applyAllCalls[0] != 50 {
		t.Errorf("ApplyAll calls = %v, want [50]", service.applyAllCalls)
	}
	if len(service.applyCalls) != 0 {
		t.Errorf("Apply calls = %v, want none", service.applyCalls)
	}
	want := "{\n    \"Fan 1\": 50,\n    \"Fan 2\": 50\n}"
	if got := rec.Body.String(); got != want {
		t.Errorf("body = %q, want %q", got, want)
	}
}

func TestAPISetFansMap(t *testing.T) {
	service := &fakeService{
		applyResult: ilo.Fans{
			{Name: "Fan 1", Reading: 20},
			{Name: "Fan 2", Reading: 30},
		},
	}
	handler := newTestHandler(t, service, testConfig())

	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, jsonRequest(t, `{"action":"fans","fans":{"Fan 1":20,"Fan 2":30}}`))

	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200, body = %s", rec.Code, rec.Body.String())
	}
	if len(service.applyCalls) != 1 {
		t.Fatalf("Apply calls = %d, want 1", len(service.applyCalls))
	}
	got := service.applyCalls[0]
	if len(got) != 2 || got["Fan 1"] != 20 || got["Fan 2"] != 30 {
		t.Errorf("Apply speeds = %v, want Fan 1=20 Fan 2=30", got)
	}
	if !strings.Contains(rec.Body.String(), `"Fan 1": 20`) {
		t.Errorf("body = %s, want fan readings", rec.Body.String())
	}
}

func TestAPISetFansErrors(t *testing.T) {
	tests := []struct {
		name       string
		applyErr   error
		wantStatus int
		wantBody   string
	}{
		{
			name:       "unknown fan",
			applyErr:   fans.ErrUnknownFan,
			wantStatus: http.StatusBadRequest,
			wantBody:   "unknown fan",
		},
		{
			name:       "speed out of range",
			applyErr:   fans.ErrSpeedOutOfRange,
			wantStatus: http.StatusBadRequest,
			wantBody:   "out of range",
		},
		{
			name:       "service failure",
			applyErr:   errors.New("ssh unavailable"),
			wantStatus: http.StatusBadGateway,
			wantBody:   "ssh unavailable",
		},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			service := &fakeService{applyErr: tc.applyErr}
			handler := newTestHandler(t, service, testConfig())

			rec := httptest.NewRecorder()
			handler.ServeHTTP(rec, jsonRequest(t, `{"action":"fans","fans":50}`))
			if rec.Code != tc.wantStatus {
				t.Errorf("status = %d, want %d", rec.Code, tc.wantStatus)
			}
			if !strings.Contains(rec.Body.String(), tc.wantBody) {
				t.Errorf("body = %q, want %q", rec.Body.String(), tc.wantBody)
			}
		})
	}
}

func TestAPISetFansInvalidPayloads(t *testing.T) {
	tests := []struct {
		name    string
		body    string
		wantErr string
	}{
		{name: "empty body", body: "", wantErr: "invalid JSON"},
		{name: "malformed json", body: `{"action":`, wantErr: "invalid JSON"},
		{name: "missing action", body: `{}`, wantErr: `missing "action" key`},
		{name: "null action", body: `{"action":null}`, wantErr: `missing "action" key`},
		{name: "invalid action", body: `{"action":"other"}`, wantErr: `invalid "action" value`},
		{name: "missing fans", body: `{"action":"fans"}`, wantErr: `missing "fans" key`},
		{name: "null fans", body: `{"action":"fans","fans":null}`, wantErr: `missing "fans" key`},
		{name: "string fans", body: `{"action":"fans","fans":"50"}`, wantErr: `invalid "fans" value`},
		{name: "float fans", body: `{"action":"fans","fans":50.5}`, wantErr: `invalid "fans" value`},
		{name: "array fans", body: `{"action":"fans","fans":[50]}`, wantErr: `invalid "fans" value`},
		{name: "bad map fans", body: `{"action":"fans","fans":{"Fan 1":"bad"}}`, wantErr: `invalid "fans" value`},
		{name: "missing presets", body: `{"action":"presets"}`, wantErr: `missing "presets" key`},
		{name: "null presets", body: `{"action":"presets","presets":null}`, wantErr: `missing "presets" key`},
		{name: "bad presets", body: `{"action":"presets","presets":"bad"}`, wantErr: `invalid "presets" value`},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			service := &fakeService{}
			handler := newTestHandler(t, service, testConfig())

			rec := httptest.NewRecorder()
			handler.ServeHTTP(rec, jsonRequest(t, tc.body))
			if rec.Code != http.StatusBadRequest {
				t.Errorf("status = %d, want 400", rec.Code)
			}
			if !strings.Contains(rec.Body.String(), tc.wantErr) {
				t.Errorf("body = %q, want it to contain %q", rec.Body.String(), tc.wantErr)
			}
			if len(service.applyCalls) != 0 || len(service.applyAllCalls) != 0 {
				t.Error("Apply was called for invalid payload")
			}
		})
	}
}

func TestAPISetPresets(t *testing.T) {
	path := filepath.Join(t.TempDir(), "presets.json")
	store := presets.NewStore(path)
	service := &fakeService{}
	handler := newTestHandlerWithStore(t, service, testConfig(), store)

	want := []presets.Preset{
		{Name: "Quiet", Speeds: []int{20}},
		{Name: "Per Fan", Speeds: []int{20, 50, 100}},
	}
	payload := `{"action":"presets","presets":[{"name":"Quiet","speeds":[20]},{"name":"Per Fan","speeds":[20,50,100]}]}`
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, jsonRequest(t, payload))

	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200, body = %s", rec.Code, rec.Body.String())
	}
	if ct := rec.Header().Get("Content-Type"); !strings.Contains(ct, "application/json") {
		t.Errorf("Content-Type = %q, want application/json", ct)
	}

	var got []presets.Preset
	if err := json.Unmarshal(rec.Body.Bytes(), &got); err != nil {
		t.Fatalf("decode response: %v", err)
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("response presets = %+v, want %+v", got, want)
	}

	saved, err := store.Load()
	if err != nil {
		t.Fatalf("Load() error = %v", err)
	}
	if !reflect.DeepEqual(saved, want) {
		t.Errorf("saved presets = %+v, want %+v", saved, want)
	}

	rec = httptest.NewRecorder()
	handler.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/?api=presets", nil))
	if err := json.Unmarshal(rec.Body.Bytes(), &got); err != nil {
		t.Fatalf("decode GET response: %v", err)
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("GET presets = %+v, want %+v", got, want)
	}
}

func TestAPISetPresetsSaveError(t *testing.T) {
	store := presets.NewStore(filepath.Join(t.TempDir(), "missing", "presets.json"))
	handler := newTestHandlerWithStore(t, &fakeService{}, testConfig(), store)

	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, jsonRequest(t, `{"action":"presets","presets":[]}`))
	if rec.Code != http.StatusInternalServerError {
		t.Errorf("status = %d, want 500", rec.Code)
	}
}

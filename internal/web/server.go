// SPDX-FileCopyrightText: 2026 Shane Clark
// SPDX-License-Identifier: AGPL-3.0-or-later

// Package web serves the fan control dashboard and HTMX partials.
package web

import (
	"bytes"
	"context"
	"crypto/subtle"
	"embed"
	"encoding/json"
	"errors"
	"fmt"
	"html/template"
	"io/fs"
	"log"
	"net/http"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"ilo-fan-webui/internal/config"
	"ilo-fan-webui/internal/fans"
	"ilo-fan-webui/internal/ilo"
	"ilo-fan-webui/internal/presets"
)

//go:embed templates/*.html static/*
var contentFS embed.FS

const maxFormBytes = 1 << 20

// FanService provides fan readings and applies speed changes.
type FanService interface {
	Fans(ctx context.Context) (ilo.Fans, error)
	Apply(ctx context.Context, speeds map[string]int) (ilo.Fans, error)
	ApplyAll(ctx context.Context, speed int) (ilo.Fans, error)
}

// PresetStore loads, saves, and updates named presets.
type PresetStore interface {
	Load() ([]presets.Preset, error)
	Save(list []presets.Preset) error
	Update(fn func([]presets.Preset) ([]presets.Preset, error)) ([]presets.Preset, error)
}

type server struct {
	service     FanService
	store       PresetStore
	minFanSpeed int
	iloURL      string
	authUser    string
	authPass    string
	templates   *template.Template
	static      http.Handler
}

type indexData struct {
	ILOURL  string
	Presets presetsData
	Panel   fanPanelData
}

type presetsData struct {
	Presets []presetView
	Error   string
}

type presetView struct {
	Index     int
	Name      string
	SpeedsCSV string
}

type fanPanelData struct {
	Fans        []fanView
	MinFanSpeed int
	Error       string
	Elapsed     string
}

type fanView struct {
	Index   int
	Name    string
	Reading int
	Speed   int
}

type readingsData struct {
	Fans []fanView
}

// NewHandler builds the HTTP handler for the web interface.
func NewHandler(cfg config.Config, service FanService, store PresetStore) (http.Handler, error) {
	tmpl, err := template.ParseFS(contentFS, "templates/*.html")
	if err != nil {
		return nil, fmt.Errorf("parse templates: %w", err)
	}
	staticFS, err := fs.Sub(contentFS, "static")
	if err != nil {
		return nil, fmt.Errorf("open static files: %w", err)
	}

	s := &server{
		service:     service,
		store:       store,
		minFanSpeed: cfg.MinFanSpeed,
		iloURL:      iloURL(cfg.Host),
		authUser:    cfg.BasicAuthUser,
		authPass:    cfg.BasicAuthPassword,
		templates:   tmpl,
		static:      http.StripPrefix("/static/", http.FileServerFS(staticFS)),
	}

	mux := http.NewServeMux()
	mux.HandleFunc("GET /{$}", s.handleRootGet)
	mux.HandleFunc("POST /{$}", s.handleRootPost)
	mux.HandleFunc("POST /_ui/fans", s.handleApply)
	mux.HandleFunc("GET /_ui/readings", s.handleReadings)
	mux.HandleFunc("POST /_ui/presets", s.handlePresetCreate)
	mux.HandleFunc("DELETE /_ui/presets/{id}", s.handlePresetDelete)
	mux.Handle("GET /static/", cacheStatic(s.static))

	root := http.NewServeMux()
	root.HandleFunc("GET /healthz", handleHealthz)
	root.Handle("/", s.requireBasicAuth(mux))

	var handler http.Handler = root
	handler = securityHeaders(handler)
	return handler, nil
}

func handleHealthz(w http.ResponseWriter, _ *http.Request) {
	w.Header().Set("Content-Type", "text/plain; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write([]byte("ok\n"))
}

func (s *server) handleRootGet(w http.ResponseWriter, r *http.Request) {
	switch r.URL.Query().Get("api") {
	case "fans":
		s.handleAPIFans(w, r)
	case "presets":
		s.handleAPIPresets(w, r)
	default:
		s.handleIndex(w, r)
	}
}

func (s *server) handleRootPost(w http.ResponseWriter, r *http.Request) {
	r.Body = http.MaxBytesReader(w, r.Body, maxFormBytes)

	var req struct {
		Action  *string         `json:"action"`
		Fans    json.RawMessage `json:"fans"`
		Presets json.RawMessage `json:"presets"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		http.Error(w, "Invalid request: invalid JSON.", http.StatusBadRequest)
		return
	}
	if req.Action == nil {
		http.Error(w, `Invalid request: missing "action" key.`, http.StatusBadRequest)
		return
	}

	switch *req.Action {
	case "fans":
		s.handleAPISetFans(w, r, req.Fans)
	case "presets":
		s.handleAPISetPresets(w, r, req.Presets)
	default:
		http.Error(w, `Invalid request: invalid "action" value.`, http.StatusBadRequest)
	}
}

func (s *server) handleAPIFans(w http.ResponseWriter, r *http.Request) {
	current, err := s.service.Fans(r.Context())
	if err != nil {
		http.Error(w, err.Error(), http.StatusBadGateway)
		return
	}
	data, err := marshalFans(current, false)
	if err != nil {
		http.Error(w, "failed to encode fans", http.StatusInternalServerError)
		return
	}
	writeJSONBytes(w, data)
}

func (s *server) handleAPIPresets(w http.ResponseWriter, r *http.Request) {
	list, err := s.store.Load()
	if err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	if list == nil {
		list = []presets.Preset{}
	}
	data, err := json.Marshal(list)
	if err != nil {
		http.Error(w, "failed to encode presets", http.StatusInternalServerError)
		return
	}
	writeJSONBytes(w, data)
}

func (s *server) handleAPISetFans(w http.ResponseWriter, r *http.Request, raw json.RawMessage) {
	if rawIsMissing(raw) {
		http.Error(w, `Invalid request: missing "fans" key.`, http.StatusBadRequest)
		return
	}

	trimmed := bytes.TrimSpace(raw)
	var updated ilo.Fans
	var err error
	switch {
	case trimmed[0] == '{':
		var speeds map[string]int
		if decodeErr := json.Unmarshal(trimmed, &speeds); decodeErr != nil {
			http.Error(w, `Invalid request: invalid "fans" value.`, http.StatusBadRequest)
			return
		}
		updated, err = s.service.Apply(r.Context(), speeds)
	case trimmed[0] == '-' || (trimmed[0] >= '0' && trimmed[0] <= '9'):
		var speed int
		if decodeErr := json.Unmarshal(trimmed, &speed); decodeErr != nil {
			http.Error(w, `Invalid request: invalid "fans" value.`, http.StatusBadRequest)
			return
		}
		updated, err = s.service.ApplyAll(r.Context(), speed)
	default:
		http.Error(w, `Invalid request: invalid "fans" value.`, http.StatusBadRequest)
		return
	}

	if err != nil {
		status := http.StatusBadGateway
		if errors.Is(err, fans.ErrUnknownFan) || errors.Is(err, fans.ErrSpeedOutOfRange) {
			status = http.StatusBadRequest
		}
		http.Error(w, err.Error(), status)
		return
	}

	data, err := marshalFans(updated, true)
	if err != nil {
		http.Error(w, "failed to encode fans", http.StatusInternalServerError)
		return
	}
	writeJSONBytes(w, data)
}

func (s *server) handleAPISetPresets(w http.ResponseWriter, r *http.Request, raw json.RawMessage) {
	if rawIsMissing(raw) {
		http.Error(w, `Invalid request: missing "presets" key.`, http.StatusBadRequest)
		return
	}

	var list []presets.Preset
	if err := json.Unmarshal(raw, &list); err != nil {
		http.Error(w, `Invalid request: invalid "presets" value.`, http.StatusBadRequest)
		return
	}
	if list == nil {
		list = []presets.Preset{}
	}
	if err := s.store.Save(list); err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}

	data, err := json.MarshalIndent(list, "", "    ")
	if err != nil {
		http.Error(w, "failed to encode presets", http.StatusInternalServerError)
		return
	}
	writeJSONBytes(w, data)
}

func rawIsMissing(raw json.RawMessage) bool {
	trimmed := bytes.TrimSpace(raw)
	return len(trimmed) == 0 || bytes.Equal(trimmed, []byte("null"))
}

func marshalFans(list ilo.Fans, pretty bool) ([]byte, error) {
	if len(list) == 0 {
		return []byte("[]"), nil
	}

	var buf bytes.Buffer
	buf.WriteByte('{')
	for i, fan := range list {
		if i > 0 {
			buf.WriteByte(',')
		}
		if pretty {
			buf.WriteString("\n    ")
		}
		name, err := json.Marshal(fan.Name)
		if err != nil {
			return nil, err
		}
		reading, err := json.Marshal(fan.Reading)
		if err != nil {
			return nil, err
		}
		buf.Write(name)
		buf.WriteByte(':')
		if pretty {
			buf.WriteByte(' ')
		}
		buf.Write(reading)
	}
	if pretty {
		buf.WriteByte('\n')
	}
	buf.WriteByte('}')
	return buf.Bytes(), nil
}

func writeJSONBytes(w http.ResponseWriter, data []byte) {
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(http.StatusOK)
	if _, err := w.Write(data); err != nil {
		log.Printf("write JSON response: %v", err)
	}
}

func (s *server) handleIndex(w http.ResponseWriter, r *http.Request) {
	current, err := s.service.Fans(r.Context())
	panel := s.buildPanel(current)
	if err != nil {
		panel.Error = err.Error()
	}
	s.render(w, r, "index", indexData{
		ILOURL:  s.iloURL,
		Presets: s.loadPresetsPanel(),
		Panel:   panel,
	})
}

func (s *server) loadPresetsPanel() presetsData {
	list, err := s.store.Load()
	data := presetsData{Presets: presetViews(list)}
	if err != nil {
		data.Error = err.Error()
	}
	return data
}

func presetViews(list []presets.Preset) []presetView {
	views := make([]presetView, len(list))
	for i, preset := range list {
		speeds := make([]string, len(preset.Speeds))
		for j, speed := range preset.Speeds {
			speeds[j] = strconv.Itoa(speed)
		}
		views[i] = presetView{
			Index:     i,
			Name:      preset.Name,
			SpeedsCSV: strings.Join(speeds, ","),
		}
	}
	return views
}

func (s *server) handlePresetCreate(w http.ResponseWriter, r *http.Request) {
	r.Body = http.MaxBytesReader(w, r.Body, maxFormBytes)
	data := s.loadPresetsPanel()
	fail := func(err error) {
		data.Error = err.Error()
		s.render(w, r, "presets_panel", data)
	}

	if err := r.ParseForm(); err != nil {
		fail(fmt.Errorf("parse form: %w", err))
		return
	}
	name := strings.TrimSpace(r.PostForm.Get("name"))
	if name == "" {
		fail(errors.New("preset name is required"))
		return
	}
	if utf8.RuneCountInString(name) > 100 {
		fail(errors.New("preset name must be 100 characters or fewer"))
		return
	}

	submitted, err := parseSubmittedSpeeds(r)
	if err != nil {
		fail(err)
		return
	}
	speeds := make([]int, len(submitted))
	for i, item := range submitted {
		if item.Speed < s.minFanSpeed || item.Speed > 100 {
			fail(fmt.Errorf("fan speed out of range: %d must be between %d and 100", item.Speed, s.minFanSpeed))
			return
		}
		speeds[i] = item.Speed
	}

	updated, err := s.store.Update(func(list []presets.Preset) ([]presets.Preset, error) {
		for _, existing := range list {
			if sameSpeeds(existing.Speeds, speeds) {
				return nil, fmt.Errorf("a preset with the same speeds already exists (%s)", existing.Name)
			}
		}
		next := make([]presets.Preset, len(list), len(list)+1)
		copy(next, list)
		return append(next, presets.Preset{Name: name, Speeds: speeds}), nil
	})
	if err != nil {
		fail(err)
		return
	}
	s.render(w, r, "presets_panel", presetsData{Presets: presetViews(updated)})
}

func (s *server) handlePresetDelete(w http.ResponseWriter, r *http.Request) {
	id, err := strconv.Atoi(r.PathValue("id"))
	if err != nil || id < 0 {
		http.Error(w, "invalid preset index", http.StatusBadRequest)
		return
	}

	updated, err := s.store.Update(func(list []presets.Preset) ([]presets.Preset, error) {
		if id >= len(list) {
			return nil, errors.New("preset not found")
		}
		next := make([]presets.Preset, 0, len(list)-1)
		next = append(next, list[:id]...)
		next = append(next, list[id+1:]...)
		return next, nil
	})
	if err != nil {
		data := s.loadPresetsPanel()
		data.Error = err.Error()
		s.render(w, r, "presets_panel", data)
		return
	}
	s.render(w, r, "presets_panel", presetsData{Presets: presetViews(updated)})
}

func sameSpeeds(existing, submitted []int) bool {
	if len(existing) == 1 {
		if len(submitted) == 0 {
			return false
		}
		for _, speed := range submitted {
			if speed != existing[0] {
				return false
			}
		}
		return true
	}
	if len(existing) != len(submitted) {
		return false
	}
	for i := range existing {
		if existing[i] != submitted[i] {
			return false
		}
	}
	return true
}

func (s *server) handleApply(w http.ResponseWriter, r *http.Request) {
	start := time.Now()
	r.Body = http.MaxBytesReader(w, r.Body, maxFormBytes)

	current, err := s.service.Fans(r.Context())
	if err != nil {
		s.render(w, r, "fan_panel", s.panelWithError(nil, err))
		return
	}

	speeds, err := parseSpeeds(r)
	if err != nil {
		s.render(w, r, "fan_panel", s.panelWithError(current, err))
		return
	}

	updated, err := s.service.Apply(r.Context(), speeds)
	if err != nil {
		latest, refreshErr := s.service.Fans(r.Context())
		if refreshErr != nil {
			latest = current
		}
		s.render(w, r, "fan_panel", s.panelWithError(latest, err))
		return
	}

	panel := s.buildPanel(updated)
	panel.Elapsed = formatElapsed(time.Since(start))
	s.render(w, r, "fan_panel", panel)
}

func (s *server) handleReadings(w http.ResponseWriter, r *http.Request) {
	current, err := s.service.Fans(r.Context())
	if err != nil {
		http.Error(w, "failed to read fan speeds", http.StatusBadGateway)
		return
	}
	s.render(w, r, "readings_oob", readingsData{Fans: fanViews(current)})
}

func (s *server) buildPanel(current ilo.Fans) fanPanelData {
	return fanPanelData{
		Fans:        fanViews(current),
		MinFanSpeed: s.minFanSpeed,
	}
}

func (s *server) panelWithError(current ilo.Fans, err error) fanPanelData {
	panel := s.buildPanel(current)
	if err != nil {
		panel.Error = err.Error()
	}
	return panel
}

func fanViews(current ilo.Fans) []fanView {
	views := make([]fanView, len(current))
	for i, fan := range current {
		views[i] = fanView{
			Index:   i,
			Name:    fan.Name,
			Reading: fan.Reading,
			Speed:   fan.Reading,
		}
	}
	return views
}

func (s *server) render(w http.ResponseWriter, r *http.Request, name string, data any) {
	var buf bytes.Buffer
	if err := s.templates.ExecuteTemplate(&buf, name, data); err != nil {
		log.Printf("render template %q: %v", name, err)
		http.Error(w, "internal server error", http.StatusInternalServerError)
		return
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(http.StatusOK)
	if _, err := buf.WriteTo(w); err != nil && !errors.Is(err, context.Canceled) {
		log.Printf("write response for %s: %v", r.URL.Path, err)
	}
}

type submittedSpeed struct {
	Name  string
	Speed int
}

func parseSpeeds(r *http.Request) (map[string]int, error) {
	submitted, err := parseSubmittedSpeeds(r)
	if err != nil {
		return nil, err
	}
	speeds := make(map[string]int, len(submitted))
	for _, item := range submitted {
		speeds[item.Name] = item.Speed
	}
	return speeds, nil
}

func parseSubmittedSpeeds(r *http.Request) ([]submittedSpeed, error) {
	if err := r.ParseForm(); err != nil {
		return nil, fmt.Errorf("parse form: %w", err)
	}

	var submitted []submittedSpeed
	for i := 0; ; i++ {
		fanKey := fmt.Sprintf("fan_%d", i)
		if _, ok := r.PostForm[fanKey]; !ok {
			break
		}
		name := strings.TrimSpace(r.PostForm.Get(fanKey))
		if name == "" {
			return nil, fmt.Errorf("missing fan name at index %d", i)
		}
		raw := strings.TrimSpace(r.PostForm.Get(fmt.Sprintf("speed_%d", i)))
		if raw == "" {
			return nil, fmt.Errorf("missing speed for %s", name)
		}
		speed, err := strconv.Atoi(raw)
		if err != nil {
			return nil, fmt.Errorf("invalid speed for %s: %q", name, raw)
		}
		submitted = append(submitted, submittedSpeed{Name: name, Speed: speed})
	}
	if len(submitted) == 0 {
		return nil, errors.New("no fan speeds submitted")
	}
	return submitted, nil
}

func formatElapsed(d time.Duration) string {
	if d < time.Second {
		return fmt.Sprintf("%dms", d.Milliseconds())
	}
	return fmt.Sprintf("%.2fs", d.Seconds())
}

func iloURL(host string) string {
	host = strings.TrimSpace(host)
	if host == "" {
		return "#"
	}
	if strings.Contains(host, "://") {
		return strings.TrimRight(host, "/")
	}
	return "https://" + strings.TrimRight(host, "/")
}

func (s *server) requireBasicAuth(next http.Handler) http.Handler {
	if s.authUser == "" && s.authPass == "" {
		return next
	}
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		user, pass, ok := r.BasicAuth()
		userOK := subtle.ConstantTimeCompare([]byte(user), []byte(s.authUser)) == 1
		passOK := subtle.ConstantTimeCompare([]byte(pass), []byte(s.authPass)) == 1
		if !ok || !userOK || !passOK {
			w.Header().Set("WWW-Authenticate", `Basic realm="iLO Fans Controller", charset="UTF-8"`)
			http.Error(w, "Unauthorized", http.StatusUnauthorized)
			return
		}
		next.ServeHTTP(w, r)
	})
}

func securityHeaders(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("X-Content-Type-Options", "nosniff")
		w.Header().Set("X-Frame-Options", "DENY")
		w.Header().Set("Referrer-Policy", "no-referrer")
		next.ServeHTTP(w, r)
	})
}

func cacheStatic(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "public, max-age=3600")
		next.ServeHTTP(w, r)
	})
}

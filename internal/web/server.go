// Package web serves the fan control dashboard and HTMX partials.
package web

import (
	"bytes"
	"context"
	"crypto/subtle"
	"embed"
	"errors"
	"fmt"
	"html/template"
	"io/fs"
	"log"
	"net/http"
	"strconv"
	"strings"
	"time"

	"ilo-fan-webui/internal/config"
	"ilo-fan-webui/internal/ilo"
)

//go:embed templates/*.html static/*
var contentFS embed.FS

const maxFormBytes = 1 << 20

// FanService provides fan readings and applies speed changes.
type FanService interface {
	Fans(ctx context.Context) (ilo.Fans, error)
	Apply(ctx context.Context, speeds map[string]int) (ilo.Fans, error)
}

type server struct {
	service     FanService
	minFanSpeed int
	iloURL      string
	authUser    string
	authPass    string
	templates   *template.Template
	static      http.Handler
}

type indexData struct {
	ILOURL string
	Panel  fanPanelData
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
func NewHandler(cfg config.Config, service FanService) (http.Handler, error) {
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
		minFanSpeed: cfg.MinFanSpeed,
		iloURL:      iloURL(cfg.Host),
		authUser:    cfg.BasicAuthUser,
		authPass:    cfg.BasicAuthPassword,
		templates:   tmpl,
		static:      http.StripPrefix("/static/", http.FileServerFS(staticFS)),
	}

	mux := http.NewServeMux()
	mux.HandleFunc("GET /{$}", s.handleIndex)
	mux.HandleFunc("POST /_ui/fans", s.handleApply)
	mux.HandleFunc("GET /_ui/readings", s.handleReadings)
	mux.Handle("GET /static/", cacheStatic(s.static))

	var handler http.Handler = mux
	handler = securityHeaders(handler)
	handler = s.requireBasicAuth(handler)
	return handler, nil
}

func (s *server) handleIndex(w http.ResponseWriter, r *http.Request) {
	current, err := s.service.Fans(r.Context())
	panel := s.buildPanel(current)
	if err != nil {
		panel.Error = err.Error()
	}
	s.render(w, r, "index", indexData{ILOURL: s.iloURL, Panel: panel})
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

func parseSpeeds(r *http.Request) (map[string]int, error) {
	if err := r.ParseForm(); err != nil {
		return nil, fmt.Errorf("parse form: %w", err)
	}

	speeds := make(map[string]int)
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
		speeds[name] = speed
	}
	if len(speeds) == 0 {
		return nil, errors.New("no fan speeds submitted")
	}
	return speeds, nil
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

package main

import (
	"net/http"

	"ilo-fan-webui/internal/config"
	"ilo-fan-webui/internal/web"
)

// routes builds the HTTP handler for the application.
func routes(cfg config.Config, service web.FanService) (http.Handler, error) {
	return web.NewHandler(cfg, service)
}

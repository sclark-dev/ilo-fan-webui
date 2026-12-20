// SPDX-FileCopyrightText: 2026 Shane Clark
// SPDX-License-Identifier: AGPL-3.0-or-later

package main

import (
	"net/http"

	"ilo-fan-webui/internal/config"
	"ilo-fan-webui/internal/web"
)

// routes builds the HTTP handler for the application.
func routes(cfg config.Config, service web.FanService, store web.PresetStore) (http.Handler, error) {
	return web.NewHandler(cfg, service, store)
}

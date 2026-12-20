# AGENTS.md

## Project Overview

`ilo-fan-webui` is a Go web application for managing fan speeds on HPE ProLiant
Gen8/Gen9 servers running patched iLO 4 firmware from
[kendallgoto/ilo4_unlock](https://github.com/kendallgoto/ilo4_unlock).

It is a Go reimplementation of
[alex3025/ilo-fans-controller](https://github.com/alex3025/ilo-fans-controller)
(originally a single PHP script). Use the PHP project as the behavioral
reference for features, API shape, and UI behavior; use Go idioms and the
existing structure of this repo for implementation.

## How Fan Control Works

- **Read fan speeds/status**: query the iLO 4 REST API over HTTPS (typically
  with the `Remote Console Access` privilege). The PHP reference uses
  `/redfish/v1/Chassis/1/Thermal` / legacy `/rest/v1/...` style endpoints.
- **Set fan speeds**: connect to the patched iLO SSH interface and issue the
  unlocked `fan` commands (e.g. `fan p <N> ...`, `fan pid ...`). The patch is
  required; stock firmware does not expose these commands.
- Only iLO 4 (Gen8/Gen9) with the patch is supported. Do not target iLO 5+.
- Self-signed TLS certificates are normal on iLO; support insecure TLS
  explicitly/configurably rather than failing on cert validation.
- Fan control can overheat a physical server. Avoid changing default safety
  behavior, minimum speeds, or shutdown/critical thresholds without good
  reason.

## Current State

The initial Go port is complete:

- `main.go` — CLI entrypoint using `github.com/urfave/cli/v3`; calls `run`.
- `run.go` — loads config, builds clients, serves HTTP, and shuts down cleanly.
- `routes.go` — builds the HTTP handler from `internal/web`.
- `internal/config` — environment configuration loading.
- `internal/ilo` — Redfish thermal client and SSH command runner.
- `internal/fans` — fan speed service with convergence polling.
- `internal/presets` — JSON preset store with atomic writes and updates.
- `internal/web` — embedded templates/assets, HTMX handlers, basic auth, and
  PHP-compatible JSON API (`/?api=fans`, `/?api=presets`, `POST /`).
- `healthcheck.go` — `healthcheck` subcommand and `/healthz` probe helper.
- `Dockerfile`, `.dockerignore`, `docker-compose.yaml` — multi-arch distroless
  image for `linux/amd64` and `linux/arm64`, plus hardened compose setup.
- `.gitea/workflows/publish.yaml` — Gitea Actions test and image publish
  workflow.
- `.github/workflows/publish.yaml` — GitHub Actions test and GHCR image publish
  workflow (publishes to `ghcr.io/${{ github.repository }}`).

Keep root files in `package main` and put reusable code in `internal/`
packages.

## Build and Test

- Go version: see `go.mod` (currently Go 1.27).
- Module name: `ilo-fan-webui`.
- Build: `go build ./...`
- Vet: `go vet ./...`
- Test: `go test ./...`
- Format: `gofmt -w .`

Run `go test -race ./...`, `go vet ./...`, and `go build ./...` before
finishing changes. Add table-driven unit tests for new logic using fakes and
local test servers rather than a live iLO.

## Conventions

- Use the standard library where practical. Current dependencies are
  `github.com/urfave/cli/v3` and `golang.org/x/crypto/ssh`; prefer focused
  modules over large frameworks. Pico CSS and HTMX are vendored in
  `internal/web/static`.
- Keep the PHP-compatible JSON API shapes: `GET /?api=fans`,
  `GET /?api=presets`, and `POST /` with `action` `fans` or `presets`.
  Document new env vars and endpoints in README when added.
- Presets persist to a JSON file on disk with a configurable path. Use
  `presets.Store.Update` for read-modify-write changes.
- Use Conventional Commits 1.0.0 for commit messages.
- The project is licensed under `AGPL-3.0-or-later`. Keep new dependencies
  and vendored assets compatible with that license.
- Source files start with SPDX headers:
  `SPDX-FileCopyrightText: 2026 Shane Clark` and
  `SPDX-License-Identifier: AGPL-3.0-or-later`. Leave the existing headers on
  vendored assets untouched.
- Keep the image distroless and non-root. The healthcheck runs
  `/ilo-fan-webui healthcheck` because the image has no shell or curl.
- The image registry is `ghcr.io/sclark-dev/ilo-fan-webui`. Build
  multi-arch images with `docker buildx` for `linux/amd64,linux/arm64`.
- The Gitea workflow logs in with `REGISTRY_USERNAME` and `REGISTRY_TOKEN`
  secrets. Use a `write:package` access token because `GITEA_TOKEN` cannot
  push to the container registry yet.
- The GitHub workflow publishes to GHCR using the built-in `GITHUB_TOKEN`
  with `packages: write` permission.
- Never hardcode or log iLO credentials, and never commit `.env` or preset
  files containing secrets. `.env` is gitignored.
- Treat iLO responses as untrusted input: validate JSON, cap response sizes,
  set HTTP timeouts, and avoid passing user input directly into SSH commands
  (use whitelisted subcommands/parameters).
- Commit only source changes; `.idea/` is partially gitignored and should not
  be modified.

## Repository Layout

- `main.go`, `run.go`, `routes.go`, `healthcheck.go` — entrypoint, startup,
  routing, and healthcheck command.
- `internal/config`, `internal/ilo`, `internal/fans`, `internal/presets`,
  `internal/web` — packages with unit tests.
- `internal/web/templates`, `internal/web/static` — embedded UI templates,
  vendored Pico CSS/HTMX, and custom CSS/JS.
- `Dockerfile`, `.dockerignore`, `docker-compose.yaml`,
  `.gitea/workflows/publish.yaml`, `.github/workflows/publish.yaml` — container
  build, deployment, and CI.
- `LICENSE` — GNU Affero General Public License v3.0 text.

## References

- `alex3025/ilo-fans-controller`: PHP reference implementation and README/API
  documentation.
- `kendallgoto/ilo4_unlock`: patched iLO 4 firmware and `fan` command
  documentation. Firmware patching itself is out of scope for this project.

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

Core packages are in place; the web layer is next:

- `main.go` — CLI entrypoint using `github.com/urfave/cli/v3`; calls `run`.
- `run.go` — startup action; currently a no-op.
- `routes.go` — placeholder for HTTP route definitions.
- `internal/config` — environment configuration loading.
- `internal/ilo` — Redfish thermal client and SSH command runner.
- `internal/fans` — fan speed service with convergence polling.
- `internal/presets` — JSON preset store with atomic writes.

Keep root files in `package main` and put reusable code in `internal/`
packages.

## Build and Test

- Go version: see `go.mod` (currently Go 1.27).
- Module name: `ilo-fan-webui`.
- Build: `go build ./...`
- Vet: `go vet ./...`
- Test: `go test ./...`
- Format: `gofmt -w .`

Run `go test ./...` and `go build ./...` before finishing changes once the
project compiles. There is no test suite yet; add table-driven unit tests for
new logic (config parsing, preset storage, iLO REST/SSH clients, API handlers)
using fakes/mocks rather than a live iLO.

## Conventions

- Use the standard library where practical. The only current dependency is
  `github.com/urfave/cli/v3`; prefer adding well-maintained, focused modules
  over large frameworks.
- Follow the PHP reference's environment-variable configuration style
  (`ILO_HOST`, `ILO_USERNAME`, `ILO_PASSWORD`, etc.) and simple JSON API
  endpoints (`/api/fans`, `/api/presets` or equivalent) unless requirements
  say otherwise. Document new env vars and endpoints in README when added.
- Presets should persist to a JSON file on disk with a configurable path;
  handle missing/unwritable files gracefully and report clear errors.
- Never hardcode or log iLO credentials, and never commit `.env` or preset
  files containing secrets. `.env` is gitignored.
- Treat iLO responses as untrusted input: validate JSON, cap response sizes,
  set HTTP timeouts, and avoid passing user input directly into SSH commands
  (use whitelisted subcommands/parameters).
- Commit only source changes; `.idea/` is partially gitignored and should not
  be modified.

## Repository Layout

- `main.go`, `run.go`, `routes.go` — application entrypoint, startup, routing.
- `internal/config`, `internal/ilo`, `internal/fans`, `internal/presets` —
  backend packages with unit tests.
- Future code: `internal/web` handlers, templates, and static assets.

## References

- `alex3025/ilo-fans-controller`: PHP reference implementation and README/API
  documentation.
- `kendallgoto/ilo4_unlock`: patched iLO 4 firmware and `fan` command
  documentation. Firmware patching itself is out of scope for this project.

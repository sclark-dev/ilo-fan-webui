# iLO Fans Controller

`ilo-fan-webui` is a small web app for controlling server fan speeds on HPE
ProLiant Gen8 and Gen9 servers.

It works with patched iLO 4 firmware from
[kendallgoto/ilo4_unlock](https://github.com/kendallgoto/ilo4_unlock). It reads
fan speeds from the iLO REST API and sets speeds through the patched iLO SSH
interface.

The project is a Go port of
[alex3025/ilo-fans-controller](https://github.com/alex3025/ilo-fans-controller).

## Requirements

- Patched iLO 4 firmware (v2.77 is the recommended upstream version).
- An iLO user with REST API and SSH access.
- Go 1.27 or newer to build from source.
- Network access to iLO over HTTPS and SSH (port 22).

The app does not patch firmware. See the
[ilo4_unlock README](https://github.com/kendallgoto/ilo4_unlock) for patch
instructions.

## Quick Start

Set the required environment variables and start the app:

```sh
export ILO_HOST='192.168.1.69'
export ILO_USERNAME='your-ilo-username'
export ILO_PASSWORD='your-ilo-password'
go run .
```

Open `http://localhost:8080` in a browser.

To build a binary:

```sh
go build -o ilo-fan-webui .
./ilo-fan-webui
```

## Docker

Images are published at `ghcr.io/sclark-dev/ilo-fan-webui` for
`linux/amd64` and `linux/arm64`.

The image uses the distroless static base image. It runs as UID 65532, has no
shell, and includes a built-in healthcheck that runs `/ilo-fan-webui healthcheck`
against `/healthz`.

### Run with Docker Compose

`docker-compose.yaml` reads the required credentials from your shell or a
`.env` file:

```sh
export ILO_HOST='192.168.1.69'
export ILO_USERNAME='your-ilo-username'
export ILO_PASSWORD='your-ilo-password'
docker compose up -d
```

The compose file mounts a named volume at `/data` for `presets.json`, runs the
container read-only, drops all capabilities, and publishes port `8080`. Log in
to the registry first if it requires authentication:

```sh
docker login ghcr.io
```

### Run with Docker directly

```sh
docker volume create ilo-fan-webui-presets
docker run -d --name ilo-fan-webui --restart unless-stopped \
  -p 8080:8080 \
  -e ILO_HOST='192.168.1.69' \
  -e ILO_USERNAME='your-ilo-username' \
  -e ILO_PASSWORD='your-ilo-password' \
  -v ilo-fan-webui-presets:/data \
  --read-only --cap-drop ALL --security-opt no-new-privileges:true \
  ghcr.io/sclark-dev/ilo-fan-webui:latest
```

### Build the image

The Dockerfile cross-compiles Go on the build host, so building the `arm64`
image does not need QEMU.

```sh
# Local single-platform test build
docker buildx build --platform linux/amd64 -t ilo-fan-webui:dev --load .

# Multi-architecture build and push
docker buildx build \
  --platform linux/amd64,linux/arm64 \
  -t ghcr.io/sclark-dev/ilo-fan-webui:latest \
  --push .
```

A multi-platform build cannot use `--load` with the default Docker image
store. Push it or export it to another output.

### Gitea Actions

`.gitea/workflows/publish.yaml` runs the tests and publishes the multi-arch
image to the Gitea registry. It runs on pushes to `main`, on `v*` tags, and on
manual dispatch.

The publish job needs:

- Repository Actions enabled and a runner with Docker and Buildx.
- Repository secrets `REGISTRY_USERNAME` and `REGISTRY_TOKEN`. Use a Gitea
  access token with the `write:package` scope. The workflow uses these because
  Gitea's automatic `GITEA_TOKEN` cannot log in to the container registry yet.
- Network access from the runner to `ghcr.io` for registry pushes.

### GitHub Actions

`.github/workflows/publish.yaml` runs the same tests and publishes the
multi-arch image to GitHub Container Registry (GHCR). It runs on pushes to
`main`, on `v*` tags, and on manual dispatch.

It uses the workflow's built-in `GITHUB_TOKEN` with `packages: write`
permission and publishes under `ghcr.io/${{ github.repository }}`. For this
repository that is `ghcr.io/sclark-dev/ilo-fan-webui`.

The Gitea workflow builds the Gitea image, so `docker-compose.yaml` defaults to
the Gitea registry image. To use the GHCR copy, change its `image:` value or pull
it directly:

```sh
docker pull ghcr.io/sclark-dev/ilo-fan-webui:latest
```

GHCR packages are private by default. Change the package visibility in the
GitHub package settings if you need public pulls.

## Configuration

All settings use environment variables.

| Variable              | Required | Default         | Description                                                         |
| --------------------- | -------- | --------------- | ------------------------------------------------------------------- |
| `ILO_HOST`            | Yes      | —               | iLO hostname or IP address.                                         |
| `ILO_USERNAME`        | Yes      | —               | iLO username.                                                       |
| `ILO_PASSWORD`        | Yes      | —               | iLO password.                                                       |
| `MINIMUM_FAN_SPEED`   | No       | `10`            | Lowest allowed fan percentage (0–100).                              |
| `LISTEN_ADDR`         | No       | `:8080`         | Address for the web server to listen on.                            |
| `PRESETS_FILE`        | No       | `presets.json`  | Path to the JSON file that stores presets.                          |
| `ILO_INSECURE_TLS`    | No       | `true`          | Skip TLS certificate checks for iLO's self-signed cert.             |
| `BASIC_AUTH_USER`     | No       | —               | Enables HTTP Basic Auth when set with a password.                   |
| `BASIC_AUTH_PASSWORD` | No       | —               | Enables HTTP Basic Auth when set with a username.                   |
| `HEALTHCHECK_URL`     | No       | —               | URL for the `healthcheck` command; defaults to `/healthz` on `LISTEN_ADDR`. |

Set `ILO_INSECURE_TLS=false` only when iLO uses a certificate your system
trusts.

## Web Interface

The dashboard has three main areas:

- **Presets** — Click a preset to fill the fan controls. Enter a name and click
  **Save preset** to store the current slider values. Click **×** to delete a
  preset. The default presets are Silent Mode (15%), Normal Mode (50%), and
  Turbo Mode (100%).
- **Fans** — Use each slider or number field to choose a speed for a fan.
  Enable **Edit all** to move every fan together. Click **Reset** to restore a
  fan to its value when the panel loaded.
- **Set speeds** — Send the chosen speeds to iLO. The button waits until iLO
  reports the new readings. The page shows the elapsed time or an error.

Current fan readings refresh every 5 seconds. The theme button cycles through
System, Light, and Dark.

The app shows errors from iLO or SSH in a banner. It does not change the
minimum speed, so avoid values that leave the server without enough cooling.

## HTTP API

The JSON API matches the endpoints from `alex3025/ilo-fans-controller`. Success
response bodies use the same JSON shapes. Errors return 4xx or 5xx status codes
with a text body instead of the PHP app's 200 responses.

### Get fan readings

`GET /?api=fans`

```sh
curl 'http://localhost:8080/?api=fans'
```

```json
{"Fan 1":35,"Fan 2":42}
```

Returns `[]` when iLO reports no fans.

### Get presets

`GET /?api=presets`

```sh
curl 'http://localhost:8080/?api=presets'
```

```json
[{"name":"Silent Mode","speeds":[15]},{"name":"Normal Mode","speeds":[50]},{"name":"Turbo Mode","speeds":[100]}]
```

### Set fan speeds

`POST /` with a JSON body.

Set all fans to one percentage:

```sh
curl -X POST http://localhost:8080/ \
  -H 'Content-Type: application/json' \
  -d '{"action":"fans","fans":50}'
```

Set fans by name:

```sh
curl -X POST http://localhost:8080/ \
  -H 'Content-Type: application/json' \
  -d '{"action":"fans","fans":{"Fan 1":20,"Fan 2":30}}'
```

The response is the updated fan map.

### Save presets

`POST /` with a JSON body:

```sh
curl -X POST http://localhost:8080/ \
  -H 'Content-Type: application/json' \
  -d '{"action":"presets","presets":[{"name":"Quiet","speeds":[20]}]}'
```

The response is the saved preset array. A preset with one speed applies to all
fans. A preset with several speeds maps to fans in iLO order.

### Health check

`GET /healthz` returns `200 ok` without authentication. The container
healthcheck runs:

```sh
ilo-fan-webui healthcheck
```

It checks `/healthz` on `LISTEN_ADDR` unless `HEALTHCHECK_URL` is set.

## Development

Run checks from the repository root:

```sh
gofmt -w .
go vet ./...
go test -race ./...
```

Packages:

- `internal/config` loads environment settings.
- `internal/ilo` reads the Redfish thermal endpoint and runs SSH commands.
- `internal/fans` builds fan commands and polls until readings match.
- `internal/presets` stores presets in a JSON file with atomic writes.
- `internal/web` serves templates, static assets, HTMX endpoints, and the API.

Tests use fakes and local test servers. They do not need a live iLO.

## License

Licensed under the GNU Affero General Public License v3.0 or later
(`AGPL-3.0-or-later`). See [LICENSE](LICENSE) for the full license text.

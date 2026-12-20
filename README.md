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

## Configuration

All settings use environment variables.

| Variable              | Required | Default         | Description                                                  |
| --------------------- | -------- | --------------- | ------------------------------------------------------------ |
| `ILO_HOST`            | Yes      | —               | iLO hostname or IP address.                                  |
| `ILO_USERNAME`        | Yes      | —               | iLO username.                                                |
| `ILO_PASSWORD`        | Yes      | —               | iLO password.                                                |
| `MINIMUM_FAN_SPEED`   | No       | `10`            | Lowest allowed fan percentage (0–100).                       |
| `LISTEN_ADDR`         | No       | `:8080`         | Address for the web server to listen on.                     |
| `PRESETS_FILE`        | No       | `presets.json`  | Path to the JSON file that stores presets.                   |
| `ILO_INSECURE_TLS`    | No       | `true`          | Skip TLS certificate checks for iLO's self-signed cert.      |
| `BASIC_AUTH_USER`     | No       | —               | Enables HTTP Basic Auth when set with a password.            |
| `BASIC_AUTH_PASSWORD` | No       | —               | Enables HTTP Basic Auth when set with a username.            |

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

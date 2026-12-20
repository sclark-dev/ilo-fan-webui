# syntax=docker/dockerfile:1
# SPDX-FileCopyrightText: 2026 Shane Clark
# SPDX-License-Identifier: AGPL-3.0-or-later

FROM --platform=$BUILDPLATFORM golang:1.27-alpine AS build

WORKDIR /src

COPY go.mod go.sum ./
RUN --mount=type=cache,target=/go/pkg/mod go mod download

COPY . .

ARG TARGETOS
ARG TARGETARCH

RUN --mount=type=cache,target=/go/pkg/mod \
    --mount=type=cache,target=/root/.cache/go-build \
    CGO_ENABLED=0 GOOS=$TARGETOS GOARCH=$TARGETARCH \
    go build -trimpath -ldflags="-s -w" -o /out/ilo-fan-webui . \
    && mkdir -p /out/data \
    && chown 65532:65532 /out/data

FROM gcr.io/distroless/static-debian12:nonroot

COPY --from=build --chown=65532:65532 /out/ilo-fan-webui /ilo-fan-webui
COPY --from=build --chown=65532:65532 /out/data /data

WORKDIR /data
ENV PRESETS_FILE=/data/presets.json
EXPOSE 8080
USER 65532:65532

HEALTHCHECK --interval=30s --timeout=5s --start-period=5s --retries=3 \
    CMD ["/ilo-fan-webui", "healthcheck"]

ENTRYPOINT ["/ilo-fan-webui"]

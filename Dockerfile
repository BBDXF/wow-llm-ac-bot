# syntax=docker/dockerfile:1
# Builds just the gateway (this repo) -- NOT AzerothCore itself. Run this
# alongside a separately-managed worldserver/authserver (see
# docs/repos.md); a combined "whole stack in one image" build is a
# follow-up, tracked separately, since it requires publishing a Docker
# image from the AzerothCore-portable-builds repo first (that repo
# currently only produces a 30-day-expiring CI build artifact, no image).
FROM golang:1.25-alpine AS build
WORKDIR /src
COPY go.mod go.sum ./
RUN go mod download
COPY . .
RUN CGO_ENABLED=0 go build -o /out/gateway ./cmd/gateway

FROM gcr.io/distroless/static-debian12:nonroot
COPY --from=build /out/gateway /usr/local/bin/gateway
# config.yaml is expected to be bind-mounted in at runtime (it contains no
# secrets -- those go through environment variables, see config.example.yaml
# and deploy/deploy.md). -config is omitted here on purpose so the image
# still runs with built-in defaults if nothing is mounted.
ENTRYPOINT ["/usr/local/bin/gateway"]
EXPOSE 8787 8788 8789

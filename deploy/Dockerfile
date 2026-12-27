# syntax=docker/dockerfile:1
# Production image: static binary + ffprobe. Multi-arch: Go cross-compiles on the build
# machine ($BUILDPLATFORM) for the target ($TARGETOS/$TARGETARCH), no emulation needed.
FROM --platform=$BUILDPLATFORM golang:1.26-alpine AS build
WORKDIR /src
ENV GOTOOLCHAIN=local
COPY go.mod go.sum ./
RUN go mod download
COPY . .
ARG VERSION=dev
# htmx is served to every browser: the pinned file must match its checksum.
RUN test -s internal/web/views/static/htmx.min.js \
 || wget -qO internal/web/views/static/htmx.min.js https://unpkg.com/htmx.org@2.0.4/dist/htmx.min.js; \
 echo "e209dda5c8235479f3166defc7750e1dbcd5a5c1808b7792fc2e6733768fb447  internal/web/views/static/htmx.min.js" | sha256sum -c -
ARG TARGETOS=linux
ARG TARGETARCH=amd64
# arrgo's TMDB key comes from a BuildKit secret (not stored in the image history):
#   docker build --secret id=tmdb_api_key,env=TMDB_API_KEY ...   (optional)
RUN --mount=type=secret,id=tmdb_api_key,required=false \
    TMDB_KEY="$(cat /run/secrets/tmdb_api_key 2>/dev/null || true)" \
 && go tool templ generate \
 && CGO_ENABLED=0 GOOS=$TARGETOS GOARCH=$TARGETARCH go build -trimpath \
    -ldflags="-s -w -X main.version=${VERSION} -X github.com/macklus/arrgo/internal/app.DefaultTMDBKey=${TMDB_KEY}" \
    -o /arrgo ./cmd/arrgo

FROM alpine:3.22
# ffprobe verifies real qualities; yt-dlp for YouTube; bash for `docker exec -it arrgo bash`.
RUN apk add --no-cache ffmpeg ca-certificates tzdata yt-dlp bash
COPY --from=build /arrgo /usr/local/bin/arrgo
# Not root: arrgo unpacks and probes files from the internet. 1000:1000 owns the volumes
# (new named volumes copy this ownership); compose's `user:` (PUID:PGID) may pick another.
RUN mkdir -p /config /data && chown 1000:1000 /config /data
USER 1000:1000
ENV ARRGO_CONFIG=/config/config.yaml HOME=/config
VOLUME ["/config", "/data"]
EXPOSE 7890
# No HEALTHCHECK: a periodic probe makes dockerd write the container state every time, which
# keeps NAS disks from spinning down. /api/v1/health is there for external monitors.
ENTRYPOINT ["arrgo"]

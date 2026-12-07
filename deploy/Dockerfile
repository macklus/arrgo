# Production image: static binary + ffprobe. Multi-arch: Go cross-compiles on the build
# machine ($BUILDPLATFORM) for the target ($TARGETOS/$TARGETARCH), no emulation needed.
FROM --platform=$BUILDPLATFORM golang:1.26-alpine AS build
WORKDIR /src
ENV GOTOOLCHAIN=local
COPY go.mod go.sum ./
RUN go mod download
COPY . .
ARG VERSION=dev
RUN test -s internal/web/views/static/htmx.min.js \
 || wget -qO internal/web/views/static/htmx.min.js https://unpkg.com/htmx.org@2.0.4/dist/htmx.min.js
ARG TARGETOS=linux
ARG TARGETARCH=amd64
RUN go tool templ generate \
 && CGO_ENABLED=0 GOOS=$TARGETOS GOARCH=$TARGETARCH go build -trimpath -ldflags="-s -w -X main.version=${VERSION}" -o /arrgo ./cmd/arrgo

FROM alpine:3.22
RUN apk add --no-cache ffmpeg ca-certificates tzdata   # ffprobe verifies real qualities
COPY --from=build /arrgo /usr/local/bin/arrgo
ENV ARRGO_CONFIG=/config/config.yaml
VOLUME ["/config", "/data"]
EXPOSE 7878
HEALTHCHECK --interval=60s --timeout=5s CMD wget -qO- http://127.0.0.1:7878/api/v1/health >/dev/null || exit 1
ENTRYPOINT ["arrgo"]

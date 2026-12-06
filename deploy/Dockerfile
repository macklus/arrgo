FROM golang:1.24-alpine AS build
WORKDIR /src
COPY go.mod go.sum ./
RUN go mod download
COPY . .
RUN go tool templ generate && CGO_ENABLED=0 go build -trimpath -ldflags="-s -w" -o /arrgo ./cmd/arrgo

FROM alpine:3.20
RUN apk add --no-cache ffmpeg ca-certificates tzdata   # ffprobe para verificar calidades
COPY --from=build /arrgo /usr/local/bin/arrgo
VOLUME ["/config", "/data"]
EXPOSE 7878
ENTRYPOINT ["arrgo"]

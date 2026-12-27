SHELL := /bin/bash
COMPOSE := docker compose

.DEFAULT_GOAL := help
.PHONY: help up clean stack down shell it logs generate assets check test build bundle run restart reload

help: ## list targets
	@grep -E '^[a-z]+:.*##' $(MAKEFILE_LIST) | awk -F':.*## ' '{printf "  %-10s %s\n", $$1, $$2}'

# --- host -------------------------------------------------------------------

# The dev container runs as root: give generated files back to the host user.
OWNER := $(shell id -u):$(shell id -g)
FIXPERMS = $(COMPOSE) exec -T arrgo chown -R $(OWNER) /src

up: ## start everything, open a shell in arrgo, stop everything on exit
	$(COMPOSE) up -d --build && $(COMPOSE) exec arrgo bash; $(FIXPERMS); $(COMPOSE) down

clean: ## remove containers, volumes, local images and artifacts: start from scratch
	$(COMPOSE) down -v --rmi local --remove-orphans
	rm -rf bin
	find . -name '*_templ.go' -delete

stack: ## start everything in the background (non-interactive)
	$(COMPOSE) up -d --build

down: ## stop everything, keep volumes
	$(COMPOSE) down

shell: ## shell in arrgo with the stack already running
	$(COMPOSE) exec arrgo bash

logs: ## follow the log of the arrgo started by the dev container
	$(COMPOSE) logs -f arrgo

it: ## integration tests inside the container against the stack
	ARRGO_AUTOSTART=0 $(COMPOSE) up -d --build && $(COMPOSE) exec -T arrgo make check && $(COMPOSE) exec -T arrgo go test -count=1 -tags=integration ./...; status=$$?; $(FIXPERMS); $(COMPOSE) down; exit $$status

# --- inside the container (or on the host if it has Go) ------------------------

generate: ## generate templ views
	go tool templ generate

HTMX := internal/web/views/static/htmx.min.js

assets: $(HTMX) ## download pinned htmx

HTMX_SHA256 := e209dda5c8235479f3166defc7750e1dbcd5a5c1808b7792fc2e6733768fb447

$(HTMX):
	curl -sSfL -o $@.tmp https://unpkg.com/htmx.org@2.0.4/dist/htmx.min.js
	echo "$(HTMX_SHA256)  $@.tmp" | sha256sum -c - && mv $@.tmp $@

check: generate assets ## gofmt + vet + tests
	@test -z "$$(gofmt -l cmd internal | grep -v '_templ.go')" || (gofmt -l cmd internal | grep -v '_templ.go'; echo "gofmt: unformatted files"; exit 1)
	go vet ./...
	go test ./...
	@deploy/bundle.sh ghcr.io/macklus/arrgo:check check bin >/dev/null && rm -f bin/arrgo-deploy-check.tar.gz

test: generate ## unit tests only
	go test ./...

build: generate assets ## static binary in bin/arrgo
	go build -trimpath -ldflags="-s -w -X github.com/macklus/arrgo/internal/app.DefaultTMDBKey=$(TMDB_API_KEY)" -o bin/arrgo ./cmd/arrgo

IMAGE ?= ghcr.io/macklus/arrgo:latest
VERSION ?= latest

bundle: ## deployment bundle of a published image in bin/ (IMAGE=… VERSION=…), as CI attaches it
	deploy/bundle.sh $(IMAGE) $(VERSION) bin

restart: ## inside the dev container: rebuild and restart the running arrgo
	pkill -x arrgo-dev || true

reload: ## inside the dev container: apply what changed (static: nothing; views/code: rebuild + restart)
	deploy/dev/reload.sh

run: generate assets ## run arrgo with config.dev.yaml on :7890
	go run ./cmd/arrgo -config $${ARRGO_CONFIG:-./config.dev.yaml}

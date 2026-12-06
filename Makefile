SHELL := /bin/bash
COMPOSE := docker compose

.DEFAULT_GOAL := help
.PHONY: help up clean stack down shell it generate assets check test build run

help: ## list targets
	@grep -E '^[a-z]+:.*##' $(MAKEFILE_LIST) | awk -F':.*## ' '{printf "  %-10s %s\n", $$1, $$2}'

# --- host -------------------------------------------------------------------

up: ## start everything, open a shell in arrgo, stop everything on exit
	$(COMPOSE) up -d --build && $(COMPOSE) exec arrgo bash; $(COMPOSE) down

clean: ## remove containers, volumes, local images and artifacts: start from scratch
	$(COMPOSE) down -v --rmi local --remove-orphans
	rm -rf bin tmp
	find . -name '*_templ.go' -delete

stack: ## start everything in the background (non-interactive)
	$(COMPOSE) up -d --build

down: ## stop everything, keep volumes
	$(COMPOSE) down

shell: ## shell in arrgo with the stack already running
	$(COMPOSE) exec arrgo bash

it: ## integration tests inside the container against the stack
	$(COMPOSE) up -d --build && $(COMPOSE) exec -T arrgo make check && $(COMPOSE) exec -T arrgo go test -tags=integration ./...; status=$$?; $(COMPOSE) down; exit $$status

# --- inside the container (or on the host if it has Go) ------------------------

generate: ## generate templ views
	go tool templ generate

assets: ## download pinned htmx
	curl -sSfL -o internal/web/views/static/htmx.min.js https://unpkg.com/htmx.org@2.0.4/dist/htmx.min.js

check: generate ## gofmt + vet + tests
	@test -z "$$(gofmt -l . | grep -v '_templ.go')" || (gofmt -l . | grep -v '_templ.go'; echo "gofmt: unformatted files"; exit 1)
	go vet ./...
	go test ./...

test: generate ## unit tests only
	go test ./...

build: generate ## static binary in bin/arrgo
	go build -trimpath -ldflags="-s -w" -o bin/arrgo ./cmd/arrgo

run: generate ## run arrgo with config.dev.yaml on :7878
	go run ./cmd/arrgo -config $${ARRGO_CONFIG:-./config.dev.yaml}

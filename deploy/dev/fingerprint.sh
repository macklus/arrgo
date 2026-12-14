#!/usr/bin/env bash
# Prints one hash per part of arrgo, so reload.sh can tell what changed since the running build:
#   static  CSS, JS and images (served from /src in the dev container: no restart needed)
#   web     templ views (templ generate + rebuild)
#   api     Go code, SQL migrations, go.mod/go.sum and config.dev.yaml (rebuild)
# Tests and generated *_templ.go files are left out: they never need a restart.
set -euo pipefail
export LC_ALL=C   # same file order (and hashes) everywhere
cd "${1:-/src}"
hash() { sort -z | xargs -0r sha1sum | sha1sum | cut -c1-40; }
echo "static $(find internal/web/views/static -type f -print0 | hash)"
echo "web $(find internal -type f -name '*.templ' -print0 | hash)"
echo "api $({ find cmd internal -type f \( -name '*.go' -o -name '*.sql' \) ! -name '*_test.go' ! -name '*_templ.go' -print0
	printf '%s\0' go.mod go.sum config.dev.yaml; } | hash)"

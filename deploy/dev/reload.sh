#!/usr/bin/env bash
# Inside the dev container: applies what changed since the running arrgo was built, restarting
# only what needs it.
#   static (CSS, JS, images)  nothing to restart: served from /src, refresh the browser
#   web (templ views)         templ generate + rebuild + restart
#   api (Go, SQL, config)     rebuild + restart
# The build runs first: if it fails, the running arrgo is left alone.
# Usage: reload.sh [--force]   (--force rebuilds and restarts even when nothing changed)
set -euo pipefail
cd /src
built=/tmp/arrgo-dev.built   # written by arrgo-dev.sh after each successful build
log=/config/logs/arrgo-dev.log
force=0
[ "${1:-}" = "--force" ] && force=1

if [ "${ARRGO_AUTOSTART:-1}" != "1" ]; then
  echo "reload: arrgo is not started in this container (ARRGO_AUTOSTART=0)"; exit 1
fi
if ! pgrep -x arrgo-dev >/dev/null; then
  echo "reload: arrgo is not running yet (still compiling?): tail -f $log"; exit 1
fi

now=$(deploy/dev/fingerprint.sh)
changed=()
for part in static web api; do
  if [ ! -f "$built" ] || [ "$(grep "^$part " "$built")" != "$(grep "^$part " <<<"$now")" ]; then
    changed+=("$part")
  fi
done
has() { [[ " ${changed[*]} " == *" $1 "* ]]; }

if [ "$force" = 0 ] && ! has web && ! has api; then
  if has static; then
    echo "reload: static files changed: served from /src, refresh the browser (nothing to restart)"
  else
    echo "reload: nothing changed since the running build"
  fi
  exit 0
fi

parts=()
has static && parts+=("static files")
has web && parts+=("web views")
has api && parts+=("api code")
[ ${#parts[@]} = 0 ] && parts+=("nothing (forced)")
echo "reload: changed: $(IFS=,; echo "${parts[*]}" | sed 's/,/, /g'); building"
if ! { make -s generate assets && go build -o /tmp/arrgo-reload-check ./cmd/arrgo; }; then
  echo "reload: build failed: arrgo keeps running the previous build"; exit 1
fi
rm -f /tmp/arrgo-reload-check

old=$(pgrep -x arrgo-dev)
pkill -x arrgo-dev
# arrgo-dev.sh rebuilds (cached, seconds) and starts it again.
for _ in $(seq 1 120); do
  pid=$(pgrep -x arrgo-dev || true)
  if [ -n "$pid" ] && [ "$pid" != "$old" ] && curl -fsS -o /dev/null http://localhost:7890/api/v1/health; then
    echo "reload: arrgo restarted on :7890"; exit 0
  fi
  sleep 1
done
echo "reload: arrgo did not come back within 2 minutes: tail -f $log"; exit 1

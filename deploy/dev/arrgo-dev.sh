#!/usr/bin/env bash
# Dev container entrypoint: builds arrgo from /src and runs it on :7890 with $ARRGO_CONFIG.
# While it compiles, arrgo-wait answers on :7890 with a progress page. arrgo is rebuilt and
# started again whenever it exits: `reload.sh` inside the container applies what changed (only
# restarting when views or code changed); `make restart` always restarts.
# ARRGO_AUTOSTART=0 only keeps the container alive (used by `make it`).
set -u
cd /src
if [ "${ARRGO_AUTOSTART:-1}" != "1" ]; then
  exec sleep infinity
fi
mkdir -p /config/logs
log=/config/logs/arrgo-dev.log
waiter=""
start_waiter() {
  if [ -z "$waiter" ] && command -v arrgo-wait >/dev/null; then
    arrgo-wait "$log" :7890 & waiter=$!
  fi
}
stop_waiter() {
  if [ -n "$waiter" ]; then
    kill "$waiter" 2>/dev/null; wait "$waiter" 2>/dev/null; waiter=""
  fi
}
while true; do
  start_waiter
  echo "arrgo-dev: building" | tee -a "$log"
  fp=$(deploy/dev/fingerprint.sh)   # taken before the build: edits made while it runs count as changed
  if make generate assets >>"$log" 2>&1 && go build -o /usr/local/bin/arrgo-dev ./cmd/arrgo >>"$log" 2>&1; then
    echo "$fp" >/tmp/arrgo-dev.built   # what reload.sh compares against
    stop_waiter
    echo "arrgo-dev: listening on :7890 (logs in $log)" | tee -a "$log"
    /usr/local/bin/arrgo-dev -config "${ARRGO_CONFIG:-/src/config.dev.yaml}" 2>&1 | tee -a "$log"
    echo "arrgo-dev: exited, restarting" | tee -a "$log"
  else
    echo "arrgo-dev: build failed, see $log; retrying in 10s" | tee -a "$log"
    sleep 7
  fi
  sleep 3
done

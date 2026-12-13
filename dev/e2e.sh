#!/usr/bin/env bash
# Runs the Playwright smoke tests (web/e2e) against bin/hs-panel, which talks
# to the dev Headscale (make dev-up dev-seed) and uses the dev local users.
# Browsers run in the official Playwright image; nothing is installed on the host.
set -euo pipefail
cd "$(dirname "$0")/.."

PW_IMAGE=mcr.microsoft.com/playwright:v1.66.0-noble
data=$(mktemp -d)
log="$data/panel.log"
cleanup() {
  [ -n "${pid:-}" ] && kill "$pid" 2>/dev/null || true
  rm -rf -- "$data"
}
trap cleanup EXIT

HS_PANEL_DATA_DIR="$data" ./bin/hs-panel -config dev/panel.yaml serve >"$log" 2>&1 &
pid=$!
for _ in $(seq 50); do
  curl -fs http://127.0.0.1:8480/healthz >/dev/null 2>&1 && break
  sleep 0.2
done
curl -fs http://127.0.0.1:8480/healthz >/dev/null || { cat "$log"; exit 1; }

docker run --rm --network host --ipc=host -v "$PWD/web:/web" -w /web -e CI=1 \
  "$PW_IMAGE" npx playwright test || { echo "--- panel log"; cat "$log"; exit 1; }

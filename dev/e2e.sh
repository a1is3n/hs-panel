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

# A pending interactive registration ("tailscale up" without a key) for the
# register-node test; the test completes it through the panel.
auth_id="hskey-authreq-$(openssl rand -hex 12)"
node_name="e2e-node-$(openssl rand -hex 3)"
docker exec hs-panel-dev-headscale headscale debug create-node \
  --user bob --name "$node_name" --key "$auth_id" --route 10.77.0.0/16 >/dev/null

docker run --rm --network host --ipc=host -v "$PWD/web:/web" -w /web -e CI=1 \
  -e HS_PANEL_E2E_AUTH_ID="$auth_id" -e HS_PANEL_E2E_NODE="$node_name" \
  "$PW_IMAGE" npx playwright test || { echo "--- panel log"; cat "$log"; exit 1; }

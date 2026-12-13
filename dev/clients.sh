#!/usr/bin/env bash
# Starts / stops real Tailscale clients against the dev Headscale.
#   dev/clients.sh up      register (first run) and connect client-a, client-b (user carol)
#   dev/clients.sh down    stop them (graceful disconnect)
#   dev/clients.sh reset   stop and forget them (volumes and Headscale nodes)
set -euo pipefail
cd "$(dirname "$0")"
C=hs-panel-dev-headscale
compose() { docker compose --profile clients "$@"; }
hs() { docker exec "$C" headscale "$@"; }

case "${1:-}" in
up)
  uid=$(hs users list -o json | python3 -c "import sys,json;print([u['id'] for u in json.load(sys.stdin) if u['name']=='carol'][0])")
  # Short-lived key, only needed for the first registration; never printed.
  HS_DEV_CLIENT_KEY=$(hs preauthkeys create --user "$uid" --reusable --expiration 10m)
  export HS_DEV_CLIENT_KEY
  compose up -d client-a client-b >/dev/null
  online() {
    hs nodes list -o json | python3 -c "import sys,json;print(sum(1 for n in json.load(sys.stdin) if n['given_name'] in ('client-a','client-b') and n.get('online')))"
  }
  wait_online() {
    for _ in $(seq "$1"); do [ "$(online)" = 2 ] && return 0; sleep 1; done
    return 1
  }
  wait_online 30 && { echo "clients online"; exit 0; }
  # After Headscale restarts, a running client may keep retrying with forced
  # TLS on port 443 (the dev Headscale is plain HTTP); a restart clears it.
  docker restart hs-panel-dev-client-a hs-panel-dev-client-b >/dev/null
  wait_online 60 && { echo "clients online (after restart)"; exit 0; }
  echo "clients did not come online" >&2; compose logs --tail 30 client-a client-b >&2; exit 1
  ;;
down)
  compose stop client-a client-b >/dev/null
  ;;
reset)
  compose rm -sf client-a client-b >/dev/null
  docker volume rm -f hs-panel-dev_client-a hs-panel-dev_client-b >/dev/null
  for id in $(hs nodes list -o json | python3 -c "import sys,json;[print(n['id']) for n in json.load(sys.stdin) if n['given_name'] in ('client-a','client-b')]"); do
    hs nodes delete -i "$id" --force >/dev/null
  done
  ;;
*)
  echo "usage: $0 up|down|reset" >&2; exit 2
  ;;
esac

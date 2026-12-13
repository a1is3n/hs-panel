#!/usr/bin/env bash
# Seeds the development Headscale with fake users, nodes and a policy, and creates
# an API key for the panel. Touches only the dev container. Safe to re-run.
set -euo pipefail
cd "$(dirname "$0")"
C=hs-panel-dev-headscale
hs() { docker exec "$C" headscale "$@"; }

for i in $(seq 1 30); do
  hs health >/dev/null 2>&1 && break
  sleep 1
done

for u in alice bob carol svc; do
  hs users list -o json | grep -q "\"name\": \"$u\"" || hs users create "$u" >/dev/null
done

uid() { hs users list -o json | python3 -c "import sys,json;print([u['id'] for u in json.load(sys.stdin) if u['name']=='$1'][0])"; }

# Fake nodes (not real tailscale clients; they always show as offline).
mk() { # user name [route]
  hs nodes list -o json | grep -q "\"given_name\": \"$2\"" && return 0
  local id="hskey-authreq-$(openssl rand -hex 12)"
  hs debug create-node --user "$1" --name "$2" --key "$id" ${3:+--route "$3"} >/dev/null
  hs auth register --auth-id "$id" --user "$1" >/dev/null
}
mk alice alice-laptop
mk alice alice-laptop-old
mk bob   finance-pc01
mk carol warehouse-lpt
mk svc   subnet-router 10.0.0.0/8

# Development policy (policy.mode=database)
docker cp headscale/policy.hujson "$C":/var/lib/headscale/dev-policy.hujson >/dev/null
hs policy set -f /var/lib/headscale/dev-policy.hujson >/dev/null

mkdir -p .secrets
if [ ! -s .secrets/api_key ]; then
  umask 077
  hs apikeys create --expiration 90d > .secrets/api_key
fi
echo "seed done: $(hs nodes list -o json | python3 -c 'import sys,json;print(len(json.load(sys.stdin)))') nodes; API key in dev/.secrets/api_key"

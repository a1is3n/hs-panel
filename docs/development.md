# Development

## Rules

1. Develop and test only against the throwaway Headscale in `dev/`. Never point
   a development build at a production Headscale.
2. Test data is synthetic (`dev/seed.sh`). Do not commit database copies, keys,
   real node names/IPs, or screenshots showing real data.
3. Commits go through `.githooks/pre-commit` (blocks runtime files, runs
   gitleaks). Enable it with `git config core.hooksPath .githooks`.
4. Code, comments, commit messages and docs are in English; UI strings live in
   `web/src/lib/i18n/messages.ts` for every locale.

## Dev Headscale

`dev/docker-compose.yml` runs `headscale/headscale:0.29.8` with ports bound to
localhost only:

| Port | Purpose |
|---|---|
| 127.0.0.1:18080 | HTTP (`/health`, `/version`, tailscale clients) |
| 127.0.0.1:15443 | gRPC, insecure (localhost only) |
| 127.0.0.1:19090 | metrics / debug (debug pages refuse this route) |
| 127.0.0.1:19091 | debug pages through `debug-proxy` (Headscale's network namespace, so requests come from loopback) |

`dev/seed.sh` creates users `alice`, `bob`, `carol`, `svc`, five fake nodes
(registered through `debug create-node` + `auth register`; they never come
online), loads `dev/headscale/policy.hujson` and writes an API key to
`dev/.secrets/api_key` (git-ignored, mode 600).

`make dev-reset` wipes and reseeds.

### Real clients

`dev/clients.sh up` starts two real Tailscale clients (`client-a`, which
advertises `10.77.0.0/16`, and `client-b`) in userspace mode, registered to
user `carol` with a short-lived pre-auth key. They talk only to the dev
Headscale: they sit on the `clients` Docker network, which is `internal` (no
route out), the DERP map has a single unreachable local region and client
logging is off. The dev `server_url` is `http://headscale:8080`, the address
the clients use; from the host Headscale is `http://127.0.0.1:18080`. `dev/clients.sh down` stops them;
`dev/clients.sh reset` also removes their state and their nodes.

`dev/spike/stuck_online.py` is the measurement behind
[stuck-online.md](stuck-online.md).

## Dev panel users

`dev/panel.yaml` uses the `local` provider with `dev/users.yaml`. The
passwords are public and only for local development:

| User | Password | Role |
|---|---|---|
| `dev-admin` | `admin-dev-password` | admin |
| `dev-viewer` | `viewer-dev-password` | viewer |
| `dev-nobody` | `nobody-dev-password` | none (login refused) |

To try a real directory, copy `config.example.yaml` to `config.yaml`
(git-ignored), set `auth.provider: ldap`, and check it with
`hs-panel -config config.yaml auth-check SOMEUSER` before logging in. Real clients for online/offline testing
will be added for the event-history stage.

## Make targets

| Target | What |
|---|---|
| `make test` | Go unit tests (race) + `svelte-check` |
| `make test-integration` | Go tests against the dev Headscale |
| `make test-clients` | `dev/clients.sh up`, then the integration tests including a real client going offline and online |
| `cd web && npm run test:unit` | Unit tests of the UI helpers (HuJSON, diff) with `node --test` |
| `make test-e2e` | Playwright smoke tests (Docker image) against the built panel |
| `make lint` | gofmt, go vet, staticcheck |
| `make build` | UI + static Go binary in `bin/` |
| `make secrets-scan` | gitleaks over history and working tree |

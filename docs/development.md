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
| 127.0.0.1:19090 | metrics / debug |

`dev/seed.sh` creates users `alice`, `bob`, `carol`, `svc`, five fake nodes
(registered through `debug create-node` + `auth register`; they never come
online), loads `dev/headscale/policy.hujson` and writes an API key to
`dev/.secrets/api_key` (git-ignored, mode 600).

`make dev-reset` wipes and reseeds. Real clients for online/offline testing
will be added for the event-history stage.

## Make targets

| Target | What |
|---|---|
| `make test` | Go unit tests (race) + `svelte-check` |
| `make test-integration` | Go tests against the dev Headscale |
| `make lint` | gofmt, go vet, staticcheck |
| `make build` | UI + static Go binary in `bin/` |
| `make secrets-scan` | gitleaks over history and working tree |

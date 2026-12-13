# Architecture

```
Browser ──HTTPS── reverse proxy ── hs-panel (Go binary + embedded SvelteKit SPA)
                                     ├─ gRPC + API key ─► Headscale  (all writes, lists)
                                     ├─ SQLite, read-only ─► Headscale db.sqlite (optional)
                                     ├─ own SQLite (panel.db): sessions, audit log (events, policy history planned)
                                     └─ auth provider: LDAP / local (OIDC planned)
```

## Components

| Package | Role |
|---|---|
| `cmd/hs-panel` | CLI: `serve`, `health`, `nodes`, `auth-check`, `hash-password`, `version` |
| `internal/config` | YAML config + environment overrides; secrets from file/env only |
| `internal/headscale` | gRPC client wrapper (bearer API key), `/version` lookup, health |
| `internal/hsdb` | Read-only access to Headscale's SQLite (`mode=ro`, `query_only`): node host info (OS, client version, endpoints) not exposed by gRPC |
| `internal/auth` | Provider interface, LDAP and local providers, role mapping, login throttling |
| `internal/store` | The panel's own SQLite (`panel.db`): sessions, audit log, policy versions, node events; migrations |
| `internal/poller` | Polls Headscale once per interval, records node events, feeds the node list cache and the event stream |
| `internal/server` | HTTP router: JSON API under `/api/v1` (auth, Headscale management, audit), sessions, CSRF, SPA fallback, security headers |
| `internal/webui` | `embed.FS` with the built UI (`make web` copies `web/build` here) |
| `web/` | SvelteKit (adapter-static, Svelte 5, Tailwind, TypeScript, i18n) |

## Principles

- **Headscale's database is never written.** All state changes use gRPC. The
  read-only handle is enforced at SQLite level; `internal/hsdb` tests prove
  INSERT/UPDATE/DELETE/DDL fail.
- **One poller, many browsers**: the backend polls Headscale once per interval
  and pushes the result to browsers via Server-Sent Events
  ([events](events.md)).
- **Configuration over code**: location subnet maps, auth groups, branding.
- **Small footprint**: target < 100 MB RSS, < 200 KB gzipped JS on first load,
  node list < 300 ms server time at 150 nodes.

## Read-only database and WAL

Headscale uses SQLite in WAL mode. A read-only connection needs the `-wal` and
`-shm` files to exist. When mounting the data directory read-only into a
container, mount the directory (not only `db.sqlite`) so these files are visible.

## Cost of a gRPC call

Headscale verifies the API key with bcrypt on **every** gRPC request
(`hscontrol/db/api_key.go`), which costs roughly 80 ms of server CPU per call
(measured against 0.29.8, even for `Health`). The panel therefore:

- polls with as few calls as possible (one `ListNodes` per cycle) and serves
  all browsers from that snapshot;
- never fans out one RPC per node;
- keeps the health check on a slow interval.

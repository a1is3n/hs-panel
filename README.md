# hs-panel

A lightweight, fast web panel for [Headscale](https://github.com/juanfont/headscale).

> **Status:** in daily use with Headscale 0.29.8. Expect changes until 1.0,
> and pin the Headscale version you test against.

hs-panel is a single Go binary with an embedded SvelteKit UI. It talks to
Headscale over its gRPC API for everything that changes state, and can
optionally read Headscale's SQLite database **strictly read-only** for data the
API does not expose (endpoints, client versions).

## Features

- **Sign-in with roles** (viewer, administrator): LDAP / Active Directory or a
  local users file, with login throttling and an audit log of every change.
- **Nodes, users, pre-auth keys, API keys and routes**: list, search, filter by
  location, rename, tag, expire, delete, approve routes, register nodes.
- **Access policy**: a visual editor for rules, SSH rules, auto approvers,
  groups, tags and hosts, next to the raw file editor. Every change is checked
  by Headscale and shown as a diff before saving; versions can be restored.
  An access test shows what a node can reach and what can reach it.
- **Node events**: online/offline, endpoint and client version changes, with
  live updates in the browser.
- **Reports**: locations derived from configurable subnet maps, stale and
  duplicate nodes (deletions are preceded by an online backup of Headscale's
  database), client versions.
- English and Turkish UI, light and dark theme.

## Design rules

- **Writes only via gRPC.** The panel never writes to Headscale's database; it is
  opened with `mode=ro` and `query_only`, enforced by tests. The only non-gRPC
  call is the optional node ping through Headscale's debug listener, which
  changes nothing.
- **No secrets in config files or logs.** The API key is read from a file or an
  environment variable and masked in all output.
- **Nothing environment-specific in code.** Domains, subnets, group names and
  branding belong in `config.yaml`.

## Running it

hs-panel runs next to Headscale, in its network namespace, behind a reverse
proxy that terminates TLS. Build the image (`docker build -t hs-panel .`) and
follow [Deployment](docs/deployment.md) for the Headscale settings, compose
service and panel configuration.

## Compatibility

Developed and tested against Headscale **0.29.8**.

## Quick start (development)

Requirements: Go 1.27+, Node 24+, Docker.

```sh
git config core.hooksPath .githooks   # secret scan before each commit
make dev-up dev-seed                  # throwaway Headscale 0.29.8 on 127.0.0.1
make test test-integration
make build
./bin/hs-panel -config dev/panel.yaml nodes
./bin/hs-panel -config dev/panel.yaml serve   # http://127.0.0.1:8480, user dev-admin / admin-dev-password
make test-e2e                         # browser smoke tests
```

`make dev-run` runs the panel with `go run`; `cd web && npm run dev` serves the UI
with hot reload and proxies `/api` to it.

## Configuration

See [`config.example.yaml`](config.example.yaml). Environment overrides:
`HS_PANEL_CONFIG`, `HS_PANEL_LISTEN`, `HS_PANEL_DATA_DIR`, `HS_PANEL_GRPC_ADDR`,
`HS_PANEL_API_KEY_FILE`, `HS_PANEL_API_KEY`, `HS_PANEL_LDAP_BIND_PASSWORD_FILE`,
`HS_PANEL_LDAP_BIND_PASSWORD`.

## CLI

```
hs-panel [-config FILE] serve | health | nodes | auth-check USER | hash-password | version
```

## Documentation

- [Architecture](docs/architecture.md)
- [Authentication and sessions](docs/authentication.md)
- [Managing Headscale: API, safeguards, audit](docs/operations.md)
- [Node events and live updates](docs/events.md)
- [Reports: locations, cleanup, versions](docs/reports.md)
- [Why a node can look online after it is gone](docs/stuck-online.md)
- [Deployment](docs/deployment.md)
- [Development](docs/development.md)

## Security

Please report vulnerabilities privately, see [SECURITY.md](SECURITY.md).

## License

[MIT](LICENSE). Third-party code is listed in
[THIRD_PARTY_NOTICES.md](THIRD_PARTY_NOTICES.md).

# Node events and live updates

## Poller

One goroutine (`internal/poller`) calls Headscale's `ListNodes` every
`events.poll_interval` (default 15 s) and, when `headscale.db_path` is set,
reads host info from the read-only database. It compares the result with the
previous poll and records the differences in `panel.db`:

| Type | When | `old` / `new` |
|---|---|---|
| `added` | a node appears | – / name |
| `removed` | a node disappears | name / – |
| `online`, `offline` | Headscale's online flag changes | – |
| `renamed` | the given name changes | old / new name |
| `endpoints` | the client's reported endpoints change (database) | JSON lists |
| `client_version` | the Tailscale version changes (database) | versions |
| `os` | the operating system changes (database) | OS |

The last seen state is kept in `node_state`, so a panel restart compares with
the state before the restart and the first poll after an outage reports what
changed meanwhile, stamped with the time it was noticed. The very first poll on
an empty `panel.db` only records the state.

Database fields are compared only when they were readable in both polls: a
temporarily unreadable database does not produce events.

Limits, by design:

- A connection shorter than the poll interval may be missed entirely.
- Times are when the panel *noticed* the change (at most one interval late).
- Headscale's online flag can lag behind reality when a client loses its
  network; see [stuck-online.md](stuck-online.md).

Events older than `events.retention` (default 90 days, `0` = keep forever) are
deleted once an hour.

## One poller, many browsers

Each poll costs Headscale one bcrypt check of the API key (see
[architecture](architecture.md#cost-of-a-grpc-call)). Browsers therefore never
poll Headscale themselves:

- `GET /api/v1/nodes` is answered from the poller's last snapshot when it is
  younger than two intervals. A change made through the panel invalidates the
  snapshot and triggers an immediate poll, so the next read is current.
- `GET /api/v1/events/stream` is a Server-Sent Events stream. After every poll
  it sends `nodes` (the full node list, same shape as `GET /nodes`) and, when
  something changed, `events` (the new events). `error` is sent while Headscale
  cannot be read. Every 25 s the stream re-checks the session **without
  extending it** (an open tab does not keep an idle session alive) and sends a
  comment line; when the session has ended it sends `session_ended` and closes.

Each browser tab opens one stream, shared by all pages.

### Reverse proxies

The stream is a long-lived response. The panel sets `X-Accel-Buffering: no`,
which nginx honours; other proxies need buffering disabled for
`/api/v1/events/stream` and a read timeout above 25 s.

## API

| Method | Path | Role | Notes |
|---|---|---|---|
| GET | `/events` | viewer | Newest first. Query: `node` (ID), `type` (comma-separated), `before` (event ID, for paging), `limit` (≤ 1000, default 100) |
| GET | `/events/stream` | viewer | Server-Sent Events, see above |

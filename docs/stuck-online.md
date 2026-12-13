# Why a node can look online after it is gone

Headscale reports a node as online while its long-poll map session is open.
When a client disappears without closing that session (power loss, a cable
pulled, Wi-Fi gone, a network switch in the middle of a session), Headscale
keeps the session — and the node's online flag — until the operating system
gives up on the TCP connection.

This page records how we measured it, which signals the panel can see
meanwhile, and what the panel does about it.

## Measurement

Environment: the dev Headscale 0.29.8 (Docker) and two real Tailscale 1.104.7
clients (`dev/clients.sh`). `dev/spike/stuck_online.py` takes one client away
in a given way and samples every 5 s, until Headscale reports it offline (at
most 20 minutes):

- `online` and `last_seen` through gRPC (`ListNodes`);
- `last_seen`, `updated_at`, `endpoints` and a hash of `host_info` from the
  read-only database;
- Headscale's TCP socket to the client (`ss -tni` inside its network namespace).

The host uses Linux's default `net.ipv4.tcp_retries2 = 15`.

| How the client went away | Online after | Note |
|---|---|---|
| `docker stop` (tailscaled shuts down) | ~11 s | The client closes the session |
| `docker kill` (process killed, kernel closes the socket) | ~11 s | The kernel sends FIN/RST |
| network cable pulled (`docker network disconnect`) | **~16 min** (981 s) | Nothing reaches Headscale; a second run (other client) was still online after 8 min |
| `docker pause` (process frozen, kernel alive) | **still online after 20 min** | The client's kernel keeps acknowledging; TCP never gives up |
| network cable pulled, then a ping (below) | ~1 min | An update for the node ends the stuck session (see "Mechanism") |

### What changes while a cut-off node still shows online

Nothing the panel can read:

- gRPC `last_seen` and the database `last_seen` / `updated_at` are written when
  a session starts and when it ends, **not** during a session. A healthy node
  connected for 12 minutes had the same values as at connect time.
- `endpoints` and `host_info` do not change (the client cannot send updates).
- Headscale's metrics have no per-node data by default.

Only the TCP socket shows it (cable pulled): the send queue grows and is never
acknowledged. The socket is visible only inside Headscale's network namespace,
with root rights — not something a panel should depend on. For a frozen client
process even the socket looks healthy.

### Mechanism (Headscale 0.29.8 source)

- Each session has a goroutine that writes map responses and keep-alives
  (every ~50–59 s) to the client's TCP connection. There is no write deadline.
- Updates for a node (peer changes, policy changes, pings) are handed to that
  goroutine through a channel with a **50 ms** timeout
  (`hscontrol/mapper/node_conn.go`, `connectionEntry.send`). If the goroutine
  does not take the update in time, the connection is declared stale, removed,
  and the node goes offline.
- With the cable pulled, the writes first fill the socket's send buffer; once
  it is full the goroutine blocks in `Write`. From then on **the first update
  for that node** times out and ends the session. If no update comes, only the
  kernel's retransmission limit (`net.ipv4.tcp_retries2`, default 15, about
  15–16 minutes) ends it.
- A frozen client process keeps its kernel acknowledging; nothing fails until
  its receive buffer and Headscale's send buffer are full, and then only an
  update for that node ends the session.

So in a busy network a cut-off node usually goes offline sooner than in a quiet
one; the 30.11 field observation (up to ~15 minutes) matches the upper bound.

### An active check that works

Headscale has a control-plane ping on its debug listener
(`metrics_listen_addr`, `POST /debug/ping`, loopback only): it asks the node
over its open session to call back. Measured:

| Node | Result |
|---|---|
| healthy | `Pong`, 0.5–0.8 s |
| network cut, still shown online | `Timeout` after 30 s |

The ping is itself an update for the node: after it, the stuck session of a
cut-off node ended about a minute later (see "Mechanism").

This is a reliable liveness test. It is **not** part of Headscale's gRPC API
(no ping RPC exists in 0.29.8): it is an HTML debug page, reachable only from
loopback and Tailscale addresses, and may change between versions. The panel
offers it as an optional "Check now" button (below).

## What the panel does

- Shows Headscale's online flag as it is, with a note on the node page that a
  device that lost its network abruptly can show as online for 15–20 minutes.
- Records the `offline` event when Headscale reports it; the event time can
  therefore be up to ~16 minutes after the device actually disappeared (longer
  for a hung client).
- Does **not** guess "suspect online" per node: no passive signal separates a
  cut-off node from a healthy one.
- When `headscale.debug_url` is set, the page of an online node has a
  **Check now** button (any role). It calls `POST /api/v1/nodes/{id}/ping`,
  which asks Headscale's debug listener to ping the node and reads the result
  from the page: *answered in N ms*, *did not answer within 30 s* (most likely
  not connected) or *no open session*. One check per node and four in total
  can run at a time; every check is recorded in the audit log (`node.ping`).
  If a Headscale upgrade changes the page, the panel reports
  `ping_unrecognised` instead of guessing.

### Giving the panel access to the debug listener

Headscale serves its debug pages only to requests from loopback or Tailscale
addresses, and those pages also expose its configuration, policy and state.
So:

- never publish the debug listener (`metrics_listen_addr`) to a network;
- let the panel reach it over loopback, for example by running the panel in
  Headscale's network namespace (Docker: `network_mode: service:headscale`) or
  on the same host when Headscale runs without a container network;
- through a Docker port mapping the request arrives from the bridge gateway and
  is refused (`HTTP 403`). The dev environment uses a small forwarder in
  Headscale's namespace for this (`debug-proxy` in `dev/docker-compose.yml`);
  if you do the same, bind its port to loopback only.

## Server-side mitigation (outside the panel)

The delay comes from the kernel's TCP retransmission limit on the Headscale
host. Lowering `net.ipv4.tcp_retries2` (for example to 8, roughly 100 s with
Linux's back-off) shortens it for every TCP connection of that host or network
namespace. That is an operating-system decision with side effects on other
long-lived connections; this project only documents it.

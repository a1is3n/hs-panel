# Deployment

hs-panel runs next to Headscale and shares its network namespace, so it can
reach Headscale's gRPC listener and debug listener on loopback without
publishing either.

## Headscale

```yaml
grpc_listen_addr: 127.0.0.1:50443   # loopback of Headscale's container only
grpc_allow_insecure: true           # plain gRPC, never leaves the namespace
metrics_listen_addr: 127.0.0.1:9090 # debug listener for "Check now"
```

If Headscale terminates TLS itself (`tls_letsencrypt_*` or `tls_cert_path`),
its gRPC listener speaks TLS too, whatever `grpc_allow_insecure` says: a
plain-text panel then fails with `error reading server preface: EOF`. Connect
with TLS and use the certificate's name, resolved to loopback, for example:

```yaml
# Headscale service in docker-compose.yml
extra_hosts: ["headscale.example.com:127.0.0.1"]
# hs-panel config.yaml
headscale:
  grpc_addr: headscale.example.com:50443
  grpc_insecure: false
```

`/healthz` only says the panel is up; a broken gRPC connection shows on the
Health page and as `poller: cannot list nodes` warnings in the log.

Create an API key for the panel (`headscale apikeys create --expiration 90d`)
and store it in a file only the panel can read.

## Image

```sh
docker build --build-arg VERSION=$(git describe --always) -t hs-panel:latest .
```

The image is distroless, runs as UID 65532 and embeds the web UI.

## Compose

```yaml
  hs-panel:
    image: hs-panel:latest
    container_name: hs-panel
    restart: unless-stopped
    network_mode: service:headscale     # shares Headscale's namespace
    depends_on: [headscale]
    volumes:
      - ./hs-panel/config.yaml:/etc/hs-panel/config.yaml:ro
      - ./hs-panel/users.yaml:/etc/hs-panel/users.yaml:ro
      - ./hs-panel/api_key:/etc/hs-panel/api_key:ro
      - ./hs-panel/data:/var/lib/hs-panel          # panel DB + backups (private)
      - ./data:/var/lib/headscale:ro               # Headscale's DB, read-only
```

With `network_mode: service:headscale` the panel's port is reached through
the Headscale container's address (e.g. `http://headscale:8480` from a
reverse proxy on the same Docker network). Recreating Headscale requires
recreating the panel (`docker compose up -d` does both).

Panel config essentials:

```yaml
listen: 0.0.0.0:8480
data_dir: /var/lib/hs-panel
trusted_proxies: [172.18.0.0/16]   # the reverse proxy's network
headscale:
  grpc_addr: 127.0.0.1:50443
  grpc_insecure: true
  debug_url: http://127.0.0.1:9090
  db_path: /var/lib/headscale/db.sqlite
  api_key_file: /etc/hs-panel/api_key
auth:
  session:
    cookie_secure: true
```

The data directory must be writable by UID 65532 and should be mode 0700: it
holds the panel's database and the Headscale backups taken before deletions,
which contain Headscale's private keys.

## Reverse proxy

Terminate TLS in front of the panel and keep responses unbuffered for the
live event stream (`/api/v1/events/stream`, Server-Sent Events), e.g. for
nginx: `proxy_buffering off; proxy_read_timeout 1h;`.

## Upgrade and rollback

Build the new image with a new tag, change the tag in compose and run
`docker compose up -d hs-panel`. To roll back, put the previous tag back.
The panel's own database migrates forward only; keep a copy of
`data/` before upgrading.

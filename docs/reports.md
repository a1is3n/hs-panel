# Reports: locations, cleanup, versions

Three read-only reports under **Reports**, plus a safer bulk deletion. They
need the read-only Headscale database (`headscale.db_path`): endpoints, host
names and client versions are not in Headscale's API.

## Locations

Each client reports its endpoints: the addresses it can be reached at, which
include its LAN addresses and, through STUN, its public address. The panel
matches them against `locations`:

```yaml
locations:
  - name: Head office
    kind: office                # office, branch, vpn or other
    networks: [10.10.0.0/16, 198.51.100.10/32]
    online_unexpected: true     # Tailscale should be off here
```

- The most specific matching network wins (a /24 inside a /16 is its own
  place); ties go to the location listed first. A public address can be used
  for a site whose LAN range is shared with home networks.
- A node with endpoints but no match is **outside** (home, hotel, mobile); a
  node that never reported endpoints is **unknown**.
- The place is where the node *last* reported from. For an offline node it is
  shown together with its last-seen time.
- Online nodes at a place marked `online_unexpected` are listed separately,
  for organisations that keep Tailscale off inside the office.

Virtual adapters (Docker, Hyper-V, VPN clients) add extra private addresses;
they do not hide a configured network because any matching endpoint counts.

## Cleanup

- **Long offline**: nodes offline for at least `cleanup.offline_warn`
  (default 14 days); from `cleanup.offline_remove` (30 days) they are marked
  as removal candidates.
- **Possible duplicates**: names (Headscale's name and the client's host
  name) are split into parts. Parts shorter than four characters, numbers
  and parts found in more than a tenth of the nodes (site codes, "laptop")
  are ignored. Two nodes are a candidate when every remaining part of one is
  found in the other, at least one of the shared parts is rare (at most two
  nodes or 2 %), and one of them has been offline for at least
  `cleanup.duplicate_stale` (7 days). Requiring a whole side keeps people who
  only share a first name or a surname apart. The shared part is shown; the
  list is a prompt to check, not a verdict.

### Deleting

Administrators select nodes in either list and confirm on a screen that
lists each node (name, user, addresses, last seen) and asks for the number
of nodes to be typed. Then the panel:

1. checks every node against Headscale again: a node whose name changed
   since the report was loaded stops the whole request (`node_changed`);
2. backs up Headscale's database with SQLite's online backup API, reading
   through the read-only connection, so Headscale keeps running and nothing
   is written to its files. The backup goes to `cleanup.backup_dir`
   (default `<data_dir>/backups`), mode 0600, and is audited as
   `headscale.backup`. If the backup fails, nothing is deleted;
3. deletes the nodes one by one over gRPC; each deletion is audited as
   `node.delete` with the backup's file name.

Deleting a single node from its page takes the same backup first. Without
the read-only database a single deletion still works (without a backup) but
bulk deletion is refused. At most 50 nodes are deleted per request; the
newest `cleanup.keep_backups` (20) backups are kept.

**The backups contain Headscale's private keys.** Keep the directory as
private as Headscale's own data directory.

To restore, stop Headscale, keep a copy of its current database, and put the
backup in its place (including removing the old `-wal` and `-shm` files).

## Versions

The distribution of client versions (`Hostinfo.IPNVersion`) and operating
systems, and the nodes older than the latest stable release. The latest
release is read once a day from `versions.latest_url`
(pkgs.tailscale.com, per platform: Windows MSI, Linux tarballs, macOS,
Android); the panel sends no information with the request. Without internet
access set `versions.latest` instead. The panel never updates clients.

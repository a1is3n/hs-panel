#!/usr/bin/env python3
"""Measures how long the dev Headscale keeps showing a node online after the
client goes away in different ways, and which signals change meanwhile.

Needs the dev environment with real clients (make dev-up dev-seed, then
dev/clients.sh up). Touches only the dev containers. Root is needed for
nsenter (reads Headscale's TCP socket state; changes nothing).

Usage: dev/spike/stuck_online.py OUT_DIR [scenario ...]
Scenarios: stop kill netcut pause (default: all, in that order).
Writes OUT_DIR/samples.csv and OUT_DIR/summary.json.
"""
import csv
import hashlib
import json
import os
import sqlite3
import subprocess
import sys
import time

HS = "hs-panel-dev-headscale"
CLIENT = "hs-panel-dev-client-b"
CONTROL = "hs-panel-dev-client-a"
NET = "hs-panel-dev_clients"
DB = os.path.join(os.path.dirname(__file__), "..", "data", "db.sqlite")
SAMPLE = 5          # seconds
MAX_WAIT = 20 * 60  # per scenario


def sh(*args, check=True):
    r = subprocess.run(args, capture_output=True, text=True)
    if check and r.returncode != 0:
        raise RuntimeError(f"{' '.join(args)}: {r.stderr.strip()}")
    return r.stdout


def nodes():
    out = {}
    for n in json.loads(sh("docker", "exec", HS, "headscale", "nodes", "list", "-o", "json")):
        out[n["given_name"]] = n
    return out


def db_row(node_id):
    con = sqlite3.connect(f"file:{os.path.abspath(DB)}?mode=ro", uri=True)
    try:
        r = con.execute("SELECT CAST(last_seen AS TEXT), CAST(updated_at AS TEXT), endpoints, host_info FROM nodes WHERE id=?",
                        (node_id,)).fetchone()
    finally:
        con.close()
    if not r:
        return {}
    return {"db_last_seen": r[0], "db_updated_at": r[1], "db_endpoints": r[2],
            "db_hostinfo_sha": hashlib.sha256((r[3] or "").encode()).hexdigest()[:12]}


def client_ip():
    return sh("docker", "inspect", "-f", "{{range .NetworkSettings.Networks}}{{.IPAddress}}{{end}}", CLIENT).strip()


def tcp_state(peer_ip):
    """Headscale's view of its TCP connections to peer_ip on :8080."""
    if not peer_ip:
        return ""
    pid = sh("docker", "inspect", "-f", "{{.State.Pid}}", HS).strip()
    out = sh("nsenter", "-t", pid, "-n", "ss", "-tniH", "( sport = :8080 )", check=False)
    lines = out.splitlines()
    res = []
    for i, line in enumerate(lines):
        if peer_ip in line and i + 1 < len(lines):
            f = line.split()
            info = lines[i + 1]
            keep = [w for w in info.split() if w.split(":")[0] in
                    ("rto", "backoff", "unacked", "retrans", "lastsnd", "lastrcv", "lastack", "timer")]
            res.append(f"{f[0]} sendq={f[2]} " + " ".join(keep))
    return " | ".join(res)


def sample(writer, scenario, t0, peer_ip):
    ns = nodes()
    row = {"scenario": scenario, "t": round(time.time() - t0, 1)}
    for label, name in (("b", "client-b"), ("a", "client-a")):
        n = ns.get(name, {})
        row[f"{label}_online"] = n.get("online", False)
        row[f"{label}_last_seen"] = (n.get("last_seen") or {}).get("seconds", "")
    b = ns.get("client-b", {})
    row.update(db_row(b.get("id", 0)))
    row["tcp"] = tcp_state(peer_ip)
    writer.writerow(row)
    return row


def wait_online(name, timeout=120):
    for _ in range(timeout):
        if nodes().get(name, {}).get("online"):
            return True
        time.sleep(1)
    return False


SCENARIOS = {
    # (action, undo)
    "stop": (["docker", "stop", CLIENT], ["docker", "start", CLIENT]),
    "kill": (["docker", "kill", CLIENT], ["docker", "start", CLIENT]),
    # After a reconnect tailscaled in a container may not notice the link is back;
    # the restart only brings it back for the next scenario.
    "netcut": (["docker", "network", "disconnect", NET, CLIENT],
               ["sh", "-c", f"docker network connect {NET} {CLIENT} && docker restart {CLIENT}"]),
    "pause": (["docker", "pause", CLIENT], ["docker", "unpause", CLIENT]),
}

FIELDS = ["scenario", "t", "b_online", "b_last_seen", "a_online", "a_last_seen",
          "db_last_seen", "db_updated_at", "db_endpoints", "db_hostinfo_sha", "tcp"]


def main():
    out_dir = sys.argv[1]
    todo = sys.argv[2:] or list(SCENARIOS)
    os.makedirs(out_dir, exist_ok=True)
    summary = {}
    with open(os.path.join(out_dir, "samples.csv"), "w", newline="") as f:
        w = csv.DictWriter(f, fieldnames=FIELDS, extrasaction="ignore")
        w.writeheader()
        for sc in todo:
            action, undo = SCENARIOS[sc]
            if not wait_online("client-b"):
                summary[sc] = {"error": "client-b not online before the scenario"}
                continue
            time.sleep(70)  # let at least one keepalive pass
            peer = client_ip()
            before = sample(w, sc + ":before", time.time(), peer)
            t0 = time.time()
            sh(*action)
            offline_at = None
            changed = set()
            while time.time() - t0 < MAX_WAIT:
                row = sample(w, sc, t0, peer)
                f.flush()
                for k in ("b_last_seen", "db_last_seen", "db_updated_at", "db_endpoints", "db_hostinfo_sha"):
                    if row.get(k) != before.get(k):
                        changed.add(k)
                if not row["b_online"]:
                    offline_at = row["t"]
                    break
                time.sleep(SAMPLE)
            sh(*undo)
            back = wait_online("client-b", 300)
            summary[sc] = {"offline_after_s": offline_at, "gave_up_after_s": None if offline_at else MAX_WAIT,
                           "signals_changed_while_online": sorted(changed), "back_online": back}
            print(sc, summary[sc], flush=True)
            with open(os.path.join(out_dir, "summary.json"), "w") as s:
                json.dump(summary, s, indent=2)


if __name__ == "__main__":
    main()

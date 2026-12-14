# Managing Headscale

Everything that changes Headscale goes through its gRPC API with the panel's
API key. Viewers can read; only administrators can change anything. Every
change is written to the audit log (`/audit`) with the acting user, the client
IP, the target and the values before and after.

## API

All endpoints are under `/api/v1`, need a session, and — for anything but
`GET` — the `X-CSRF-Token` header (see [authentication](authentication.md)).
Request bodies are JSON (`Content-Type: application/json`).

| Method | Path | Role | Body | Notes |
|---|---|---|---|---|
| GET | `/nodes` | viewer | | Nodes, enriched with host info from the read-only database when configured; served from the poller's snapshot ([events](events.md)) |
| GET | `/nodes/{id}` | viewer | | |
| POST | `/nodes/register` | admin | `{user, auth_id}` | Completes an interactive login; `auth_id` may be the ID, the register URL or the whole CLI command |
| POST | `/nodes/{id}/rename` | admin | `{name}` | |
| POST | `/nodes/{id}/expire` | admin | | Logs the node out |
| POST | `/nodes/{id}/ping` | viewer | | Pings the node through Headscale's debug listener (needs `headscale.debug_url`); `{status: ok\|timeout\|not_connected, latency_ms}`. Takes up to ~30 s; see [stuck-online](stuck-online.md) |
| PUT | `/nodes/{id}/tags` | admin | `{tags: ["tag:x"]}` | Replaces the tag list |
| PUT | `/nodes/{id}/routes` | admin | `{routes: ["10.0.0.0/8"]}` | Replaces the approved routes; prefixes are normalised |
| DELETE | `/nodes/{id}` | admin | | Backs up Headscale's database first when the read-only database is configured ([reports](reports.md#deleting)) |
| POST | `/cleanup/delete` | admin | `{nodes: [{id, name}]}` | Bulk deletion: re-checks each name, backs up, deletes; refused without the read-only database |
| GET | `/reports/locations` | viewer | | Counts per place and kind, online nodes where they should not be |
| GET | `/reports/cleanup` | viewer | | Long-offline nodes and duplicate candidates |
| GET | `/reports/versions` | viewer | | Version and OS distribution, outdated nodes |
| GET | `/routes` | viewer | | Advertised / approved / serving routes of all nodes |
| GET | `/users` | viewer | | Includes the node count of each user |
| POST | `/users` | admin | `{name, display_name?, email?}` | |
| POST | `/users/{id}/rename` | admin | `{name}` | |
| DELETE | `/users/{id}` | admin | | Refused while the user owns nodes (see below) |
| GET | `/preauthkeys` | viewer | | Never contains the key itself |
| POST | `/preauthkeys` | admin | `{user_id, reusable, ephemeral, expires_in, tags}` | Returns the key **once**, plus client commands when `headscale.public_url` is set |
| POST | `/preauthkeys/{id}/expire` | admin | | |
| DELETE | `/preauthkeys/{id}` | admin | | |
| GET | `/policy` | viewer | | Current policy text, its SHA-256, `updated_at`, `editable` |
| POST | `/policy/check` | admin | `{policy}` | Headscale's `CheckPolicy` against the current users and nodes |
| PUT | `/policy` | admin | `{policy, base_sha256, note?}` | Checks, records history, then sets the policy |
| GET | `/policy/versions` | viewer | | Stored versions, newest first, without text |
| GET | `/policy/versions/{id}` | viewer | | One version with its text |
| POST | `/policy/versions/{id}/restore` | admin | `{base_sha256}` | Makes an older version active (checked like a save) |
| GET | `/apikeys` | admin | | Prefixes only; the panel's own key is marked `current` |
| POST | `/apikeys/{prefix}/expire` | admin | | Refused for the panel's own key |
| DELETE | `/apikeys/{prefix}` | admin | | Refused for the panel's own key |

`expires_in` is a Go duration between `1m` and `8760h`. A pre-auth key needs a
user or at least one tag.

### Errors

| Status | `error` | Meaning |
|---|---|---|
| 400 | `bad_request`, `bad_id`, `invalid_name`, `invalid_tag`, `invalid_route`, `invalid_expiry`, `user_or_tags_required` | Rejected by the panel before calling Headscale |
| 400 | `invalid` | Rejected by Headscale; `message` holds its explanation |
| 404 | `not_found` | |
| 409 | `already_exists`, `conflict` | From Headscale, with `message` |
| 409 | `user_has_nodes` | `nodes` holds the count |
| 409 | `own_api_key` | |
| 400 | `invalid_policy` | Headscale rejected the policy; `message` holds its reason |
| 400 | `invalid_policy_text` | Empty, larger than 512 KiB or not UTF-8 |
| 409 | `policy_changed` | The policy changed since `base_sha256` was read; `current_sha256` is returned |
| 502 | `headscale_unavailable`, `headscale_auth`, `headscale_error` | Headscale unreachable, rejected the panel's key, or failed |

## Safeguards

- **Deleting a user with nodes is refused.** Headscale's database deletes a
  user's nodes together with the user (`ON DELETE CASCADE`); the panel does not
  let that happen as a side effect. Delete or re-assign the nodes first.
- **The panel's own API key cannot be expired or deleted** from the panel, so
  the panel cannot lock itself out. The key is recognised by its prefix
  (`hskey-api-<prefix>-…`). If the configured key has an unknown format, revoking
  API keys from the panel is disabled entirely.
- **Pre-auth keys are shown once**, in the creation response (sent with
  `Cache-Control: no-store`). They are not stored by the panel, not written to
  the audit log and not logged.
- **Deleting a node** in the UI requires typing its name.
- **Changes are not cancelled by the browser.** Once a change is sent to
  Headscale it runs to completion (bounded by `headscale.timeout`) and is
  audited even if the user closes the page meanwhile.

## Routes

Headscale only lists routes a client actually advertises. Administrators can
also approve a route the client has not advertised yet; it takes effect once
the client advertises it. Exit nodes appear as `0.0.0.0/0` and `::/0`.

## Access policy

The policy page has a visual editor and the policy file itself; both edit
one draft, and nothing reaches Headscale until it is saved.

- **Rules** (access rules, SSH rules, auto approvers) and **groups, tags and
  hosts** are edited in forms. Renaming a group, tag or host updates every
  rule that uses it. A visual change rewrites the whole file as JSON, one rule
  or group per line: comments are dropped (the page says so when the file
  has any). Sections the forms do not cover (`grants`, `nodeAttrs`, `tests`
  and unknown keys) are kept as they are.
- The **policy file** tab edits the HuJSON text directly and keeps comments.
- The **access test** shows what a node can reach and what can reach it under
  the draft, computed in the browser from `acls` (not `grants`). Administrators
  can ask Headscale to confirm the result: the panel appends a `tests` block
  to the draft and calls `CheckPolicy`; nothing is saved.

A save:

1. compares `base_sha256` with the policy Headscale has now and refuses with
   `policy_changed` if it differs (someone used the CLI or another
   administrator saved meanwhile);
2. asks Headscale to check the new policy (`CheckPolicy`); an invalid policy is
   never sent to `SetPolicy`;
3. stores the policy being replaced in the history if the history does not
   have it yet (source `external`), so changes made outside the panel are not
   lost;
4. sets the policy and stores it as a new version with the user and the note.

Saves from one panel are serialised. The audit log records hashes and sizes;
the policy text itself lives in the history (`panel.db`, table
`policy_versions`). When Headscale reads the policy from a file
(`policy.mode: file`), the panel shows it read-only.

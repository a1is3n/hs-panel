# Authentication and sessions

## Providers

Authentication sits behind the `auth.Provider` interface
(`internal/auth`). A provider only answers "who is this, and which groups are
they in?"; mapping groups to panel roles is shared code.

| Provider | Use |
|---|---|
| `ldap` | Active Directory, Samba AD, OpenLDAP with `memberOf` |
| `local` | Development, small installs, break-glass access (bcrypt users file) |
| `oidc` | Planned |

### LDAP flow

1. Bind as the read-only service account (`bind_dn`).
2. Search `base_dn` with `user_filter`; the login name is escaped, and exactly
   one entry must match (zero or several → login refused).
3. Bind as that user on a **separate** connection to verify the password.
4. Resolve role groups:
   - `member_of`: the user's direct `memberOf` values;
   - `ad_chain`: one base-scope query per role group with
     `LDAP_MATCHING_RULE_IN_CHAIN` (1.2.840.113556.1.4.1941), so nested groups
     count.

Only `ldaps://` or `ldap://` + StartTLS are accepted, and the server
certificate is always verified (`ca_file` or the system store). Empty
passwords are rejected before any connection is made: an LDAP bind with an
empty password is an "unauthenticated bind" that many servers accept.

`hs-panel auth-check USERNAME` runs steps 1, 2 and 4 with the service account
only and prints the resulting role — useful to verify a configuration without
anyone's password.

## Roles

| Role | Can |
|---|---|
| `viewer` | read everything |
| `admin` | also change things; read the audit log |

For LDAP, role groups are full DNs. In YAML write them as a block list, or
quote each one inside `[...]`: an unquoted `[CN=a,DC=example,DC=com]` is split
at the commas. The panel refuses to start with such a configuration.

Users in no configured group cannot log in (`no_role`). The role is fixed at
login; directory changes apply at the next login (bounded by
`session.max_lifetime`).

## Sessions

- 256-bit random token in an `HttpOnly`, `SameSite=Strict` cookie (`Secure`
  unless explicitly disabled for local development).
- Only the SHA-256 of the token is stored in `panel.db`.
- Idle timeout and absolute lifetime; a new token on every login.
- Expired sessions are purged every 10 minutes.

## CSRF

- Every state-changing request needs `X-CSRF-Token` matching the session's
  token (returned by login and `GET /api/v1/auth/me`).
- State-changing API requests with a foreign `Origin` or
  `Sec-Fetch-Site: cross-site` are refused, which also blocks login CSRF.
- Login only accepts `application/json`, which a cross-site form cannot send.

## Login throttling

Failed logins are counted per username (case-insensitive) and per client IP
in a sliding window (`auth.login_limit`). The check runs **before** the
provider is contacted, so throttled attempts do not add to the directory's
lockout counter. Keep `max_failures` below the directory's lockout threshold.
Provider outages are not counted.

The client IP is the TCP peer, unless the peer is in `trusted_proxies`; then
`X-Forwarded-For` is read from the right, skipping trusted hops.

## Audit log

Every login (success, failure, refusal, throttling), logout, and — in later
stages — every write is stored in `panel.db` with time, user, role, action,
target, result, client IP and a JSON detail. Passwords, tokens and keys are
never written to the audit log or the server log. Admins can read it in the UI
(`/audit`) and via `GET /api/v1/audit`.

## API

| Method | Path | Auth | |
|---|---|---|---|
| POST | `/api/v1/auth/login` | — | `{"username","password"}` → session info + cookie |
| GET | `/api/v1/auth/me` | session | current user, CSRF token |
| POST | `/api/v1/auth/logout` | session + CSRF | 204 |
| GET | `/api/v1/health` | viewer | Headscale and database health |
| GET | `/api/v1/audit?before=&limit=&action=&actor=` | admin | newest first |

Errors are `{"error": "<code>"}` with stable codes: `unauthenticated`,
`invalid_credentials`, `no_role`, `rate_limited` (with `Retry-After`),
`provider_unavailable`, `csrf`, `cross_origin`, `forbidden`.

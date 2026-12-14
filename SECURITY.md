# Security policy

hs-panel manages access to a private network, so security reports are welcome.

## Reporting a vulnerability

Please **do not open a public issue**. Use GitHub's private vulnerability
reporting instead: the repository's **Security** tab, then **Report a
vulnerability**. Include the version (`hs-panel version`), the Headscale
version and the steps to reproduce.

You should get an answer within a week. Fixes are released as soon as they
are ready, and the advisory is published once users have had time to update.

## Supported versions

Only the latest commit on `main` receives fixes until a 1.0 release.

## Scope

In scope: the panel's code, its HTTP API, authentication and sessions, and
the documented deployment. Out of scope: Headscale and Tailscale themselves
(report those upstream), and setups that ignore the deployment guide, such as
exposing the panel without TLS or publishing Headscale's gRPC listener.

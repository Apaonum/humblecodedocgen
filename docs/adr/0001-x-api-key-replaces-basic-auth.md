---
status: accepted
date: 2026-05-25
---

# Replace HTTP Basic Auth with `x-api-key` header authentication

This fork removes the upstream `--api-enable-basic-auth` mechanism and replaces it with a static, env-provisioned `x-api-key` header scheme via `--api-enable-api-key` and `GOTENBERG_API_KEYS` (comma-separated list). The change targets internal service-to-service traffic only; humans do not authenticate against this deployment.

## Considered Options

- **Keep Basic Auth, add `x-api-key` alongside (OR coexistence).** Rejected. Basic Auth is unused in this deployment; carrying two code paths adds surface area with no operational user.
- **Dynamic key issuance via a Gotenberg-exposed admin endpoint.** Rejected. Would force Gotenberg to grow persistence, an admin-auth bootstrap, and key-lifecycle management, breaking its stateless design. If issuance becomes a need later, it belongs in a sidecar service, not the fork.
- **Single shared key.** Rejected in favour of multiple comma-separated keys to enable per-consumer revocation and zero-downtime rotation.
- **Protect every route (including `/health`, `/version`, `/prometheus/metrics`).** Rejected. Load balancers and Prometheus scrapers require credential-free access; the upstream Basic Auth behaviour of protecting everything is an operational footgun we are not inheriting. Only `/forms/*` and `/debug` are protected; the rest are explicitly `Public: true` on the `api.Route` struct.
- **Per-route allowlist hardcoded in the api module.** Rejected in favour of a `Public bool` field on `api.Route`, mirroring the existing `DisableTelemetry` pattern. Each module declares its own routes' auth requirement; the api module stays decoupled.

## Consequences

- `--api-enable-basic-auth`, `GOTENBERG_API_BASIC_AUTH_USERNAME`, and `GOTENBERG_API_BASIC_AUTH_PASSWORD` remain registered as deprecated and log a warning at startup if set. They have no effect. Scheduled for removal one fork-release cycle after this ADR.
- Failed auth returns `401` with Echo's default body for both missing and invalid keys; no signal to an attacker about which case occurred. The rejected key is never logged or returned.
- Startup fails fast if `--api-enable-api-key=true` and `GOTENBERG_API_KEYS` is empty, all-whitespace, or contains only entries shorter than 16 characters.
- Key comparison loops through every configured key with `subtle.ConstantTimeCompare` and does not short-circuit on first mismatch, to avoid leaking the configured key count via timing.
- Auth failures emit a `WARN`-level structured log (`method`, `path`, `remote_ip`, `correlation_id`, `reason`) and increment an OTEL counter `api.auth.failures` with `reason` and `route` attributes.

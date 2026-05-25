# Implementation Plan — ADR 0001: x-api-key replaces Basic Auth

**Source of truth (design):**

- [`docs/adr/0001-x-api-key-replaces-basic-auth.md`](../adr/0001-x-api-key-replaces-basic-auth.md)
- [`docs/adr/0001-x-api-key-replaces-basic-auth.html`](../adr/0001-x-api-key-replaces-basic-auth.html)

**Plan strategy:** Single PR, code-first, test-alongside. Internal fork; reviewer is the operator. All design decisions are settled by the ADR and must not be relitigated here.

---

## Goals (success criteria)

- **G1.** When `--api-enable-api-key=true` and `GOTENBERG_API_KEYS` is configured, every `POST /forms/*` request and `GET /debug` requires a matching `x-api-key` header.
- **G2.** `/health`, `/version`, `/`, `/favicon.ico`, and `/prometheus/metrics` are reachable without any `x-api-key` regardless of flag state.
- **G3.** `--api-enable-basic-auth`, `GOTENBERG_API_BASIC_AUTH_USERNAME`, and `GOTENBERG_API_BASIC_AUTH_PASSWORD` remain registered as deprecated and log a single startup WARN if set. They do nothing.
- **G4.** Startup fails fast (non-zero exit, clear error in `Provision`) if `--api-enable-api-key=true` and `GOTENBERG_API_KEYS` is unset, empty, all-whitespace, or contains only entries shorter than 16 characters after trimming.
- **G5.** A failed auth response is HTTP `401` with Echo's default body; missing-vs-invalid is indistinguishable to the caller; no `WWW-Authenticate` header is sent.
- **G6.** Each auth failure emits one structured `WARN` log line with fields `method`, `path`, `remote_ip`, `correlation_id`, `reason` (`"missing"` or `"invalid"`) and increments OTEL counter `api.auth.failures` with attributes `{reason, route}`. The rejected key is never present in any log or response.
- **G7.** Key comparison loops through every configured key with `subtle.ConstantTimeCompare` and does not short-circuit on first mismatch.
- **G8.** A dedicated integration tag `api-key-auth` and unit tests in `middlewares_test.go` + `api_test.go` cover all branches above.

---

## Contracts

- **C1.** `pkg/modules/api.Route` gains an exported field `Public bool` (zero value = protected). Mirrors the existing `DisableTelemetry` pattern.
- **C2.** `pkg/modules/api.Api` struct fields `basicAuthUsername` and `basicAuthPassword` are removed; a new field `apiKeys []string` replaces them.
- **C3.** New CLI flag `--api-enable-api-key` (bool, default `false`).
- **C4.** New env var `GOTENBERG_API_KEYS` (comma-separated, read via `gotenberg.StringEnv`).
- **C5.** OTEL instrument `api.auth.failures` (int64 counter) created with attributes `reason` (`"missing"` \| `"invalid"`) and `route` (request path).
- **C6.** No new exported types or interfaces beyond field additions to `api.Route` and `api.Api`.

---

## Discovered facts (codebase grounding)

These were verified at plan time; do not re-discover during implementation unless a file has changed.

| Fact                                                                                                                         | Source                                                |
| ---------------------------------------------------------------------------------------------------------------------------- | ----------------------------------------------------- |
| `/health` is already public — registered without `securityMiddleware`                                                        | `pkg/modules/api/api.go:570-583`                      |
| `/version` is currently protected via `securityMiddleware` — must be flipped to public                                       | `pkg/modules/api/api.go:586-592`                      |
| `/` and `/favicon.ico` are currently protected — must be flipped to public                                                   | `pkg/modules/api/api.go:546-561`                      |
| `/debug` is currently protected — stays protected (with `apiKeyMiddleware` instead)                                          | `pkg/modules/api/api.go:594-603`                      |
| `/prometheus/metrics` is registered via `Router.Routes()` interface — uses the new `Public: true` field                      | `pkg/modules/prometheus/prometheus.go:181-196`        |
| `gotenberg.Meter()` is already in use in the api module — counter wiring pattern exists                                      | `pkg/modules/api/middlewares.go:170`                  |
| Basic Auth middleware currently mounted via a `securityMiddleware` variable, then applied per route in the registration loop | `pkg/modules/api/api.go:510-525` and `api.go:546-602` |
| Existing Basic Auth uses `subtle.ConstantTimeCompare` — reuse this primitive                                                 | `pkg/modules/api/middlewares.go:319-328`              |

---

## Task list (sequenced)

Tasks are grouped into six phases. Within a phase, ordering is not strict; across phases it is.

### Phase A — Structural prep

- **T1.** Add `Public bool` field to `api.Route` struct in `pkg/modules/api/api.go:74` (Godoc-comment it; mirror `DisableTelemetry`'s position and tone).
- **T2.** Set `Public: true` on the route returned by `pkg/modules/prometheus/prometheus.go:186-194`.

### Phase B — New auth implementation

- **T3.** Add `apiKeyMiddleware(keys []string, logger *slog.Logger, counter metric.Int64Counter) echo.MiddlewareFunc` in `pkg/modules/api/middlewares.go`.
  - Read header value: `c.Request().Header.Get("X-Api-Key")` (Go canonicalises to `X-Api-Key`).
  - If empty: emit 401 (Echo's default), WARN log with `reason="missing"`, counter `+1` with `reason="missing"`. Return.
  - Otherwise: iterate **all** configured keys; for each, call `subtle.ConstantTimeCompare([]byte(header), []byte(k))`. Track match in an `int` accumulator (`matched |= ConstantTimeCompare`). Do not `return` or `break` early in the loop.
  - After the loop: if `matched == 1` → call `next(c)`. Else → 401, WARN with `reason="invalid"`, counter `+1` with `reason="invalid"`.
  - Counter is created **once** at middleware construction via `gotenberg.Meter().Int64Counter("api.auth.failures", ...)` and captured in the closure.
  - Log fields: `method`, `path` (use `c.Path()`), `remote_ip` (`c.RealIP()`), `correlation_id` (read from configured correlation header), `reason`. **Never** include the key value or any fingerprint of it.
- **T4.** Update `Api` struct in `pkg/modules/api/api.go:40-41`: delete `basicAuthUsername` and `basicAuthPassword`; add `apiKeys []string`.
- **T5.** Register `--api-enable-api-key` flag near the existing auth flag at `api.go:199`. In `Provision()` (around `api.go:265-278`):
  - If `--api-enable-api-key=true`, read `GOTENBERG_API_KEYS` via `gotenberg.StringEnv`.
  - Split on `,`, trim each entry's whitespace, drop empties.
  - If the resulting slice is empty → return an error from `Provision` (Gotenberg will fail to start).
  - For each surviving key, if `len(k) < 16` → return an error naming which key index is too short (do **not** include the key value in the error message).
  - On success, set `a.apiKeys = filtered`.

### Phase C — Wire & deprecate

- **T6.** Deprecate the existing flags in `Descriptor()`:
  - `fs.MarkDeprecated("api-enable-basic-auth", "removed; use --api-enable-api-key instead")`.
  - In `Provision()`, if `GOTENBERG_API_BASIC_AUTH_USERNAME` or `GOTENBERG_API_BASIC_AUTH_PASSWORD` is set in env, log one WARN-level message and continue. Do not read or act on the values.
- **T7.** Modify the per-route middleware loop at `api.go:522-543`:
  - Remove the `securityMiddleware` variable declared at `api.go:510-520`.
  - Inside the loop, apply `apiKeyMiddleware(...)` to `middlewares` **only when** `!route.Public && len(a.apiKeys) > 0`. If either condition fails, do not add an auth middleware (route remains open).
- **T8.** Modify the hardcoded routes:
  - `api.go:546-552` (`/`): drop the `securityMiddleware` argument.
  - `api.go:555-561` (`/favicon.ico`): drop the `securityMiddleware` argument.
  - `api.go:586-592` (`/version`): drop the `securityMiddleware` argument.
  - `api.go:594-603` (`/debug`): replace `securityMiddleware` with conditional `apiKeyMiddleware(a.apiKeys, ...)` when `len(a.apiKeys) > 0`; otherwise no auth.
  - `api.go:570-583` (`/health`): leave untouched.
- **T9.** Delete the now-unused `basicAuthMiddleware` function from `pkg/modules/api/middlewares.go:319-328`.

### Phase D — Tests

- **T10.** Add table-driven unit tests for `apiKeyMiddleware` to `pkg/modules/api/middlewares_test.go`. Cases (at minimum):
  - Header missing → 401, log fired with `reason=missing`.
  - Header empty string → 401, `reason=missing`.
  - Single key configured, exact match → handler invoked.
  - Single key configured, wrong value → 401, `reason=invalid`.
  - Three keys configured, header matches last → handler invoked.
  - Three keys configured, header matches none → 401, `reason=invalid`.
  - Verify loop does not short-circuit: provide a long key list with one match in last position and assert all entries were compared (via a counter wrapper or by inspecting timing variance bounds — at minimum, verify behaviour is independent of match position).
- **T11.** Add unit tests for `Provision`-time validation to `pkg/modules/api/api_test.go`:
  - Flag true, env unset → error.
  - Flag true, env = `""` → error.
  - Flag true, env = `" , , "` → error (all entries empty after trim).
  - Flag true, env = `"short"` (under 16 chars) → error.
  - Flag true, env = `"<32-char-key1>,<32-char-key2>"` → success, `apiKeys` len == 2.
  - Flag true, env = `"<32-char>,,<32-char>"` → success, empties dropped, `apiKeys` len == 2.
  - Flag true, env contains one short key among long keys → error (whole startup fails).
- **T12.** Create `test/integration/features/api_key_auth.feature` with tag `@api-key-auth`. Scenarios (at minimum):
  - Given the API runs with no key configured, when I POST `/forms/chromium/convert/url`, then I get 2xx.
  - Given the API runs with one key configured, when I POST `/forms/chromium/convert/url` with no header, then I get 401.
  - Given the API runs with one key configured, when I POST with a wrong key, then I get 401.
  - Given the API runs with one key configured, when I POST with the correct key, then I get 2xx.
  - Given the API runs with keys configured, when I GET `/health` with no key, then I get 200.
  - Given the API runs with keys configured, when I GET `/version` with no key, then I get 200.
  - Given the API runs with keys configured, when I GET `/prometheus/metrics` with no key, then I get 200.
  - Given the API runs with keys configured, when I GET `/debug` with no key, then I get 401.
  - Given `--api-enable-api-key=true` and `GOTENBERG_API_KEYS` unset, the container exits non-zero on start.
- **T13.** Add step definitions in `test/integration/scenario/` to inject the `x-api-key` header on configurable steps. Reuse existing HTTP-request helpers.

### Phase E — Config & operator docs

Phase D and Phase E may proceed in parallel after Phase C.

- **T14.** `compose.yaml`: comment out `GOTENBERG_API_BASIC_AUTH_USERNAME` and `GOTENBERG_API_BASIC_AUTH_PASSWORD` lines (or remove if the file does not pass them through). Add `GOTENBERG_API_KEYS=` and `API_ENABLE_API_KEY=false` to the env block with explanatory inline comments.
- **T15.** `Makefile` env-default block (around line 26-32 where `API_ENABLE_BASIC_AUTH=false` lives): keep `API_ENABLE_BASIC_AUTH=false` (deprecation cycle), add `API_ENABLE_API_KEY=false` and `GOTENBERG_API_KEYS=`.
- **T16.** Bruno collection (`.bruno/`):
  - Inspect `.bruno/environments/` if present. Add a collection variable `api_key` with a placeholder value.
  - For every `.bru` file whose path matches `/forms/*` or `/debug`, add a header line `x-api-key: {{api_key}}`.
  - Append a paragraph to `.bruno/README.md` describing the new variable and how operators populate it locally.
- **T17.** README/internal runbook: one paragraph describing how to enable the feature and one `curl -H "x-api-key: ..."` example. Skip if your fork has no public-facing README and the runbook lives elsewhere.

### Phase F — Verification gates

All four gates must pass before merge.

- **V1.** `make fmt && make lint && make prettify && make lint-prettier` — zero warnings.
- **V2.** `make test-unit` — passes.
- **V3.** `make build && make test-integration TAGS=api-key-auth` — passes. (Then re-run the relevant existing tags — at minimum `chromium-convert-html`, `pdfengines-merge` — to confirm no regression on already-protected routes.)
- **V4.** Manual smoke via `make build && make run` with `API_ENABLE_API_KEY=true GOTENBERG_API_KEYS=<two test keys>`:
  - `curl http://localhost:3000/health` → 200, no header sent.
  - `curl http://localhost:3000/prometheus/metrics` → 200, no header sent.
  - `curl -X POST http://localhost:3000/forms/chromium/convert/url -F url=https://example.com` → 401.
  - Same request with `-H "x-api-key: <wrong>"` → 401.
  - Same request with `-H "x-api-key: <correct>"` → 200 + PDF.
  - `curl -H "x-api-key: <correct>" http://localhost:3000/debug` → 200.
  - `curl http://localhost:3000/debug` → 401.

---

## Risks and watch-outs

- **Middleware-chain ordering.** `apiKeyMiddleware` must mount before `contextMiddleware` in the per-route stack so unauthenticated requests do not consume body-limit / file-staging work. The current Basic Auth flow already follows this order; preserve it.
- **Counter creation cost.** Create the `Int64Counter` once at middleware construction (during `Start()`), not per-request. Capture it in the closure returned to Echo. Re-registering a counter per request will silently work but allocates unnecessarily.
- **Deprecation WARN-once.** The intent is "log once at startup if deprecated env vars are present." Place that WARN in `Provision`, not in any per-request path. Avoid duplicating the WARN across both deprecated env vars — log them as a single combined message if both are set.
- **`X-Forwarded-For` accuracy.** The `remote_ip` field uses `c.RealIP()`. If Gotenberg sits behind an L7 proxy / ingress that does not forward client IPs correctly, the field will report the proxy IP. Operationally accept this; do not invent a fallback parser.
- **Bruno environment file may not exist.** If `.bruno/environments/` is empty or absent, T16 needs to create the environment scaffold rather than add to an existing one. Inspect first.

---

## Out of scope (per ADR 0001)

- Dynamic key issuance endpoint or any persistence of keys.
- Per-key labels, scopes, or consumer attribution in logs.
- A configurable header name. The header is literally `x-api-key`.
- In-process rate limiting of auth failures (the OTEL counter enables external alerting; in-process rate limiting is a separate feature, deliberately deferred).
- Hashing keys at rest in the env (operator's secrets-management layer handles this).

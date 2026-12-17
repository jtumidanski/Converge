# Backend Audit — task-006-forgejo-provider (changed Go packages)

- **Service Path:** apps/backend (changed packages only, range 182cc9c..26198e6)
- **Guidelines Source:** backend-dev-guidelines skill, with the CLAUDE.md deviations (no GORM/api2go/logrus; `log/slog` injected; `session.json` is the entity; pipeline steps are plain functions)
- **Date:** 2026-12-17
- **Build:** PASS (`go build ./...`)
- **Tests:** 280 passed, 0 failed (targeted: `./internal/provider/... ./internal/config ./internal/gitx ./internal/auth ./internal/app`, `-count=1`; the full suite was not re-run, per the brief)
- **Overall:** PASS (no FAIL checks; 4 non-blocking WARN items)

## Scope

`git diff --name-only 182cc9c..26198e6 -- '*.go'`: `internal/app`, `internal/auth`, `internal/config`, `internal/gitx`, `internal/provider` (+ `factory`, `forgejo`, `github`). No `internal/api` files changed, so no REST handler (`resource.go`) is in scope.

## Domain Discovery

| Package | Class | Notes |
|---|---|---|
| internal/provider | Domain (has model.go) | Immutable provider models + builders; new shared `scan.go` (MergedScanner), `HasNextLink` |
| internal/auth | Domain (has model.go) | Hosted-mode accounts/providers; SQL in store.go only |
| internal/provider/forgejo | Support (adapter) | New Forgejo/Gitea client; no model.go/resource.go |
| internal/provider/factory | Support | Single client constructor for standalone + hosted |
| internal/provider/github | Support (adapter) | Scan cache extracted to provider.MergedScanner |
| internal/config | Support | Kind parsing, BASE_URL requirement |
| internal/gitx | Support | CA-trust env forwarding |
| internal/app | Support (wiring) | Uses factory.New |

No sub-domain (action-event) packages are in scope; SUB-* not applicable.

## Domain Checklist Results

### internal/provider

| ID | Check | Status | Evidence |
|----|-------|--------|----------|
| DOM-01 | builder.go exists | PASS | apps/backend/internal/provider/builder.go:29 (`RepositoryBuilder.Build` validates via `gitx.ValidateRepoFullName`); forgejo uses builders at forgejo/mapping.go:22, :42, :84 |
| DOM-02 | ToEntity() | N/A | No persisted entity (CLAUDE.md deviation; provider data is never stored) |
| DOM-03 | Make(Entity) | N/A | Same as DOM-02. Wire→model mapping is `toModel` at forgejo/mapping.go:21, :41, :83, :119 and every error is returned |
| DOM-04 | Transform | N/A | No rest.go in package; REST lives in internal/api (unchanged) |
| DOM-05 | TransformSlice | N/A | Same as DOM-04 |
| DOM-06 | Processor logger type | N/A | No processor; clients log nothing (design.md "Logging"), slog deviation |
| DOM-07 | Handlers pass logger | N/A | No handlers in scope |
| DOM-08 | POST/PATCH RegisterInputHandler | N/A | No handlers in scope |
| DOM-09 | Transform errors handled | PASS (mapping analogue) | forgejo/list.go:72-75, :102-105, :149-152; forgejo/client.go:133-136; forgejo/mapping.go:102-105 — no `_ =` on mapping results |
| DOM-10 | Lazy providers | N/A | No database providers; HTTP fetch closures are lazy (forgejo/list.go:64, :94) |
| DOM-11 | No os.Getenv in handlers | PASS | No handlers in scope; `grep os.Getenv internal/provider` → 0 matches |
| DOM-12 | No cross-domain logic in handlers | N/A | No handlers in scope |
| DOM-13 | Handlers don't call providers | N/A | No handlers in scope |
| DOM-14 | No direct entity writes in handlers | N/A | No handlers / no DB |
| DOM-15 | administrator.go for writes | N/A | Package is read-only against upstream APIs |
| DOM-16 | Error → HTTP status mapping | PASS (upstream→sentinel) | provider/httpjson.go:20-22 `NewStatusError` → `ErrAuth`/`ErrNotFound`/`ErrUnavailable`; verified by forgejo/pulls_test.go:207-224 |
| DOM-17 | JSON:API interface | N/A | No REST models in package |
| DOM-18 | Flat request models | N/A | No request models in package |
| DOM-19 | Table-driven tests | WARN | Table + t.Run: factory/factory_test.go:15-26, provider/httpjson_test.go:49, forgejo/list_test.go:53-63. Tables WITHOUT t.Run: forgejo/pulls_test.go:118, :208. Many single-scenario tests (forgejo/client_test.go:52-106, scan_test.go:50-121). testing-guide.md:39 says "Prefer", so WARN not FAIL |

### internal/auth

| ID | Check | Status | Evidence |
|----|-------|--------|----------|
| DOM-01 | builder.go exists | N/A (unchanged) | Pre-existing package; this branch only touches kind parsing/base URL. Model is validated through `NewUser`/`NormalizeBaseURL` (auth/model.go:83-97) |
| DOM-02/03 | ToEntity / Make | N/A | SQL row scanners in store.go (CLAUDE.md: store.go is the only SQL file); unchanged here |
| DOM-04..08 | REST / handler items | N/A | No REST in package; internal/api unchanged |
| DOM-09 | Errors handled | PASS | auth/providers.go:109-111, :121-124; auth/resolver.go:137-140; auth/verify.go:34-37 |
| DOM-11 | No os.Getenv in handlers | PASS | `grep os.Getenv internal/auth` → 0 matches |
| DOM-12 | Cross-domain orchestration in service layer | PASS | Client construction centralised in provider/factory/factory.go:20-31, used by auth/resolver.go:137 and auth/verify.go:34 and app/app.go:265 (removed duplicate `buildClient`) |
| DOM-15 | Writes via store | PASS (unchanged) | providers.go UpdateProvider writes through the store; no new SQL outside store.go |
| DOM-16 | Error mapping | PASS | auth/providers.go:196 and auth/model.go:87, :94 wrap `ErrInvalidInput` (mapped to 400 by api, unchanged) |
| DOM-19 | Table-driven tests | PASS | auth/providers_test.go:690-703 (`cases := []struct` + `t.Run`) |

## Security Review

| ID | Check | Status | Evidence |
|----|-------|--------|----------|
| SEC-01 | JWT/TLS verified | PASS | No JWT in scope. `grep -rn 'InsecureSkipVerify\|TLSClientConfig\|ParseUnverified' apps/backend` → 0 matches. HTTP client is a plain `&http.Client{Timeout: ...}` (app/app.go:262) using system trust |
| SEC-02 | Token never in argv/remote URL | PASS | forgejo/client.go:152-163 → gitx/credentials.go:20-32 emits only `GIT_CONFIG_COUNT/KEY_0/VALUE_0`; scoped to `scheme://host` of clone URL. `CloneURL` (client.go:149) returns the server URL unchanged (no userinfo). Token added to per-invocation redaction list (client.go:161). API token only in `Authorization` header (client.go:79). Errors carry method+path+status only (provider/errors.go:45-51, httpjson.go:17,22,26). Covered by forgejo/secret_test.go:16 |
| SEC-03 | Base URL / redirect validation | PASS (with WARN) | config/config.go:368-374 and auth/model.go:83-97 require absolute http(s) with host; base URL now required for forgejo/gitea (config.go:37-40). Kind change without a new URL forces re-validation (auth/providers.go:107-125). Repo full names validated in builder (provider/builder.go:34), change numbers at forgejo/client.go:104,116, target branch at provider/scan.go:155; query values are `url.Values`-encoded (forgejo/list.go:53-59). See WARN-2/WARN-3 |
| SEC-04 | No hardcoded secrets; CA env forwarding safe | PASS | gitx/exec.go:97-105 forwards only `GIT_SSL_CAINFO`/`GIT_SSL_CAPATH` (paths), empty values skipped; `GIT_SSL_NO_VERIFY` explicitly not forwarded and tested (gitx/exec_test.go:108-137). No secrets in source |

## Summary

### Blocking (must fix)
- None.

### Non-Blocking (should fix)
- **WARN-1 (DOM-19):** forgejo/pulls_test.go:118 and :208 loop over case tables without `t.Run`, so a failure aborts the remaining cases and is not named. Most other new forgejo tests are single-scenario.
- **WARN-2 (SEC-02/SEC-03):** the git credential header is scoped to the host of the server-returned `clone_url` (forgejo/mapping.go:18,29 → forgejo/client.go:154), not to the configured base URL host, and `http://` is accepted (gitx/credentials.go:22). A Forgejo instance whose `ROOT_URL` is `http://` or names a different host gets the token sent there over that scheme. This is the same pattern GitHub/GitLab already use (github/client.go:259, gitlab/client.go:268), so it is not a regression. Self-hosted forges make a mismatched ROOT_URL far more likely, though.
- **WARN-3 (SEC-03, pre-existing, widened):** in hosted mode the base URL is user-supplied and only checked for http(s)+host (auth/model.go:93-95). The server makes authenticated requests to any host, including internal addresses (SSRF surface). Forgejo/Gitea are the kinds most likely to sit on private networks. The `//nolint:gosec // G704` rationale at provider/httpjson.go:14 ("not from user-supplied URLs") is inaccurate for hosted mode.
- **WARN-4 (anti-patterns.md:23 spirit):** gitx/exec.go:100-104 calls `os.Getenv` on every git invocation instead of reading once and injecting via `ExecRunnerOptions`. `app.New` takes an injected `env []string`, which these variables bypass. This is not a handler, so DOM-11 does not apply. PATH (exec.go:87) already sets the precedent.

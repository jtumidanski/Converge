# task-006 review follow-ups (pre-PR)

Source: `audit-backend.md` warnings 1 and 2 (backend-guidelines-reviewer,
range 182cc9c..26198e6). Both predate task-006, but the user chose to fix
them in this PR:

- **Fix A:** cover all three providers.
- **Fix B:** add a hosted-mode block now.

The controller's rulings are marked **Ruling**.

## Fix A — scope the git credential to the configured provider origin

**Problem.** `AuthorizeGit` in `internal/provider/{github,gitlab,forgejo}/client.go`
passes `repo.CloneURL()` to `gitx.CredentialEnv`. That value is the
server-reported clone URL. So the `Authorization` extraheader is scoped to
whatever scheme and host the server reports. This leaks the token in two
cases:

- a misconfigured instance (for example a Forgejo `ROOT_URL` naming another
  host, or `http://`);
- a hostile API response.

**Required behaviour.** Before building credential env, each provider's
`AuthorizeGit` checks the clone URL against the provider's configured base
URL. On a mismatch it returns an error, emits no credential env and declares
no secrets.

- Put the check in one shared helper in package `provider`, for example
  `provider.CheckCloneOrigin(kind Kind, baseURL, cloneURL string) error`.
  Do not copy the check into each client.
- **Scheme:** the clone URL scheme must equal the base URL scheme exactly. An
  https base never authorizes an http clone.
- **Host** is compared case-insensitively and includes the port:
  - GitLab, Forgejo and Gitea: the clone host must equal the base URL host.
  - GitHub (**Ruling**): the API base is not the clone host. Accept either
    `cloneHost == baseHost` (GHES, where the base is `https://ghe.example/api/v3`)
    or `"api." + cloneHost == baseHost` (`api.github.com` → `github.com`;
    `api.SUB.ghe.com` → `SUB.ghe.com`). Nothing else.
- The error must wrap a sentinel that the review layer already maps to a
  sensible user-facing failure. Check how `AuthorizeGit` errors surface today
  in `internal/review`, and reuse an existing error. Do not add a new error
  code unless none fits; if you add one, say why in the report. The message
  must name the clone host and the expected host, and must never contain the
  token.
- Tests:
  - a table test for the helper, covering each kind: match, host mismatch,
    scheme downgrade, port mismatch, the github `api.` rule, and that
    `evilapi.github.com` gets no prefix trick;
  - per provider, one `AuthorizeGit` mismatch test asserting the error, that
    `spec.Env` is unchanged, and that `spec.Secrets` is unchanged.
- Existing tests whose fixture clone URLs point at a different host than
  the base URL (httptest servers and so on) must be fixed by making the
  fixture consistent. Do not loosen the check.

## Fix B — block internal addresses for hosted-mode provider traffic

**Problem.** In hosted mode, users register arbitrary http(s) base URLs
(`auth.NormalizeBaseURL`, `internal/auth/model.go:82`). The server then
sends authenticated requests to those URLs, which makes the server an SSRF
proxy into the cluster network.

Also, the `//nolint:gosec` justification at
`internal/provider/httpjson.go:14` falsely says the URLs are not
user-supplied. Correct the justification to name the hosted-mode guard. Do
not just delete it.

**Required behaviour (hosted mode only; standalone is unchanged).**

1. **New config.** `CONVERGE_PROVIDER_ALLOWED_HOSTS` takes a comma-separated
   list of hostnames, optionally `host:port`.
   - Matching is exact and case-insensitive. Wildcards are not supported
     (**Ruling**: keep it simple).
   - Parse it in `internal/config` next to the other `CONVERGE_*` variables.
   - Empty or unset means no exemptions.
   - Reject entries containing a scheme, a path or whitespace, with a
     `config.Error`.
   - Standalone mode ignores the variable, matching how hosted-only
     variables are treated today.
2. **Blocked destinations** (**Ruling**), for both IPv4 and IPv6:
   - loopback, private (RFC 1918 and `fc00::/7`), link-local unicast and
     multicast, unspecified, and CGNAT `100.64.0.0/10`;
   - IPv4-mapped IPv6 forms of all of these.
   - Put this in one predicate, in a small new package
     (`internal/netguard` is suggested). `gitx` must still import nothing
     from the module.
3. **Connect-time enforcement.** In `internal/app/app.go`, when
   `cfg.Mode == ModeHosted`, the provider `http.Client` gets a Transport
   that:
   - clones `http.DefaultTransport`, keeping `Proxy: ProxyFromEnvironment`;
   - uses a `DialContext` that dials normally when the target host is in
     the allowlist;
   - otherwise dials with a `net.Dialer.Control` that rejects blocked IPs,
     so the check runs after DNS resolution and defeats rebinding.

   The rejection error wraps a sentinel that maps to the existing
   provider-unavailable / invalid-config path. Do not leak the resolved IP
   to the client; logging it at debug is fine.

   Confirm nothing else shares `httpClient` that should not be guarded. If
   something does, give it a separate client.
4. **Registration-time check.** In hosted mode, creating or updating a user
   provider rejects a base URL whose host is not allowlisted and is either:
   - an IP literal in a blocked range, or
   - a name that resolves, via an injectable resolver so tests need no DNS,
     only to blocked addresses.

   The user gets the existing invalid-input error with a clear message such
   as "base url resolves to a private or internal address; ask the operator
   to allow this host".

   Find where hosted provider create/update calls `NormalizeBaseURL` and add
   the check there, or in the auth service, without changing standalone
   config loading. If any address is public, accept it: connect-time
   enforcement is the real gate.
5. **Git subprocess** (**Ruling**): git does not go through the Go dialer.
   Fix A pins the clone host to the base host, and step 4 vets that host at
   registration, so no git-level hook is added. The residual gap is DNS
   rebinding between API calls and the clone. Document it in the README in
   one sentence; do not build more.
6. **Frontend.** No code change is expected; the error text surfaces
   through the existing form error path. Confirm that, and change nothing
   unless it is broken.
7. **Docs.**
   - README hosted-mode section: document `CONVERGE_PROVIDER_ALLOWED_HOSTS`,
     what is blocked, and that a LAN or cluster-internal forge (such as a
     self-hosted Forgejo) must be listed.
   - If there is a deploy, env or example manifest in the repo for hosted
     mode, add the variable there, commented.
8. **Tests:**
   - config parsing: valid, invalid entries, ignored in standalone;
   - the predicate table, including mapped IPv6 and CGNAT edges;
   - a dialer test against an `httptest` server on 127.0.0.1: blocked
     without an allowlist entry, allowed when `127.0.0.1:<port>` or
     `127.0.0.1` is allowlisted;
   - the registration check with a fake resolver;
   - an app-level hosted-mode wiring test, if one exists to extend.
   - Existing hosted-mode integration tests that talk to httptest servers
     on loopback must keep passing. Configure the allowlist in those tests;
     do not weaken the guard.

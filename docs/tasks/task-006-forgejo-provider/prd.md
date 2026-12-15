# Forgejo (and Gitea) Provider — Product Requirements Document

Version: v1
Status: Draft
Created: 2026-12-15
---

## 1. Overview

Converge reviews merged pull/merge requests from configured providers. Today
`TYPE` accepts only `github` and `gitlab`. Teams that self-host Forgejo (or its
upstream, Gitea) cannot point Converge at their instance at all, even though
the review pipeline (mirror, landing resolution, reconstruction, diff) does not
depend on which forge the commits came from.

This task adds a provider implementation that talks to the Forgejo REST API
(`/api/v1`) and exposes it under two kinds: `forgejo` and `gitea`. Forgejo
began as a Gitea fork and the two still share the `/api/v1` surface Converge
needs, so both kinds use one client. Only `forgejo` is the target that is
tested end to end. `gitea` is an alias that keeps its own kind label so the UI
reports what the operator configured.

The provider must work in both operating modes: standalone (`PROVIDERS__*`
environment variables) and hosted multi-user mode (per-user provider
configurations, introduced by task-005, which is still in flight). Instances
signed by a private CA are supported through the system trust store, with no
new TLS configuration.

## 2. Goals

Primary goals:
- Accept `TYPE=forgejo` and `TYPE=gitea` for standalone providers.
- Implement every `provider.GitProvider` operation against Forgejo's
  `/api/v1`: list repositories, list branches, get repository, list merged
  changes, get change, get change commits, clone URL, git authorization.
- Let reviewers start a review of a merged Forgejo PR with the existing flow
  and get results identical in kind to GitHub and GitLab reviews.
- Allow `forgejo`/`gitea` as provider kinds in hosted mode (task-005) when
  creating or editing a provider through the UI and API.
- Show the kind in the frontend and update the repository-input hints so they
  mention Forgejo/Gitea.
- Document configuration, including private-CA trust through the system
  trust store.

Non-goals:
- Per-provider CA files, `INSECURE_SKIP_VERIFY`, or any other new TLS option.
- Codeberg- or Gitea-specific behaviour beyond the shared `/api/v1` surface.
  `gitea` is accepted but not certified against a live Gitea instance.
- OAuth application login, webhooks, posting review comments back to the
  forge, and Forgejo Actions/CI status.
- New landing strategies for squash or rebase merges. The existing
  `LandingCandidates` order is reused.
- Changes to the review pipeline, mirror, workspace, or diff packages.

## 3. User Stories

- As an operator, I want to set `PROVIDERS__HOME__TYPE=forgejo` with my
  instance root and a token so that Converge can review PRs on my self-hosted
  Forgejo.
- As an operator whose Forgejo uses a private CA, I want the documented
  system-trust-store setup (`SSL_CERT_DIR`/`SSL_CERT_FILE`, or adding the CA to
  the image) to work for both API calls and git clones, with no extra Converge
  configuration.
- As a reviewer, I want to pick my Forgejo provider, search its repositories,
  pick a target branch, select merged PRs, and get a combined review, just as
  with GitHub.
- As a reviewer, I want to paste a Forgejo repository URL (e.g.
  `https://git.example.com/owner/repo`) into the repository input and have it
  resolve to `owner/repo`.
- As a hosted-mode user, I want to choose Forgejo or Gitea as the kind when I
  add a provider so that I can use my own instance and token.
- As an operator, I want a misconfigured Forgejo provider (missing base URL,
  bad URL, missing token) to fail at startup and name the offending variable.

## 4. Functional Requirements

### 4.1 Configuration (standalone)

- **FR-1.1** `PROVIDERS__<NAME>__TYPE` accepts `github`, `gitlab`, `forgejo`,
  `gitea`, matched case-insensitively as today. Any other value fails with
  `must be github, gitlab, forgejo, or gitea`.
- **FR-1.2** For `forgejo` and `gitea`, `BASE_URL` is required. A missing one
  fails with `is required for forgejo providers` or
  `is required for gitea providers`.
- **FR-1.3** `BASE_URL` is the instance root (e.g. `https://git.example.com`
  or `https://example.com/forgejo` for a sub-path install). It goes through the
  existing absolute-http(s) check and has its trailing `/` trimmed. The client
  appends `/api/v1`. A value that already ends in `/api/v1` is accepted as
  written; it is not normalized, so requests go to `.../api/v1/api/v1` and fail.
  The README warns about this, and no special handling is added.
- **FR-1.4** `TOKEN` and `DISPLAY_NAME` behave the same as for the other kinds.
- **FR-1.5** `config.Kind` and `provider.Kind` gain `KindForgejo = "forgejo"`
  and `KindGitea = "gitea"`. `internal/app` constructs the Forgejo client for
  both, passing the configured kind so `Kind()` reports it faithfully.

### 4.2 Provider client (`internal/provider/forgejo`)

The design phase must check every endpoint, query parameter, header, and JSON
field below against the Forgejo API docs/swagger
(`<instance>/api/swagger` or upstream Forgejo source), not memory. The
mappings are the intended behaviour. Exact field names are confirmed during
design.

- **FR-2.1 Auth header.** Every API request sends
  `Authorization: token <TOKEN>`. The token never appears in URLs, logs, or
  errors.
- **FR-2.2 ListRepositories.** Lists repositories the token can access,
  paginated with the shared `provider.Page`. When `search` is non-empty, the
  filter is applied either server-side (repo search endpoint) or with the
  existing `filterwalk` helper, whichever design confirms correct for
  user-accessible repos. Results map to `provider.Repository` with `full_name`,
  `name`, owner login as namespace, `default_branch`, `html_url`, and
  `clone_url`.
- **FR-2.3 ListBranches.** Lists branches of `owner/repo` with pagination and
  an optional substring filter. `isDefault` is set by comparing against the
  repository's default branch. Each branch carries its commit SHA, validated
  by `gitx.ValidateSHA`.
- **FR-2.4 GetRepository.** Fetches `owner/repo`. A 404 maps to
  `provider.ErrNotFound`.
- **FR-2.5 ListMergedChanges.** Lists PRs that are closed and merged
  (`merged == true`) whose base branch equals `targetBranch`, with optional
  title/number substring filtering and the same pagination and ordering
  contract as the GitHub client. Closed-but-unmerged PRs are excluded.
- **FR-2.6 GetChange.** Fetches PR `number` and maps it to
  `provider.ChangeRequest`: number, title, author login, `html_url`, head ref
  (source branch), base ref (target branch), created/merged timestamps, state
  (`merged` when `merged == true`, else `open`/`closed`), `merge_commit_sha`,
  and head SHA. Forgejo has no separate squash SHA, so `squashCommitSHA` is
  left empty. `squashed` is set to true only if the API exposes the merge style
  and it is squash. Otherwise it is false.
- **FR-2.7 GetChangeCommits.** Lists the PR's commits, paginating until all are
  fetched. It returns `provider.ErrTooManyCommits` above the same limit the
  GitHub client enforces. Every SHA is validated.
- **FR-2.8 Pagination.** Uses Forgejo's `page` (1-based) and `limit` query
  parameters. Whether a next page exists is determined from `X-Total-Count`
  and/or the `Link` header (design picks one and documents it). `limit` never
  exceeds the server maximum (design verifies the default `MAX_RESPONSE_ITEMS`).
- **FR-2.9 Error mapping.** Non-2xx responses go through
  `provider.NewStatusError`: 401/403 become `ErrAuth`, 404 becomes
  `ErrNotFound`, 429/5xx/other become `ErrUnavailable` with `Retry-After`
  surfaced. No response body or header value that could contain secrets is
  included.
- **FR-2.10 CloneURL.** Returns the repository's `clone_url` (HTTPS).
- **FR-2.11 AuthorizeGit.** Attaches credentials only through
  `GIT_CONFIG_COUNT`/`GIT_CONFIG_KEY_0`/`GIT_CONFIG_VALUE_0`, as the existing
  providers do: an `http.extraHeader` Basic auth built from a username and the
  token. `provider.GitUser` returns the username Forgejo accepts for token
  auth. Design verifies whether any username works or a specific one is
  required, and adjusts `GitUser` for `KindForgejo`/`KindGitea` if needed.
  Credentials never go into argv or the stored remote URL.
- **FR-2.12 Kind.** `Kind()` returns `KindForgejo` or `KindGitea`, whichever
  was configured. `BaseURL()` returns the instance root as configured (no
  `/api/v1`).

### 4.3 Landing

- **FR-3.1** Landing resolution is unchanged. `LandingCandidates()` returns
  `merge_commit_sha`, then the head SHA, skipping empty values. This covers
  merge-commit merges and fast-forward/rebase merges where the head SHA is
  reachable from the target branch. When no candidate is on the target
  branch, the existing review error surfaces (same as for a GitHub
  rebase-merge).

### 4.4 Hosted mode (task-005 integration)

- **FR-4.1** In hosted mode, the per-user provider create/edit API accepts
  `kind` values `forgejo` and `gitea` in addition to `github` and `gitlab`.
  Validation requires a base URL for both, under the same rule as FR-1.2/1.3.
- **FR-4.2** The hosted-mode provider form in the UI offers Forgejo and Gitea
  as kind options. The base URL field is required for them, with
  instance-root helper text.
- **FR-4.3** Hosted-mode provider construction uses the same factory as
  standalone, so one code path builds the Forgejo client in both modes.
- **FR-4.4** Whichever of task-005 and task-006 merges to `main` second
  reconciles the kind lists. If task-006 merges first, FR-4.1–4.3 are done in
  task-005 as part of its rebase, and this PRD's acceptance criteria for
  hosted mode move to task-005's checklist. The design phase records which
  case applies.

### 4.5 Frontend

- **FR-5.1** `ProviderKind` becomes `"github" | "gitlab" | "forgejo" | "gitea"`.
- **FR-5.2** The provider kind badge (`ProviderSelect`) renders the new kinds
  with readable labels (`Forgejo`, `Gitea`), or as today's raw kind string
  if that is the existing convention for all kinds. Design picks one approach
  and applies it to every kind.
- **FR-5.3** The repository-input hint/placeholder text and the
  `parseRepositoryInput` doc comment mention Forgejo/Gitea. For these kinds the
  hint shows the `owner/repo` format and a URL example under the provider's
  base URL. Parsing logic is unchanged, because Forgejo repo URLs are
  `<base>/<owner>/<repo>[.git]`, which the current parser already handles.
  This includes sub-path installs, because parsing compares origin and then
  strips the path. Design must check that sub-path installs
  (`https://host/forgejo/owner/repo`) resolve correctly. If they don't,
  the parser strips the base URL's path prefix before validation.
- **FR-5.4** Vitest coverage for the new kinds in the provider badge and the
  repository-input parsing, including a sub-path base URL case.

### 4.6 Documentation

- **FR-6.1** README provider table: `TYPE` lists all four values. The
  `BASE_URL` row states that Forgejo/Gitea require the instance root and that
  `/api/v1` is appended. A Forgejo example block is added.
- **FR-6.2** README gains a "Private certificate authorities" note. Converge
  uses the system trust store for both provider API calls and git. Add the CA
  to the container/host trust store, or set `SSL_CERT_FILE`/`SSL_CERT_DIR`,
  which Go's TLS and git (OpenSSL/GnuTLS builds) both honour. Design verifies
  the git behaviour for the shipped Docker image and documents the exact
  steps that work there (e.g. mounting the CA and running
  `update-ca-certificates`, or setting `GIT_SSL_CAINFO`).
- **FR-6.3** Token guidance: which Forgejo token scopes are needed (read
  access to repositories and to issues/PRs, plus user read for listing
  repos). Design verifies the exact scope names.

## 5. API Surface

No new endpoints.

- `GET /api/providers` (existing): `attributes.kind` may now be `forgejo` or
  `gitea`. `attributes.baseUrl` is the instance root.
- All repository/branch/change endpoints behave the same for Forgejo
  providers. Error codes stay the same: provider auth failure, not found,
  unavailable, too many commits.
- Hosted mode (task-005) provider create/update payloads: the `kind` enum is
  extended to `github | gitlab | forgejo | gitea`. An invalid kind or a missing
  base URL for forgejo/gitea is rejected with the existing validation-error
  shape.

## 6. Data Model

- `config.Kind` and `provider.Kind`: add `forgejo` and `gitea`.
- No `session.json` schema change. Sessions record the provider ID, not the
  kind, and existing sessions are unaffected.
- Hosted mode (task-005): the stored provider-configuration `kind` field
  accepts the two new values. No migration is needed, because existing rows
  keep `github`/`gitlab`.

## 7. Service Impact

Backend (`apps/backend`):
- `internal/config`: kind constants, TYPE validation, required BASE_URL rule,
  tests.
- `internal/provider`: `model.go` kinds and `provider.go` `GitUser`. New
  package `internal/provider/forgejo` (client, mapping, list, fixture-based
  tests under `testdata/`).
- `internal/app`: construct the Forgejo client for both kinds (shared factory
  with hosted mode).
- Hosted-mode provider validation (task-005 packages), per FR-4.4.
- Package direction is unchanged: `forgejo` imports `provider`, `config`
  (Secret), and `gitx` only, like `github`/`gitlab`.

Frontend (`apps/frontend`):
- `types/models/provider.ts`, `ProviderSelect` badge, repository-input hints,
  `lib/repositoryInput.ts` comment (and its parser, if the sub-path check
  fails), and the hosted-mode provider form (task-005).

Docs: `README.md` provider section and the private-CA note.

## 8. Non-Functional Requirements

- **Security:** The token appears only in the `Authorization` header and in
  `GIT_CONFIG_VALUE_0`. A test asserts that no token text appears in
  `StatusError` messages, logs, the clone URL, or the mirror remote. Every
  owner/repo string goes through `gitx.ValidateRepoFullName` before it reaches
  a URL path or git. Every SHA goes through `gitx.ValidateSHA`.
- **TLS:** TLS verification is never disabled. Private CAs are supported only
  through the system trust store.
- **Performance:** Repository and branch listing use one API call per
  requested page (or the bounded `filterwalk` when searching client-side),
  under the same timeout (`PROVIDER_TIMEOUT_SECONDS`) and shared
  `http.Client` as other providers.
- **Observability:** The same slog fields and levels as the existing
  providers. Provider kind is included where the others log it.
- **Testing:** The client is tested against recorded Forgejo JSON fixtures
  through `httptest.Server`, covering pagination, merged/unmerged filtering,
  error mapping, and SHA validation. No test needs a live Forgejo instance.

## 9. Open Questions

Each item is resolved in the design phase by checking Forgejo's API docs or
source.

1. Which repository-listing endpoint fits best:
   `/user/repos` (owned and collaborator repos) or `/repos/search` (with a
   `q` parameter, which supports server-side search but has different
   visibility semantics)? Do org-member repos appear in each?
2. Does the PR list endpoint support filtering by base branch server-side, or
   must merged PRs be filtered client-side via `filterwalk`?
3. Does the PR payload expose the merge style (to set `squashed`)? If not,
   `squashed` stays false.
4. Which Basic-auth username Forgejo accepts for git-over-HTTPS with an access
   token, and whether `GitUser` needs a new branch.
5. Pagination signal: `X-Total-Count`, `Link`, or a short page. Also, the
   instance's maximum `limit`.
6. Which merge (task-005 or task-006) comes first, which decides where
   FR-4.1–4.3 land (FR-4.4).
7. What works in the shipped Docker image for private-CA trust for git
   (FR-6.2).

## 10. Acceptance Criteria

- [ ] `TYPE=forgejo` and `TYPE=gitea` (any case) load. Other values fail with
      a message naming `PROVIDERS__<NAME>__TYPE`.
- [ ] Missing or non-http(s) `BASE_URL` for forgejo/gitea fails at startup,
      naming the variable and never its value.
- [ ] `GET /api/providers` reports `kind: "forgejo"` / `"gitea"` and the
      instance-root `baseUrl`.
- [ ] The Forgejo client implements every `GitProvider` method, with
      fixture-based tests for: repo listing with and without search, branch
      listing with default flag, get repository (200/404), merged-change
      listing (excludes unmerged and other base branches), get change mapping
      (merge SHA, head SHA, state, timestamps), commit listing with pagination
      and the too-many-commits limit, and 401/403/404/429/5xx error mapping.
- [ ] `AuthorizeGit` sets credentials only via `GIT_CONFIG_*`. Tests assert
      that the token is absent from argv, the clone URL, and error strings.
- [ ] Against a real Forgejo instance (manual check, recorded in
      `docs/manual-checklist.md`), a combined review of at least two merged
      PRs (one merge-commit, one rebase or fast-forward) builds successfully
      end to end, including clone over HTTPS through a private CA trusted via
      the system store.
- [ ] Hosted mode accepts `forgejo`/`gitea` kinds in provider create/edit
      (API and UI) with the base-URL-required rule, or the item is explicitly
      transferred to task-005 per FR-4.4.
- [ ] Frontend: `ProviderKind` includes the new kinds, the badge renders them,
      and the repository-input hints mention Forgejo/Gitea. Vitest covers the
      badge and URL parsing (including a sub-path base URL).
- [ ] README documents the new kinds, the instance-root `BASE_URL`, token
      scopes, and private-CA setup.
- [ ] `make lint`, `make test`, `make test-integration`, `make build`, and
      `make docker-build` are all clean.

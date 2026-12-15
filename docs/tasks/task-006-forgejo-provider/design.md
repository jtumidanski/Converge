# Forgejo (and Gitea) Provider — Design

Task: task-006-forgejo-provider
PRD: `docs/tasks/task-006-forgejo-provider/prd.md` (approved)
Status: Draft for review
Created: 2026-12-15

---

## 1. Intent

Operators who self-host Forgejo (or Gitea) cannot point Converge at their
forge today. The review pipeline (mirror, landing, reconstruction, diff) does
not care which forge produced the commits, so the only missing piece is a
provider client for Forgejo's `/api/v1`, plus the configuration, hosted-mode,
frontend, and documentation edges around it. One client serves two kinds,
`forgejo` and `gitea`. `Kind()` reports whichever one the operator
configured.

Success means a reviewer can pick a Forgejo provider, browse its repositories
and branches, pick merged PRs, and get a combined review identical in kind to
a GitHub or GitLab review. Private-CA instances must work without any new TLS
knob.

Anti-goals, which count as failure even if the feature works:
- A token appearing anywhere except the `Authorization` header and
  `GIT_CONFIG_VALUE_0`.
- TLS verification being weakened in any way.
- Changes to the review pipeline, mirror, workspace, or diff packages.
- A second, divergent way of building provider clients for hosted mode.

## 2. Verified API facts

These were checked against the Forgejo instance's own swagger
(`<instance>/swagger.v1.json`, Forgejo `17.0.3+gitea-1.22.0`), not taken from
memory. The plan must record the fixture JSON from the same document's
schemas.

| Concern | Fact | Source |
|---|---|---|
| Auth header | `Authorization: token <TOKEN>` (`AuthorizationHeaderToken`: "API tokens must be prepended with \"token\" followed by a space") | swagger `securityDefinitions` |
| Pagination params | `page` (1-based) and `limit` on every list endpoint used | swagger params |
| `GET /user/repos` | `page`, `limit`, `order_by` (`name`, `id`, `newest`, `alphabetically`, …). Response `RepositoryList` documents `X-Total-Count`. | swagger |
| `GET /repos/search` | `q`, `uid`, `private`, `mode`, `exclusive`, `sort`, `order`, `page`, `limit`. Returns a `SearchResults` envelope `{ok, data}`, not a bare array. | swagger |
| `GET /repos/{owner}/{repo}/branches` | `page`, `limit` only, with no name filter. `BranchList` documents `X-Total-Count`. `Branch` = `name`, `commit{id,…}`, `protected`, … | swagger |
| `GET /repos/{owner}/{repo}/pulls` | `state` (`open`/`closed`/`all`, default `open`), `sort` (`oldest`, `recentupdate`, `recentclose`, `leastupdate`, `mostcomment`, `leastcomment`, `priority`), `base`, `head`, `poster`, `milestone`, `labels`, `page`, `limit`. No pagination header is documented in swagger. | swagger |
| `GET /repos/{owner}/{repo}/pulls/{index}` | `PullRequest` fields used: `number`, `title`, `state`, `merged` (bool), `merged_at`, `merge_commit_sha`, `created_at`, `html_url`, `user.login`, `head{ref,sha}`, `base{ref,sha}`. **No merge-style field and no commit count.** | swagger `definitions.PullRequest`, `PRBranchInfo` |
| `GET /repos/{owner}/{repo}/pulls/{index}/commits` | `page`, `limit`, `verification` (bool, default true), `files` (bool, default true). Items are `Commit`: `sha`, `commit.message`, `commit.author.date`. | swagger |
| `Repository` fields used | `full_name`, `name`, `owner.login`, `default_branch`, `html_url`, `clone_url`. Also `object_format_name` (`sha1`/`sha256`). | swagger `definitions.Repository` |

The instance requires sign-in for every API call, including
`/api/v1/settings/api` (`{"message":"Only signed in user is allowed to call
APIs."}`), so the client cannot discover `MAX_RESPONSE_ITEMS` anonymously.

## 3. Resolved open questions (PRD §9)

1. **Repository listing endpoint: `/user/repos`.** It is the token user's
   own, collaborator, and org-member repositories, which is the same
   population as GitHub's `affiliation=owner,collaborator,organization_member`.
   `/repos/search` searches everything the user can *see*, including every
   public repository on the instance, and returns a different envelope. Using
   it only when `search` is non-empty would make browse and search disagree,
   which is the exact inconsistency the GitHub client's `maxSearchPages`
   comment warns about. Search therefore uses `provider.FilterWalk` over
   `/user/repos`, matching GitHub. Order: `order_by=name`. *(Check on the
   manual run that org-member repos appear. If they don't, record it. It does
   not change this choice.)*
2. **PR base-branch filter.** Forgejo 17's swagger has `base`. The client
   sends `base=<target>` **and** keeps the client-side `base.ref == target`
   check, as GitHub does, so an older Gitea that ignores the parameter still
   returns correct, if slower, results.
3. **Merge style.** Not exposed. `squashed` is always `false` and
   `squashCommitSHA` is always empty. This is safe: `review.ResolveLanding`
   classifies by parent count and patch-ids, and only uses `Squashed()` to skip
   an empty-diff check (`internal/review/landing.go` `resolveSingleParent`).
   Forgejo's `merge_commit_sha` is the commit on the base branch for every
   merge style (merge commit, squash commit, or rebased tip), so the existing
   `merge → head` candidate order covers merge, squash, rebase, and
   fast-forward without new landing code.
4. **Git username.** Forgejo/Gitea Basic auth accepts an access token as the
   password and resolves the user from the token, so the existing non-GitHub
   default `oauth2` works. `provider.GitUser` is **unchanged**. The manual
   checklist gains an explicit clone-over-HTTPS row that would catch it if
   this were wrong.
5. **Pagination signal and limit.** See §5.3.
6. **Merge order (FR-4.4).** task-005 is in its final pre-PR close-out (its
   worktree's last commits are review fixes and execution notes), and task-006
   has no code yet. **Case: task-005 merges first.** task-006 owns
   FR-4.1–4.3 and implements them after rebasing onto a `main` that contains
   task-005 (§7). If task-005 slips, the plan's hosted-mode phase is
   skipped and the items are transferred to task-005's checklist, as FR-4.4
   allows. The plan starts with an explicit gate check for this.
7. **Private-CA trust in the Docker image.** See §9.

## 4. Approaches considered

### 4.1 Merged-PR listing (the only non-trivial client logic)

GitHub's `list.go` holds a TTL-bounded, size-bounded scan cache
(`ensureScanned`, `makeScanRoomLocked`, snapshotting) that turns "closed PRs
sorted by update" into "merged PRs for target sorted by merged_at, paginated".
Forgejo needs exactly the same thing.

- **A. Copy `list.go` into the forgejo package.** No risk to GitHub. About
  150 lines of subtle concurrent cache code would then exist twice and could
  drift. Every future fix would have to be made twice.
- **B. Move the scan cache into `internal/provider` as a reusable type
  (chosen).** A `provider.MergedScanner` holds the cache, TTL, entry cap,
  page cap, and snapshot logic. It is parameterised by a
  `fetch(ctx, repo, target, upstreamPage) ([]ChangeRequest, hasNext, error)`
  callback that returns already-filtered merged changes. `ListMergedChanges`'
  number-search / filter / sort / slice logic moves with it as
  `(*MergedScanner).List`. GitHub's `list.go` shrinks to its fetch callback,
  and Forgejo writes only its own. This is a straightforward move of existing
  code, which CLAUDE.md prefers. GitHub's existing `list_test.go` is the
  regression net and must pass unchanged in behaviour.
- **C. No cache; `FilterWalk` per request.** Simplest, but it returns
  upstream order (`recentupdate`), not `merged_at` desc, and re-walks up to
  10 pages per keystroke. It breaks FR-2.5's "same ordering contract as the
  GitHub client".

B is chosen because the PRD requires identical behaviour to GitHub, and a
shared implementation is the only way that stays true.

### 4.2 Client construction for standalone + hosted mode (FR-4.3)

Today `internal/app` has a `switch` on `config.Kind`. task-005 adds a second
one, `auth.buildClient`, which it already calls "the single place a provider
client is constructed from a kind". That holds within `auth` only, because
`app` still has its own switch.

- **A. Add `forgejo`/`gitea` cases to both switches.** Minimal change, but it
  keeps two code paths, which FR-4.3 forbids.
- **B. New package `internal/provider/factory` (chosen).**
  `factory.New(id, displayName string, kind config.Kind, baseURL string,
  token config.Secret, client *http.Client, now func() time.Time)
  (provider.GitProvider, error)` is the only kind switch. `app` and `auth`
  (`verify.go` and `resolver.go`) both call it, and `auth.buildClient` is
  deleted rather than aliased. It cannot live in `provider` itself, because
  `github`/`gitlab`/`forgejo` import `provider` and that would create a cycle.
  Package direction: `factory → {github, gitlab, forgejo} → provider → gitx`,
  and `factory → config`. `app` and `auth` already sit above all of these.
- **C. Registry of constructors keyed by kind (map + `Register`).** More
  indirection than four kinds justify.

### 4.3 Response paging vs. the server's `MAX_RESPONSE_ITEMS`

Converge's API accepts `page[size]` up to `provider.MaxPageSize = 100`.
Forgejo's default `MAX_RESPONSE_ITEMS` is 50 and the server silently clamps
`limit` to it. A naive pass-through of `limit=100` would return 50 items while
Converge computes offsets as if it got 100, so page 2 would skip 50 items.

- **A. Clamp the Converge page size to 50 for Forgejo.** This changes the API
  contract per provider, and the reported `meta.page.size` would lie.
- **B. Discover the max via `GET /settings/api` at first use.** This costs an
  extra call and needs auth anyway. An admin can lower the value, but that is
  rare.
- **C. Fixed upstream page of 50 plus an offset window (chosen).** The client
  always requests `limit=50` (`upstreamLimit`). To serve Converge page
  `(N, S)`, it computes `offset=(N-1)*S`, fetches upstream pages
  `offset/50+1 …` until it has `S+1` items past the offset or the upstream
  runs out (at most 3 requests for `S=100`), then slices. `HasNext` is "a
  kept item beyond the window was seen, or the upstream reports more".
  Implemented once as an unexported `window` helper in the forgejo package
  and used by unsearched repo and branch listing. Searched listing,
  `MergedScanner`, and commit listing already walk from page 1 with
  `limit=50`, so they need no window. An admin-lowered
  `MAX_RESPONSE_ITEMS < 50` is a documented limitation (README). The window
  math assumes 50-item upstream pages, so a lower server limit can skip
  items on unsearched listings. Supporting it would need option B, which is
  deferred.

## 5. Backend design

### 5.1 `internal/config`

- `KindForgejo Kind = "forgejo"`, `KindGitea Kind = "gitea"`.
- `buildProvider` TYPE switch gains both. The error reason becomes
  `must be github, gitlab, forgejo, or gitea`.
- The missing-BASE_URL branch becomes kind-aware: GitHub defaults. GitLab,
  Forgejo, and Gitea fail with `is required for <kind> providers`, with the
  kind string lower-case as in FR-1.2.
- No `/api/v1` normalisation (FR-1.3). The README warns about it.
- Tests: table cases for each new kind in mixed case, missing BASE_URL per
  kind, a non-http BASE_URL, and an assertion that the message names the
  variable and never the value.

### 5.2 `internal/provider`

- `model.go`: `KindForgejo`, `KindGitea`.
- `provider.go`: `GitUser` unchanged (§3.4). Add a test row asserting
  `oauth2` for both new kinds so a future change is deliberate.
- New `scan.go`: `MergedScanner` moved from `github/list.go` (§4.1). Its
  constants (`MaxScanPages=10`, `ScanCacheTTL=60s`, `MaxScanCacheEntries=64`)
  move with it as fields set by a constructor, with GitHub's values as the
  defaults. `filterChanges` and the sort-by-merged_at-then-number move too.
  GitHub's exported `MaxScanPages` etc. are removed and their tests are
  updated to use the scanner's.
- New helper `HasNextLink(h http.Header) bool`, moved from GitHub's
  `linkNextRe` (straight move, GitHub calls the shared one).

### 5.3 `internal/provider/forgejo`

Files: `client.go` (struct, request building, GET), `mapping.go` (JSON
structs → model), `list.go` (repo/branch listing, window helper, merged-PR
fetch callback), plus tests and `testdata/`.

**Constructor:** `New(id, displayName string, kind provider.Kind, baseURL
string, token config.Secret, client *http.Client, now func() time.Time)`.
`Kind()` returns the stored kind. `BaseURL()` returns the instance root. The
API root `baseURL + "/api/v1"` is computed once in `New`. `factory` maps
`config.Kind` to `provider.Kind`. The two types are kept separate, as today.

**Requests:** `Accept: application/json` and `Authorization: token <secret>`.
Paths are built only after `gitx.ValidateRepoFullName(fullName)`. Forgejo
repos are exactly `owner/repo`, and the validator accepts that. Path segments
are not URL-escaped beyond what the validator already restricts to
`[A-Za-z0-9_.-]`. All calls go through `provider.DoJSON`, so error mapping is
`NewStatusError` with no body and no header values beyond `Retry-After`.
Forgejo does not send `X-Ratelimit-*` by default, so its 429 path is the
generic `ErrUnavailable` with `Retry-After`.

**Pagination signal (§3.5), decided:** `hasNext = provider.HasNextLink(h)`
when a `Link` header is present. When no `Link` header is present (swagger
does not promise one for pulls/commits), fall back to the short-page rule
`hasNext = len(items) == upstreamLimit`. `X-Total-Count` is not used. It is
only documented on some endpoints, and counting requires knowing the
server's effective limit, which the window helper already sidesteps. The
fallback costs at most one extra empty request at the end of a walk. Its
weakness: under an admin-lowered limit (say 30) on an endpoint without a
`Link` header, every page is "short", so the walk stops after the first page.
`Link` carries the real signal in that case, which is why it takes
precedence.
*Implementer: when recording fixtures, also confirm on the manual run that
the pulls and commits responses carry `Link`, and note the result in the
manual checklist.*

**Operations:**

| Method | Call | Notes |
|---|---|---|
| `ListRepositories` | `GET /user/repos?order_by=name&limit=50&page=…` | No search: window helper. Search: `FilterWalk(maxSearchPages=10)` with a case-insensitive substring on `full_name`. |
| `ListBranches` | `GET /repos/{o}/{r}/branches?limit=50&page=…` | Same split. `isDefault = name == repo.DefaultBranch()`. SHA from `commit.id`, validated by `BranchBuilder`. |
| `GetRepository` | `GET /repos/{o}/{r}` | 404 → `ErrNotFound` via `DoJSON`. |
| `ListMergedChanges` | `MergedScanner.List` with fetch = `GET /repos/{o}/{r}/pulls?state=closed&base=<target>&sort=recentupdate&limit=50&page=…` | Keep only `merged == true && base.ref == target`. Number search goes through `GetChange`, as in GitHub. `recentupdate` is used, not `recentclose`, because it exists on older Gitea too, and the scanner re-sorts by `merged_at`. |
| `GetChange` | `GET /repos/{o}/{r}/pulls/{n}` | `gitx.ValidateChangeNumber` first. Mapping is below. |
| `GetChangeCommits` | `GET /repos/{o}/{r}/pulls/{n}/commits?limit=50&verification=false&files=false&page=…` | Loops pages. Over `MaxPRCommits = 250` → `ErrTooManyCommits`. Each SHA goes through `NewCommit`. |
| `CloneURL` | `repo.CloneURL()` | Forgejo's `clone_url` is HTTPS for HTTPS instances. |
| `AuthorizeGit` | `gitx.CredentialEnv(repo.CloneURL(), provider.GitUser(c.kind), token)` | `extraheader` is scoped to `scheme://host`, which is correct for sub-path installs. |

`verification=false&files=false` is a deliberate speed-up. Both default to
true and make Forgejo compute GPG status and file lists that Converge never
reads.

**PR mapping (`pullJSON.toModel`):**
- number, title, `user.login` → author, `html_url`, `head.ref` → source,
  `base.ref` → target, `created_at`, `merged_at` (pointer, set when non-nil).
- state: `StateMerged` if `merged`. Otherwise `open` → `StateOpen`, and
  anything else → `StateClosed`.
- `merge_commit_sha` → merge SHA when non-empty. Forgejo returns `""` or
  `null` for unmerged PRs, and both decode to empty via `*string`/`string`.
- `head.sha` → head SHA. No squash SHA, `squashed=false`, commit count 0
  (`WithCommits` fills it later; landing uses the commit list first).

**SHA-256 repositories:** `object_format_name == "sha256"` repos produce
64-hex SHAs, which `gitx.ValidateSHA` (40 lowercase hex) rejects. The client
does not special-case this. The builder's validation error surfaces, so such
repos fail cleanly rather than half-work. This is documented in the README as
unsupported. It is a non-goal, and supporting it would touch `gitx`, which is
out of scope.

**Logging:** The client logs nothing itself, like GitHub and GitLab. The
`app` startup line already includes the kind.

### 5.4 `internal/provider/factory`

The only kind switch (§4.2):
`github → github.New`, `gitlab → gitlab.New`,
`forgejo|gitea → forgejo.New(…, provider.Kind(kind), …)`, default → error.
`app.go` replaces its switch with `factory.New` and propagates the error
(config validation makes it unreachable, but it is not swallowed). The test
table covers every kind, `Kind()` faithfulness for gitea vs forgejo, and an
unknown kind.

### 5.5 Testing

`httptest.Server` serving recorded fixtures under `forgejo/testdata/`. Fixture
JSON shapes follow the swagger definitions in §2. The tests mirror the
GitHub/GitLab suites and cover:

- repos: no-search window across two upstream pages with `S=100` (proves the
  50-clamp handling), search via FilterWalk, and HasNext on both signals
  (Link present, Link absent + full page, Link absent + short page).
- branches: default flag, invalid SHA rejected.
- get repository: 200 and 404 → `ErrNotFound`.
- merged changes: excludes `merged:false` and other `base.ref`, sorts by
  merged_at, number search, and the request carries `state=closed&base=…`.
- get change: merge SHA, head SHA, state for merged/open/closed, timestamps.
- commits: two pages, over 250 → `ErrTooManyCommits`, invalid SHA rejected,
  and `verification=false&files=false` sent.
- errors: 401, 403 → `ErrAuth`; 404 → `ErrNotFound`; 429 with `Retry-After`,
  500 → `ErrUnavailable`.
- secrets: the server asserts `Authorization: token <t>`. A test asserts the
  token string is absent from every `StatusError.Error()`, from `CloneURL`,
  and from every `spec.Args` after `AuthorizeGit`, and present only in the
  `GIT_CONFIG_VALUE_0` Basic payload. This mirrors task-005's
  `authorize_git_spec_secret_test.go` pattern for gitlab once rebased.
- `Kind()` returns gitea when constructed as gitea.
- `MergedScanner` gets its own unit tests in `provider` (moved from
  `github/list_test.go`). The GitHub suite keeps its end-to-end listing tests.

No integration-tagged test needs a live forge. The existing hosted
integration tests in task-005 use the fake provider and are unaffected.

## 6. Frontend design

- `types/models/provider.ts` (and, after the rebase, task-005's
  `types/models/auth.ts`, which has its own `ProviderKind`): extend the union
  to `"github" | "gitlab" | "forgejo" | "gitea"`. If both definitions still
  exist after the rebase, keep one and import it in the other place (a
  straight move, no alias re-export). The plan checks which file owns it at
  that point.
- **Badge (FR-5.2), decided: readable labels for every kind.** Add
  `PROVIDER_KIND_LABELS: Record<ProviderKind, string>` in `lib/strings.ts`
  (`GitHub`, `GitLab`, `Forgejo`, `Gitea`). `ProviderSelect` renders the
  label instead of the raw kind. Because the `Record` is typed against the
  union, adding a kind without a label fails type-checking. task-005's
  `UserProviderForm` `SelectItem`s use the same map.
- **Repository-input hint (FR-5.3).** Add
  `repositorySearchPlaceholder(kind, baseUrl)` in `lib/strings.ts`. For
  `forgejo`/`gitea` it returns
  `Search repositories, or paste owner/repo or <baseUrl>/owner/repo`. Other
  kinds keep today's text. `RepositorySearch` receives the selected provider
  (it is already in scope in `NewReviewSheet`).
- **Sub-path parsing: a real bug, fixed.** `parseRepositoryInput` compares
  origins and strips only leading slashes, so with base
  `https://host/forgejo`, the URL `https://host/forgejo/owner/repo` yields
  `forgejo/owner/repo`. That passes `isValidRepositoryName` (any depth) and
  resolves to the wrong repository. Fix: after the origin check, require
  `url.pathname` to start with the base's pathname (trailing slash
  normalised) at a segment boundary, and strip it. A URL outside the base
  path returns `null`. This fixes GitLab sub-path installs too. GitHub's
  base `https://api.github.com` has an empty path, so it is unaffected. The
  doc comment mentions Forgejo/Gitea and the sub-path rule.
- Vitest: badge labels for all four kinds. Parser cases: forgejo root URL,
  `.git` suffix, sub-path base positive, sub-path base with a URL outside the
  prefix → null, and a prefix-lookalike segment (`/forgejox/owner/repo`) →
  null. The hint text for forgejo vs github.

## 7. Hosted mode (after rebasing onto task-005)

The plan begins with a gate: `git merge-base --is-ancestor <task-005 tip>
origin/main`. If true, rebase task-006 onto `main` and do this section. If
false, skip it, and record the FR-4.4 transfer in task-005's checklist and in
this task's PR description.

- `auth.normalizeKind`: accept the four kinds, with the message
  `kind must be github, gitlab, forgejo, or gitea`.
- `auth.NormalizeBaseURL`: required for gitlab, forgejo, and gitea. Today
  this function duplicates `config.buildProvider`'s rule. To stop a fifth
  kind drifting, move the "does this kind require a base URL / default it"
  decision into `config` as `func (k Kind) RequiresBaseURL() bool` (the
  single source), used by both. Validation messages stay in each layer's own
  error type.
- `auth.buildClient` is deleted, and the verifier and resolver call
  `factory.New` (§5.4). The verifier's `ListRepositories(page size 1)` probe
  works unchanged for Forgejo, because a 401 maps to `ErrAuth` →
  `CodeProviderUnauthorized`.
- Frontend `lib/schemas/userProvider.ts`: `z.enum` gains both kinds, and the
  base-URL refine becomes `kind === "github" || baseUrl !== ""` with a
  kind-neutral message (`This provider kind needs a base URL.`).
  `UserProviderForm`: two more `SelectItem`s from the label map, and
  kind-dependent placeholder/helper text (`https://git.example.com`,
  "instance root; /api/v1 is added automatically" for forgejo/gitea).
- Tests: `providers_test.go`/`model_test.go` rows for the new kinds,
  including a missing base URL, and `UserProviderForm.test.tsx` and
  `auth.test.ts` schema cases.
- No migration: the stored `kind` column is free text validated in Go.

## 8. Documentation

- README provider table: `TYPE` lists all four. `BASE_URL`: "Forgejo/Gitea:
  required, instance root (sub-path allowed); `/api/v1` is appended — do not
  include it." Add a Forgejo example block.
- Token scopes: `read:repository` (repos, branches, PRs, and PR commits; PR
  endpoints live under the repository scope, not `issue`) and `read:user`
  (for `/user/repos`). *Verify on the manual run by creating a token with
  exactly these two and confirming every screen works. If any call 403s,
  record the missing scope and fix the README in the same PR.*
- Limitations: SHA-256 object-format repositories are unsupported, and the
  instance's `[api] MAX_RESPONSE_ITEMS` must be at least 50 (the default).
- "Private certificate authorities" section (§9).
- `docs/manual-checklist.md`: a Forgejo section. Setup with a private-CA
  instance; browse/search repos; branches; merged-PR list excludes
  closed-unmerged; a combined review of a merge-commit PR plus a
  rebase/fast-forward PR (and a squash PR if available); clone over HTTPS
  (proves the `oauth2` git user); a scope-minimal token; check
  `Link` presence on pulls/commits; and a token-leak grep over logs.

## 9. Private-CA trust (FR-6.2)

Two TLS consumers share one trust story:

- **Go (`net/http`)** on Linux reads `/etc/ssl/certs/ca-certificates.crt`
  and honours `SSL_CERT_FILE` (replaces the file list) and `SSL_CERT_DIR`
  (replaces the directory list). Go does not need hashed filenames in
  `SSL_CERT_DIR`.
- **git** in the Alpine image uses libcurl with OpenSSL. libcurl is built
  with a compiled-in CA bundle path, which takes precedence over OpenSSL's
  `SSL_CERT_FILE`/`SSL_CERT_DIR` environment defaults. OpenSSL-style
  `SSL_CERT_DIR` also requires `c_rehash` hash links. This was observed while
  writing this design: `curl --capath` on an un-hashed CA directory failed
  with "unable to get local issuer certificate". So setting only
  `SSL_CERT_DIR` is **not** reliable for git.

Documented approach, in order of preference:

1. **Derived image (recommended):**
   ```Dockerfile
   FROM <converge image>
   USER root
   COPY my-ca.crt /usr/local/share/ca-certificates/my-ca.crt
   RUN update-ca-certificates
   USER converge
   ```
   This updates `/etc/ssl/certs/ca-certificates.crt`, which both Go and
   libcurl read. Nothing else is needed. The image runs as non-root
   `converge`, so `update-ca-certificates` cannot run at container start.
   That is why this is a build step, not an entrypoint hook.
2. **Mount a combined bundle (no rebuild):** build `bundle.pem` = the
   image's `/etc/ssl/certs/ca-certificates.crt` plus your CA, mount it
   read-only, and set **both** `SSL_CERT_FILE=/certs/bundle.pem` (Go) and
   `GIT_SSL_CAINFO=/certs/bundle.pem` (git). It must be the combined bundle,
   because `SSL_CERT_FILE` replaces Go's default file and a CA-only file
   would break GitHub/GitLab providers configured alongside it.

The implementer verifies both recipes against `make docker-build`'s image as
part of the manual check (a clone and an API listing against the private-CA
Forgejo), and the README states only what was verified. If the libcurl
precedence claim turns out wrong (i.e. `SSL_CERT_FILE` alone works for git),
the README may simplify recipe 2, but it keeps `GIT_SSL_CAINFO` as the
explicit, documented git knob. No Converge code or Dockerfile change is
required.

## 10. Security checklist

- Token only in `Authorization: token …` and `GIT_CONFIG_VALUE_0` (Basic
  `oauth2:<token>`), tested (§5.5).
- `DoJSON` never includes bodies, and `NewStatusError` surfaces only
  `Retry-After`/rate-limit reset.
- Every owner/repo goes through `ValidateRepoFullName` before a URL path or
  git, every SHA through `ValidateSHA` (builders/`NewCommit`), and every
  branch through `ValidateBranchSyntax`.
- BASE_URL logging continues through `loggableURL` (userinfo stripped).
- No TLS option is added, and no `InsecureSkipVerify` anywhere (the plan adds
  a grep in review).

## 11. Sequencing for the plan

1. Config kinds + validation (§5.1).
2. Provider kinds, `HasNextLink` move, `MergedScanner` extraction with
   GitHub refactored onto it. The GitHub suite must stay green before any
   Forgejo code.
3. Forgejo client + fixtures + tests (§5.3).
4. Factory, with `app` switched to it (§5.4).
5. Frontend kinds, labels, hint, and parser fix + Vitest (§6).
6. README + manual checklist (§8, §9).
7. Gate: is task-005 on main? → rebase + hosted mode (§7), else transfer
   note.
8. Full verification (`make lint test test-integration build docker-build`)
   and the manual Forgejo run.

## 12. Calls made in this design (for review)

- `/user/repos` + client-side search over `/repos/search` (§3.1).
- Sending `base=` and also filtering client-side (§3.2).
- `GitUser` unchanged (`oauth2`) (§3.4).
- task-005 assumed to merge first, behind a plan gate (§3.6, §7).
- Shared `MergedScanner` extracted from GitHub instead of copied (§4.1).
- New `internal/provider/factory` package, with `auth.buildClient` removed
  (§4.2).
- Fixed `limit=50` + offset window instead of clamping or discovery (§4.3).
- `Link` header, falling back to the short-page rule. `X-Total-Count` is
  ignored (§5.3).
- `sort=recentupdate`, not `recentclose`, for older-Gitea compatibility
  (§5.3).
- `verification=false&files=false` on PR commits (§5.3).
- SHA-256 repos unsupported and documented (§5.3).
- Readable kind labels for all kinds via a typed `Record` (§6).
- Sub-path parser bug fixed for every provider kind (§6).
- `config.Kind.RequiresBaseURL()` as the single base-URL rule (§7).
- Private CA: derived image recommended, combined bundle +
  `GIT_SSL_CAINFO` as the alternative, verified manually (§9).

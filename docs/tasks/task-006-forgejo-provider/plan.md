# Forgejo (and Gitea) Provider Implementation Plan

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development (recommended) or superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** Add a `forgejo`/`gitea` provider kind backed by one Forgejo `/api/v1` client, usable in standalone and hosted mode, with frontend labels, hints, a sub-path parser fix, and docs.

**Architecture:** A new `internal/provider/forgejo` client implements `provider.GitProvider`. GitHub's merged-PR scan cache moves into `provider.MergedScanner` so both clients share it. A new `internal/provider/factory` package becomes the only kind switch, used by `app` (standalone) and `auth` (hosted). `config.ParseKind` and `config.Kind.RequiresBaseURL` become the single source for the kind list and the base-URL rule.

**Tech Stack:** Go 1.27 (`net/http`, `httptest`), React + TypeScript, Zod, Vitest.

**Spec:** `docs/tasks/task-006-forgejo-provider/design.md` (PRD: `prd.md`). Read both before any task. Key file map and decisions: `context.md`.

## Global Constraints

- Kinds are exactly `github`, `gitlab`, `forgejo`, `gitea`, matched case-insensitively.
- Standalone error reasons, verbatim: `must be github, gitlab, forgejo, or gitea`; `is required for forgejo providers`; `is required for gitea providers` (gitlab keeps `is required for gitlab providers`).
- Hosted error text: `kind must be github, gitlab, forgejo, or gitea`.
- `BASE_URL` for forgejo/gitea is the instance root, trailing `/` trimmed, never normalised; the client appends `/api/v1`.
- Forgejo auth header: `Authorization: token <TOKEN>`. Also `Accept: application/json`.
- Upstream page size is always `limit=50` (`upstreamLimit`). Converge `page[size]` stays up to `provider.MaxPageSize` (100).
- `MaxPRCommits = 250`; `maxSearchPages = 10`; scanner defaults `MaxScanPages=10`, `ScanCacheTTL=60s`, `MaxScanCacheEntries=64`.
- Token appears only in the `Authorization` header and `GIT_CONFIG_VALUE_0` (Basic `oauth2:<token>`); `AuthorizeGit` also declares the token and `gitx.BasicAuthBlob` in `spec.Secrets` (task-005 contract).
- `provider.GitUser` is unchanged: `oauth2` for every non-GitHub kind.
- No TLS options, no `InsecureSkipVerify`, no changes under `internal/review`, `internal/mirror`, `internal/workspace`, `internal/diff`.
- Straight moves, no alias re-exports (CLAUDE.md). One `ProviderKind` TS type.
- Backend commands run in `apps/backend`; frontend in `apps/frontend` (load nvm first if `npm` is missing).

## Review Focus

1. **Converge page size 100 vs. Forgejo's 50-item clamp.** Page 2 of an unsearched repo/branch listing at size 100 must start at item 101, not item 51. Test: `TestListRepositoriesWindowAcrossClampedPages` (Task 5).
2. **Sub-path installs (`https://host/forgejo`).** API calls must hit `/forgejo/api/v1/...`; pasted `https://host/forgejo/owner/repo` must resolve to `owner/repo`, and `https://host/forgejox/owner/repo` to null. Tests: `TestSubPathBaseURL` (Task 5), parser cases (Task 8).
3. **An older Gitea that ignores `base=`.** Merged PRs into other branches must still be excluded. Test: the pulls fixture includes a `merged:true` PR with `base.ref:"develop"` and the server ignores `base` (Task 6).
4. **Merged PR with empty `merge_commit_sha`** (fast-forward on some versions). `LandingCandidates()` must be `[head]`, not an error. Test: `TestGetChangeMergedWithoutMergeSHA` (Task 6).
5. **Hosted edit switching a provider to `forgejo` with no base URL.** Must be rejected by both the Zod schema and `auth.UpdateProvider`. Tests: Task 7 (`providers_test.go` row) and Task 9 (schema case).

---

### Task 1: Rebase onto main (gate) and baseline

The design's gate (§7) has been evaluated at plan time: `git merge-base --is-ancestor task-005-hosted-multi-user-mode origin/main` is **true**. task-006 owns FR-4.1–4.3.

**Files:** none changed (branch history only).

- [ ] **Step 1: Re-check the gate and rebase**

```bash
git fetch origin
git merge-base --is-ancestor task-005-hosted-multi-user-mode origin/main && echo ON_MAIN
git rebase origin/main
```
Expected: `ON_MAIN`; rebase succeeds (this branch only holds docs commits under `docs/tasks/task-006-forgejo-provider/`).

- [ ] **Step 2: Baseline is green**

Run (`apps/backend`): `go test -race -count=1 ./...` → all PASS.
Run (`apps/frontend`): `npm ci && npm test` → all PASS.
If anything fails before any change, stop and report BLOCKED with the output.

No commit (rebase only). Do not force-push unless the branch is already on the remote; if it is, `git push --force-with-lease`.

---

### Task 2: Config kinds, `ParseKind`, `RequiresBaseURL`

**Files:**
- Modify: `apps/backend/internal/config/config.go` (kind consts, `buildProvider`)
- Test: `apps/backend/internal/config/config_test.go`

**Interfaces:**
- Produces:
  - `config.KindForgejo Kind = "forgejo"`, `config.KindGitea Kind = "gitea"`
  - `func ParseKind(s string) (Kind, bool)` — lower-cases `s`, returns one of the four kinds and `true`, else `"", false`.
  - `func (k Kind) RequiresBaseURL() bool` — `true` for gitlab, forgejo, gitea; `false` otherwise.

- [ ] **Step 1: Write failing tests** in `config_test.go`:
  - `TestParseKind`: table `{"github",KindGitHub,true}, {"GitLab",KindGitLab,true}, {"FORGEJO",KindForgejo,true}, {"Gitea",KindGitea,true}, {"bitbucket","",false}, {"","",false}`.
  - `TestKindRequiresBaseURL`: github→false; gitlab, forgejo, gitea→true.
  - `TestLoadForgejoAndGiteaProviders`: env with `PROVIDERS__HOME__TYPE=Forgejo`, `BASE_URL=https://git.example.com/forgejo/`, `TOKEN=fj_x` and `PROVIDERS__TEA__TYPE=GITEA`, `BASE_URL=https://tea.example.com`, `TOKEN=gt_x` loads; `home.Kind==KindForgejo`, `home.BaseURL=="https://git.example.com/forgejo"`, `tea.Kind==KindGitea`.
  - `TestLoadProviderTypeErrors` (table): `TYPE=bitbucket` → `*Error{Variable:"PROVIDERS__X__TYPE", Reason:"must be github, gitlab, forgejo, or gitea"}`; `TYPE=forgejo` no BASE_URL → reason `is required for forgejo providers`; `TYPE=gitea` no BASE_URL → `is required for gitea providers`; `TYPE=forgejo`, `BASE_URL=ftp://secret-host.example` → reason `must be an absolute http(s) URL` and `err.Error()` does not contain `secret-host`.

- [ ] **Step 2:** `go test ./internal/config/ -run 'ParseKind|RequiresBaseURL|Forgejo|TypeErrors' -v` → FAIL (undefined).

- [ ] **Step 3: Implement.** `buildProvider` uses `ParseKind(keys["TYPE"])` instead of its switch; the missing-BASE_URL branch becomes `if p.Kind.RequiresBaseURL() { reason "is required for " + string(p.Kind) + " providers" }` else default GitHub. Update any existing test asserting the old `must be github or gitlab` text.

- [ ] **Step 4:** `go test -race -count=1 ./internal/config/` → PASS.

- [ ] **Step 5: Commit** `feat(config): accept forgejo and gitea provider kinds`

---

### Task 3: Provider kinds and shared `HasNextLink`

**Files:**
- Modify: `apps/backend/internal/provider/model.go`, `apps/backend/internal/provider/httpjson.go`, `apps/backend/internal/provider/github/client.go`
- Test: `apps/backend/internal/provider/provider_test.go`, `apps/backend/internal/provider/httpjson_test.go`

**Interfaces:**
- Produces: `provider.KindForgejo Kind = "forgejo"`, `provider.KindGitea Kind = "gitea"`; `func HasNextLink(h http.Header) bool` (regex moved verbatim from GitHub's `linkNextRe`: `<[^>]+>;\s*rel="next"`).

- [ ] **Step 1: Failing tests.** `TestGitUser` gains rows: `GitUser(KindForgejo)=="oauth2"`, `GitUser(KindGitea)=="oauth2"`. `TestHasNextLink`: `Link: <http://x?page=2>; rel="next", <http://x?page=9>; rel="last"` → true; only `rel="last"` → false; no header → false.
- [ ] **Step 2:** `go test ./internal/provider/ -run 'GitUser|HasNextLink'` → FAIL.
- [ ] **Step 3: Implement.** Add constants; move the regex into `httpjson.go` as `HasNextLink`; GitHub's `get` returns `provider.HasNextLink(h)` and `linkNextRe` is deleted.
- [ ] **Step 4:** `go test -race -count=1 ./internal/provider/...` → PASS.
- [ ] **Step 5: Commit** `refactor(provider): add forgejo/gitea kinds and shared HasNextLink`

---

### Task 4: Extract `provider.MergedScanner` from GitHub

A straight move of `github/list.go`'s cache and listing logic (design §4.1). GitHub behaviour must not change.

**Files:**
- Create: `apps/backend/internal/provider/scan.go`, `apps/backend/internal/provider/scan_test.go`
- Modify: `apps/backend/internal/provider/github/list.go` (shrinks to the fetch callback), `apps/backend/internal/provider/github/client.go` (struct fields, constants)
- Modify: `apps/backend/internal/provider/github/list_test.go` (cache-bound tests move out)

**Interfaces:**
- Produces (in `provider`):
  ```go
  const (
      MaxScanPages        = 10
      ScanCacheTTL        = 60 * time.Second
      MaxScanCacheEntries = 64
  )
  // MergedFetch returns the already-filtered merged changes (merged and
  // TargetBranch()==target) from one upstream page, and whether another
  // upstream page exists. It must return hasNext=false when the upstream
  // page itself was empty.
  type MergedFetch func(ctx context.Context, repo Repository, target string, upstreamPage int) ([]ChangeRequest, bool, error)
  type ChangeGetter func(ctx context.Context, repo Repository, number int) (ChangeRequest, error)
  func NewMergedScanner(fetch MergedFetch, get ChangeGetter, now func() time.Time) *MergedScanner
  func (s *MergedScanner) List(ctx context.Context, repo Repository, target, search string, page Page) (Slice[ChangeRequest], error)
  ```
  `MergedScanner` has unexported `maxPages`, `ttl`, `maxEntries` set from the constants by the constructor, plus `mu`, `scans`, `now`. `List` carries today's `ListMergedChanges` body unchanged: `ValidateBranchSyntax(target)`, `ParseSearchNumber` → `get` (ErrNotFound → empty; non-merged or other target → empty), `need` computation, `ensureScanned`, `filterChanges`, sort by `MergedAt` desc then `Number` desc, slice, `HasNext`.
- Consumes: nothing new.
- GitHub after: `Client.scanner *provider.MergedScanner` built in `New` with `c.fetchMergedPage` and `c.GetChange`; `ListMergedChanges` returns `c.scanner.List(...)`. GitHub's exported `MaxScanPages`, `ScanCacheTTL`, `MaxScanCacheEntries` and the `mu`/`scans` fields are removed. `fetchMergedPage` keeps today's query (`state=closed`, `base`, `sort=updated`, `direction=desc`, `per_page=100`) and the `MergedAt != nil && Base.Ref == target` filter, returning `hasNext && len(raw) > 0`.

- [ ] **Step 1: Move the cache tests.** In `scan_test.go` (package `provider`), port `TestScanCacheEvictsOldestWhenFull` and `TestScanCacheDropsExpiredEntries` using a stub `MergedFetch` that returns no items and `hasNext=false`; assert on `s.scans` under `s.mu`. Add `TestMergedScannerSortsAndPaginates`: a stub returning 3 merged changes across 2 upstream pages with out-of-order `mergedAt`; page `{1,2}` returns the two newest with `HasNext=true`, page `{2,2}` the oldest with `HasNext=false`, and the stub is called exactly twice across both calls (cache hit). Add `TestMergedScannerStopsAtMaxPages`: stub always `hasNext=true` with one item; a search (`need=-1`) calls the stub exactly `MaxScanPages` times and reports `HasNext=false`. Delete the two cache tests from `github/list_test.go`; keep `TestListMergedChangesConcurrentScanIsRaceFree` there.
- [ ] **Step 2:** `go test ./internal/provider/ -run MergedScanner\|ScanCache` → FAIL (undefined).
- [ ] **Step 3: Implement** `scan.go` by moving the code; rewire GitHub as above.
- [ ] **Step 4:** `go test -race -count=1 ./internal/provider/...` → PASS, including the unchanged `github/client_test.go` `TestListMergedChangesScansFiltersSortsAndCaches` and the race test.
- [ ] **Step 5: Commit** `refactor(provider): extract MergedScanner from the github client`

---

### Task 5: Forgejo client core — construction, requests, repositories, branches

**Files:**
- Create: `apps/backend/internal/provider/forgejo/client.go`, `mapping.go`, `list.go`, `client_test.go`, `list_test.go`
- Create fixtures: `apps/backend/internal/provider/forgejo/testdata/repos_p1.json` (50 repos), `repos_p2.json` (50), `repos_p3.json` (20), `repo.json`, `branches.json`

**Interfaces:**
- Consumes: `provider.HasNextLink`, `provider.FilterWalk`, `provider.DoJSON`, builders, `gitx.ValidateRepoFullName`.
- Produces:
  ```go
  package forgejo
  const (
      upstreamLimit  = 50
      maxSearchPages = 10
      MaxPRCommits   = 250
  )
  func New(id, displayName string, kind provider.Kind, baseURL string, token config.Secret, client *http.Client, now func() time.Time) *Client
  func (c *Client) ID() string; Kind() provider.Kind; DisplayName() string; BaseURL() string
  func (c *Client) get(ctx context.Context, path string, q url.Values, out any) (http.Header, error)
  func upstreamHasNext(h http.Header, n int) bool // HasNextLink(h) if h has "Link", else n == upstreamLimit
  func window[T any](ctx context.Context, page provider.Page, fetch func(ctx context.Context, upstreamPage int) ([]T, bool, error)) (provider.Slice[T], error)
  ```
  `Client` stores `apiRoot = baseURL + "/api/v1"`; `BaseURL()` returns `baseURL`. `Kind()` returns the stored kind. `mapping.go` has `repoJSON` (`name`, `full_name`, `owner.login`, `default_branch`, `html_url`, `clone_url`) and `branchJSON` (`name`, `commit.id`).
- `window` algorithm (design §4.3): `page = page.Normalize()`; `offset := (page.Number-1)*page.Size`; start at upstream page `offset/upstreamLimit + 1`, drop the first `offset%upstreamLimit` items of that page; keep fetching while collected `< page.Size+1` and upstream `hasNext`; return the first `page.Size` items, `HasNext = collected > page.Size`.

- [ ] **Step 1: Write failing tests** (httptest server asserts `Authorization: token fj_test` and `Accept: application/json` on every request; returns 500 otherwise). The server clamps every list to 50 items regardless of `limit`, and fails the test if `limit != "50"`.
  - `TestKindAndBaseURL`: constructed with `provider.KindGitea` → `Kind()==KindGitea`; `BaseURL()` has no `/api/v1`.
  - `TestListRepositoriesWindowAcrossClampedPages`: 120 repos over 3 upstream pages (Link header with `rel="next"` on p1, p2). `Page{1,100}` → items 1–100, `HasNext=true`; `Page{2,100}` → items 101–120, `HasNext=false`; `Page{2,30}` → items 31–60. Request query has `order_by=name`.
  - `TestListRepositoriesHasNextSignals`: (a) Link present → follows Link; (b) no Link, full page of 50 then empty page → stops after the empty page; (c) no Link, short page → `HasNext=false` with one request.
  - `TestListRepositoriesSearch`: `search="ATLAS/se"` walks `/user/repos` with `limit=50` and returns case-insensitive `full_name` matches only.
  - `TestSubPathBaseURL`: server mounts handlers under `/forgejo/api/v1/`; client built with `srv.URL+"/forgejo"`; `GetRepository("atlas/server")` succeeds.
  - `TestListBranchesDefaultFlagAndSearch`: default branch from repo marked `IsDefault()`; `search="feat"` filters client-side; a branch fixture with `commit.id` = `"not-a-sha"` returns an error.
  - `TestGetRepository`: 200 maps every field (namespace = `owner.login`); 404 → `errors.Is(err, provider.ErrNotFound)`; `GetRepository("../etc")` errors without a request.
- [ ] **Step 2:** `go test ./internal/provider/forgejo/` → FAIL.
- [ ] **Step 3: Implement** client, mapping, and `ListRepositories` / `ListBranches` / `GetRepository` per design §5.3 table (unsearched → `window`; searched → `FilterWalk(maxSearchPages)` with `limit=50`). Stub the remaining `GitProvider` methods only if needed to compile, and replace them in Task 6.
- [ ] **Step 4:** `go test -race -count=1 ./internal/provider/forgejo/` → PASS.
- [ ] **Step 5: Commit** `feat(forgejo): client core with repository and branch listing`

---

### Task 6: Forgejo pull requests, commits, git auth, secrets

**Files:**
- Modify: `apps/backend/internal/provider/forgejo/client.go`, `mapping.go`, `list.go`
- Create: `apps/backend/internal/provider/forgejo/pulls_test.go`, `secret_test.go`
- Create fixtures: `testdata/pulls_closed_p1.json`, `pulls_closed_p2.json`, `pull_7.json` (merged, merge SHA), `pull_8.json` (merged, `merge_commit_sha: null`), `pull_9.json` (closed, unmerged), `pull_10.json` (open), `pull_7_commits_p1.json`, `pull_7_commits_p2.json`

**Interfaces:**
- Consumes: `provider.NewMergedScanner`, `provider.MergedFetch`, `provider.NewCommit`, `gitx.CredentialEnv`, `gitx.BasicAuthBlob`, `provider.GitUser`.
- Produces: the full `GitProvider` surface plus `var _ provider.GitProvider = (*Client)(nil)`. `pullJSON` fields: `number`, `title`, `state`, `merged bool`, `merged_at *time.Time`, `merge_commit_sha *string`, `created_at`, `html_url`, `user.login`, `head{ref,sha}`, `base{ref,sha}`. `commitJSON`: `sha`, `commit.message`, `commit.author.date`.
- Mapping rules (design §5.3): state `merged`→`StateMerged`, else `open`→`StateOpen`, else `StateClosed`; merge SHA set only when non-nil and non-empty; head SHA from `head.sha`; never set squash SHA or `squashed`.
- Requests: pulls list `state=closed&base=<target>&sort=recentupdate&limit=50&page=N`; commits `limit=50&verification=false&files=false&page=N`.

- [ ] **Step 1: Failing tests** (`pulls_test.go`):
  - `TestListMergedChangesFiltersAndSorts`: server **ignores** `base` and returns p1 = {#7 merged main, #9 closed-unmerged main, #11 merged **develop**} with Link next, p2 = {#8 merged main, older `merged_at` than #7 but newer number}. Result for target `main`: `[7, 8]` ordered by `merged_at` desc; #9 and #11 absent. Query asserts `state=closed`, `base=main`, `sort=recentupdate`, `limit=50`.
  - `TestListMergedChangesNumberSearch`: `"#7"` → `[7]` via `GET /pulls/7`; `"#9"` → empty; `"#404"` (404) → empty, no error.
  - `TestGetChangeMapping`: #7 → `StateMerged`, merge SHA and head SHA set, `MergedAt`/`CreatedAt` parsed, author/source/target/web URL mapped, `Squashed()==false`, `SquashCommitSHA()==""`. #9 → `StateClosed`; #10 → `StateOpen`.
  - `TestGetChangeMergedWithoutMergeSHA`: #8 → `LandingCandidates()` equals `[head.sha]`.
  - `TestGetChangeCommits`: two pages (Link next on p1) → all commits in order; query has `verification=false` and `files=false`; a server returning 251 commits (6 pages of 50, last 1) → `errors.Is(err, provider.ErrTooManyCommits)`; a commit `sha` of `"zzz"` → error.
  - `TestErrorMapping` (table on `GET /repos/atlas/server`): 401, 403 → `ErrAuth`; 404 → `ErrNotFound`; 429 with `Retry-After: 30` → `ErrUnavailable` and message contains `retry after 30`; 500 → `ErrUnavailable`.
  - `secret_test.go` `TestTokenOnlyInHeaderAndGitConfig` (token `fj_secret_token_0123456789`): every error string from the table above lacks the token; `CloneURL(repo)` lacks it; after `AuthorizeGit` no `spec.Args` element contains it, no `spec.Env` element contains it verbatim, `spec.Env` contains `GIT_CONFIG_KEY_0=http.https://git.example.com/.extraheader`, and `spec.Secrets` contains both the token and `gitx.BasicAuthBlob("oauth2", token)`.
- [ ] **Step 2:** `go test ./internal/provider/forgejo/ -run 'Merged|GetChange|Commits|ErrorMapping|Token'` → FAIL.
- [ ] **Step 3: Implement** `ListMergedChanges` (delegates to a `MergedScanner` built in `New` with `c.fetchMergedPage` and `c.GetChange`; the callback keeps `merged && base.ref == target`, returns `upstreamHasNext(h, len(raw)) && len(raw) > 0`), `GetChange` (`gitx.ValidateChangeNumber` first), `GetChangeCommits` (loop, cap at `MaxPRCommits`), `CloneURL`, `AuthorizeGit` (same shape as `gitlab.Client.AuthorizeGit` on main, with `provider.GitUser(c.kind)`).
- [ ] **Step 4:** `go test -race -count=1 ./internal/provider/...` → PASS.
- [ ] **Step 5: Commit** `feat(forgejo): merged pull requests, commits, and git authorization`

---

### Task 7: Provider factory; wire app and hosted-mode auth

**Files:**
- Create: `apps/backend/internal/provider/factory/factory.go`, `factory_test.go`
- Modify: `apps/backend/internal/app/app.go` (provider loop), `apps/backend/internal/auth/verify.go` (delete `buildClient`), `apps/backend/internal/auth/resolver.go`, `apps/backend/internal/auth/providers.go` (`normalizeKind`), `apps/backend/internal/auth/model.go` (`NormalizeBaseURL`)
- Test: `apps/backend/internal/auth/model_test.go`, `apps/backend/internal/auth/providers_test.go`, `apps/backend/internal/app/app_test.go`

**Interfaces:**
- Consumes: `config.ParseKind`, `config.Kind.RequiresBaseURL` (Task 2); `forgejo.New` (Task 5).
- Produces: `func factory.New(id, displayName string, kind config.Kind, baseURL string, token config.Secret, client *http.Client, now func() time.Time) (provider.GitProvider, error)` — github → `github.New`, gitlab → `gitlab.New`, forgejo/gitea → `forgejo.New(..., provider.Kind(kind), ...)`, other → `fmt.Errorf("provider: unknown kind %q", kind)`.

- [ ] **Step 1: Failing tests.**
  - `factory_test.go` `TestNew`: table over the four kinds asserts `Kind()` (gitea reports `gitea`, forgejo `forgejo`) and `BaseURL()`; `"bitbucket"` → error.
  - `auth/model_test.go` `TestNormalizeBaseURL` gains: forgejo `""` → error; gitea `""` → error; forgejo `"https://git.example.com/"` → `"https://git.example.com"`.
  - `auth/providers_test.go`: create with `Kind:"Forgejo"` + base URL succeeds and stores `forgejo`; create with `Kind:"bitbucket"` → `ErrInvalidInput` with message containing `kind must be github, gitlab, forgejo, or gitea`; update an existing github provider to `Kind:"forgejo"` with empty base URL → `ErrInvalidInput` (Review Focus 5). Follow the existing test's construction helpers in that file.
  - `app/app_test.go`: a standalone config with a `forgejo` provider wires into the registry with `Kind()==provider.KindForgejo` (extend `TestNewWiresEverything` or add a sibling using the same setup).
- [ ] **Step 2:** `go test ./internal/provider/factory/ ./internal/auth/ ./internal/app/` → FAIL.
- [ ] **Step 3: Implement.** `app` replaces its switch with `factory.New` and returns the error (after `runner.Close()`, like the register error). `auth.buildClient` is deleted; `verify.go` and `resolver.go` call `factory.New`. `normalizeKind` uses `config.ParseKind`, with the new message. `NormalizeBaseURL` uses `kind.RequiresBaseURL()`, message `auth: base url is required for <kind> providers`. Update the `auth/errors.go` package comment that lists the github/gitlab clients to mention `factory`. Confirm no import cycle: `factory` imports `config`, `provider`, `github`, `gitlab`, `forgejo` only.
- [ ] **Step 4:** `go test -race -count=1 ./... && go test -race -count=1 -tags integration ./... && go vet ./... && go tool golangci-lint run` → all clean.
- [ ] **Step 5: Commit** `feat(provider): single factory for standalone and hosted provider clients`

---

### Task 8: Frontend kinds, labels, repository hint, sub-path parser fix

**Files:**
- Modify: `apps/frontend/src/types/models/provider.ts` (owns `ProviderKind`), `apps/frontend/src/types/models/auth.ts` (delete its `ProviderKind`; `import type { ProviderKind } from "@/types/models/provider"`), `apps/frontend/src/services/api/index.ts` (export `ProviderKind` from `@/types/models/provider`), `apps/frontend/src/services/api/userProviders.ts` and `apps/frontend/src/components/features/settings/UserProviderForm.tsx` (import path only)
- Modify: `apps/frontend/src/lib/strings.ts`, `apps/frontend/src/components/features/newReview/ProviderSelect.tsx`, `apps/frontend/src/components/features/newReview/RepositorySearch.tsx`, `apps/frontend/src/components/features/newReview/NewReviewSheet.tsx`, `apps/frontend/src/lib/repositoryInput.ts`
- Test: `apps/frontend/src/lib/__tests__/repositoryInput.test.ts`, `apps/frontend/src/lib/__tests__/strings.test.ts` (create), `apps/frontend/src/components/features/newReview/__tests__/ProviderSelect.test.tsx` (create, or extend if one exists)

**Interfaces:**
- Produces:
  - `export type ProviderKind = "github" | "gitlab" | "forgejo" | "gitea";`
  - `export const PROVIDER_KIND_LABELS: Record<ProviderKind, string> = { github: "GitHub", gitlab: "GitLab", forgejo: "Forgejo", gitea: "Gitea" };`
  - `export function repositorySearchPlaceholder(kind: ProviderKind | undefined, baseUrl: string | undefined): string` — forgejo/gitea with a base URL → `` `Search repositories, or paste owner/repo or ${baseUrl}/owner/repo` ``; otherwise `strings.searchRepositoriesPlaceholder`.
  - `RepositorySearch` gains prop `provider: Provider | undefined` and uses `repositorySearchPlaceholder(provider?.attributes.kind, provider?.attributes.baseUrl)`.

- [ ] **Step 1: Failing tests.**
  - Parser (base `https://git.example.test/forgejo`): `…/forgejo/atlas/server` → `atlas/server`; `…/forgejo/atlas/server.git` → `atlas/server`; `…/forgejo/` alone → null; `https://git.example.test/atlas/server` (outside prefix) → null; `https://git.example.test/forgejox/atlas/server` → null. Base with trailing slash `https://git.example.test/forgejo/` behaves the same. Root base `https://git.example.test` with `…/atlas/server` → `atlas/server`. Existing GitLab cases stay green.
  - `strings.test.ts`: `repositorySearchPlaceholder("forgejo", "https://git.example.test")` equals `Search repositories, or paste owner/repo or https://git.example.test/owner/repo`; `("github", "https://api.github.com")` equals `strings.searchRepositoriesPlaceholder`; `(undefined, undefined)` likewise.
  - `ProviderSelect.test.tsx`: renders four providers (one per kind) open and asserts the badge text `GitHub`, `GitLab`, `Forgejo`, `Gitea`.
- [ ] **Step 2:** `npm test -- repositoryInput strings ProviderSelect` → FAIL.
- [ ] **Step 3: Implement.** Parser: after the origin check, normalise the base pathname to no trailing slash (`basePath`); if `basePath !== ""`, require `url.pathname === basePath` or `url.pathname.startsWith(basePath + "/")`, else return null; strip `basePath` before the existing leading-slash / trailing-slash / `.git` stripping. Update the doc comment to mention Forgejo/Gitea and the sub-path rule. `ProviderSelect` renders `PROVIDER_KIND_LABELS[provider.attributes.kind]`. `NewReviewSheet` passes `provider` to `RepositorySearch`.
- [ ] **Step 4:** `npm run lint && npm run format:check && npm test` → clean. (`npx tsc --noEmit` via `npm run build` catches a missing label.)
- [ ] **Step 5: Commit** `feat(frontend): forgejo/gitea kinds, kind labels, and sub-path repository URLs`

---

### Task 9: Frontend hosted-mode provider form

**Files:**
- Modify: `apps/frontend/src/lib/schemas/userProvider.ts`, `apps/frontend/src/components/features/settings/UserProviderForm.tsx`
- Test: `apps/frontend/src/lib/schemas/__tests__/auth.test.ts` (or a sibling `userProvider.test.ts` if the provider schema cases already live there), `apps/frontend/src/components/features/settings/__tests__/UserProviderForm.test.tsx`

**Interfaces:**
- Consumes: `ProviderKind`, `PROVIDER_KIND_LABELS` (Task 8).
- Produces: `kind = z.enum(["github", "gitlab", "forgejo", "gitea"])`; both refines become `v.kind === "github" || v.baseUrl !== ""` with message `This provider kind needs a base URL.`

- [ ] **Step 1: Failing tests.** Schema: create with `kind:"forgejo"`, `baseUrl:""` → error on `baseUrl` with the new message; `kind:"gitea"` + `https://tea.example.test` → success; edit schema `kind:"forgejo"`, `baseUrl:""` → error (Review Focus 5); `kind:"bitbucket"` → error. Form: the kind select lists `GitHub`, `GitLab`, `Forgejo`, `Gitea`; with kind `forgejo` the base-URL input placeholder is `https://git.example.com` and helper text `Instance root; /api/v1 is added automatically.` is shown; with kind `gitlab` the placeholder stays `https://gitlab.example.com` and the helper is absent. Update existing assertions on the old `A GitLab provider needs a base URL.` text.
- [ ] **Step 2:** `npm test -- userProvider UserProviderForm auth` → FAIL.
- [ ] **Step 3: Implement.** `SelectItem`s are generated from `PROVIDER_KIND_LABELS` (`Object.entries`, typed). Placeholder/helper text keyed on `kind`.
- [ ] **Step 4:** `npm run lint && npm run format:check && npm test` → clean.
- [ ] **Step 5: Commit** `feat(frontend): forgejo and gitea in the hosted provider form`

---

### Task 10: Documentation

**Files:**
- Modify: `README.md` (Providers section, a new "Private certificate authorities" subsection under Configuration, Known limits)
- Modify: `docs/manual-checklist.md` (new `## Forgejo` section before `## Errors and lifecycle`)

- [ ] **Step 1: README.**
  - Provider table: `TYPE` → `` `github`, `gitlab`, `forgejo`, or `gitea` ``. `BASE_URL` row adds: "Forgejo/Gitea: required, the instance root (sub-path allowed, e.g. `https://example.com/forgejo`); `/api/v1` is appended — do not include it."
  - Example block: `PROVIDERS__HOME__TYPE=forgejo`, `PROVIDERS__HOME__BASE_URL=https://git.example.com`, `PROVIDERS__HOME__TOKEN=...`, `PROVIDERS__HOME__DISPLAY_NAME=Home Forgejo`.
  - Token scopes: `read:repository` and `read:user` (mark "verified" only after Task 11's manual run; until then the text stands as designed).
  - Hosted section: kinds now include forgejo/gitea.
  - Private CAs: design §9 recipe 1 (derived image with `update-ca-certificates`, recommended) and recipe 2 (combined bundle mounted read-only with **both** `SSL_CERT_FILE` and `GIT_SSL_CAINFO`; explain why a CA-only file breaks other providers). State that TLS verification is never disabled.
  - Known limits: SHA-256 object-format repositories unsupported; `[api] MAX_RESPONSE_ITEMS` must be at least 50 (the default).
- [ ] **Step 2: Manual checklist** `## Forgejo` rows (design §8): private-CA setup; browse and search repositories (note whether org-member repos appear); branches with default flag; merged-PR list excludes closed-unmerged; combined review of a merge-commit PR plus a rebase/fast-forward PR (plus squash if available); clone over HTTPS (proves `oauth2` git user); token with exactly `read:repository` + `read:user`; record whether pulls/commits responses carry `Link`; token-leak grep over logs; a `gitea`-kind provider shows the `Gitea` badge.
- [ ] **Step 3:** `npm run format:check` if Prettier covers markdown in this repo (check `apps/frontend/package.json` scope; root docs are likely outside it) — otherwise nothing to run.
- [ ] **Step 4: Commit** `docs: forgejo/gitea provider configuration and private CA trust`

---

### Task 11: Full verification and manual run

**Files:** possibly `README.md` and `docs/manual-checklist.md` (results only).

- [ ] **Step 1: Repository gate.** From the repo root run `make lint`, `make test`, `make test-integration`, `make build`, `make docker-build` (use `timeout` ≥ 600000 ms or `run_in_background`). All must be clean; paste failures verbatim and fix in the owning task's files.
- [ ] **Step 2: Security greps.** `git grep -n InsecureSkipVerify -- apps/backend` → no matches. `git diff origin/main --stat -- apps/backend/internal/review apps/backend/internal/mirror apps/backend/internal/workspace apps/backend/internal/diff` → empty.
- [ ] **Step 3: Manual Forgejo run (needs the user: a live private-CA Forgejo and a token).** Walk the new `## Forgejo` checklist against the `make docker-build` image using design §9 recipe 1, then recipe 2. Tick rows in `docs/manual-checklist.md`; correct the README for anything observed differently (token scopes, `Link` presence, CA recipe). If the user is not available, report the run as outstanding rather than ticking rows.
- [ ] **Step 4: Commit** `docs(task-006): record manual Forgejo verification`

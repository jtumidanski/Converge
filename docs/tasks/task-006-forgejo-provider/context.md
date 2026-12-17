# task-006 Forgejo provider — execution context

Companion to `plan.md`. Read `design.md` for the reasoning; this file is the map.

## State at plan time (2026-12-15)

- task-005 (hosted multi-user mode) **is on `origin/main`**. The design's FR-4.4
  gate resolved to "task-005 merged first": task-006 rebases onto `origin/main`
  (plan Task 1) and implements hosted-mode kinds itself (Tasks 7 and 9).
- The task branch held only docs commits (PRD, design, plan) when the plan was
  written. All file references below are to `origin/main` code.

## Key files (backend, `apps/backend/internal/`)

| File | Role in this task |
|---|---|
| `config/config.go` | `Kind` consts, `buildProvider` TYPE switch and BASE_URL rule → `ParseKind`, `Kind.RequiresBaseURL` |
| `provider/model.go` | `provider.Kind` consts |
| `provider/provider.go` | `GitProvider` interface, `GitUser` (unchanged; `oauth2` for non-GitHub) |
| `provider/httpjson.go` | `DoJSON`; gains `HasNextLink` (moved from GitHub) |
| `provider/filterwalk.go` | `FilterWalk`, used for searched listings |
| `provider/errors.go` | `NewStatusError` → `ErrAuth`/`ErrNotFound`/`ErrUnavailable` |
| `provider/github/list.go` | Source of the merged-PR scan cache moved into `provider/scan.go` |
| `provider/github/list_test.go` | Cache-bound tests move to `provider/scan_test.go`; race test stays |
| `provider/gitlab/client.go` | Reference for `AuthorizeGit` shape incl. `spec.Secrets` (token + `gitx.BasicAuthBlob`) |
| `provider/gitlab/authorize_git_spec_secret_test.go` | Reference for the Forgejo secret test |
| `app/app.go` | Standalone provider loop (switch on `pc.Kind`) → `factory.New` |
| `auth/verify.go` | `buildClient` (deleted) and the verifier probe |
| `auth/resolver.go` | Hosted per-user registry build → `factory.New` |
| `auth/providers.go` | `normalizeKind` → `config.ParseKind` |
| `auth/model.go` | `NormalizeBaseURL` → `kind.RequiresBaseURL()` |
| `gitx/credentials.go` | `CredentialEnv`, `BasicAuthBlob` |

New packages: `provider/forgejo` (client, mapping, list, tests, `testdata/`),
`provider/factory`.

## Key files (frontend, `apps/frontend/src/`)

| File | Role |
|---|---|
| `types/models/provider.ts` | Single owner of `ProviderKind` after this task |
| `types/models/auth.ts` | Has a duplicate `ProviderKind` on main; delete it and import from `provider.ts` |
| `services/api/index.ts` | Re-exports `ProviderKind` from `auth.ts` today; point it at `provider.ts` |
| `lib/strings.ts` | Gains `PROVIDER_KIND_LABELS`, `repositorySearchPlaceholder` |
| `lib/repositoryInput.ts` | `parseRepositoryInput`: sub-path bug fix |
| `components/features/newReview/{ProviderSelect,RepositorySearch,NewReviewSheet}.tsx` | Badge label, placeholder wiring |
| `lib/schemas/userProvider.ts`, `components/features/settings/UserProviderForm.tsx` | Hosted form kinds, base-URL rule, helper text |

## Decisions (beyond design.md)

- `config.ParseKind` added so `config` and `auth` share one kind list, the same
  way `RequiresBaseURL` shares the base-URL rule (design §7 intent applied to
  the kind switch as well).
- `MergedScanner` takes a `ChangeGetter` for number search so the whole of
  GitHub's `ListMergedChanges` moves, not just the cache.
- The `MergedFetch` callback contract: return filtered items, and
  `hasNext=false` when the upstream page was empty (preserves GitHub's
  `hasNext && len(raw) > 0`).
- Forgejo `AuthorizeGit` declares `spec.Secrets` like GitHub/GitLab do on main.
  The design predates the rebase and does not mention it.
- `auth`'s own `defaultGitHubBaseURL` duplicate is left alone (out of scope).

## Verified API facts

See design §2 (checked against Forgejo 17.0.3 swagger). Fixture JSON must
follow those schemas: `merged` is a bool, `merge_commit_sha` may be `null`,
branch SHA is `commit.id` (not `commit.sha`), the repo-list query is
`order_by=name`, and pagination uses `page`/`limit`.

## Dependencies and risks

- Behaviour of GitHub listing must be unchanged by the scanner move. Its
  existing `client_test.go` is the regression net.
- `make docker-build` and the manual Forgejo run (Task 11) need Docker and a
  live private-CA Forgejo with a token. The manual run needs the user.
- Unverified until the manual run: minimal token scopes (`read:repository`,
  `read:user`), presence of `Link` on pulls/commits, org-member repos in
  `/user/repos`, and the libcurl CA-precedence claim in design §9.

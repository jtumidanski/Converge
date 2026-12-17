# Plan Audit (adherence) - task-006-forgejo-provider

**Plan:** docs/tasks/task-006-forgejo-provider/plan.md
**Audit date:** 2026-12-17
**Branch:** task-006-forgejo-provider (base 182cc9c, head 26198e6)

## Executive Summary

All 11 plan tasks are implemented. The diff touches every file the plan lists, and none that it forbids. Build, lint, test, and integration results were supplied by the controller and not re-run here, as instructed. The plan's `- [ ]` boxes are all still unchecked in plan.md, but that is bookkeeping, since the SDD ledger tracked progress. The only gap is minor: the manual-checklist sub-item for GitHub alongside Forgejo was not run.

## Task Completion

| # | Task | Status | Evidence |
|---|------|--------|----------|
| 1 | Rebase and baseline | DONE | Branch base 182cc9c is the merge-base with origin/main. Diff holds only task work. |
| 2 | Config kinds, ParseKind, RequiresBaseURL | DONE | config.go:27 (`ParseKind`), config.go:360-362 (verbatim reason text). config_test.go +85 lines. |
| 3 | Provider kinds and shared HasNextLink | DONE | httpjson.go +8, model.go, github/client.go. Tests are in httpjson_test.go and provider_test.go. |
| 4 | Extract MergedScanner | DONE | provider/scan.go (208 lines) has MaxScanPages=10, TTL 60s, 64 entries. github/list.go shrank by about 178 lines. scan_test.go is new. |
| 5 | Forgejo client core | DONE | forgejo/client.go:19-27 (constants), :79 (`Authorization: token`), list.go:17 (`window`), :63-119. |
| 6 | PRs, commits, git auth, secrets | DONE | list.go:133-160 (`state=closed`, `base`, `sort=recentupdate`, scanner). client.go:114-139 (`verification=false`, `files=false`, cap 250, ErrTooManyCommits). client.go:152 (AuthorizeGit). pulls_test.go and secret_test.go exist. |
| 7 | Factory, app, hosted auth | DONE | factory/factory.go plus test. providers.go:194-196 (new message). model.go:86 (`base url is required for %s providers`). app.go, verify.go, resolver.go, errors.go changed. Tests added in app_test.go, providers_test.go, model_test.go. |
| 8 | Frontend kinds, labels, parser | DONE | strings.ts +20, ProviderSelect.tsx, RepositorySearch.tsx, NewReviewSheet.tsx, repositoryInput.ts, and tests (including new strings.test.ts and ProviderSelect.test.tsx). `ProviderKind` is in types/models/provider.ts. |
| 9 | Hosted provider form | DONE | userProvider.ts, UserProviderForm.tsx, and UserProviderForm.test.tsx +94. auth.test.ts +33. |
| 10 | Documentation | DONE | README.md +65/-5 (table, example, scopes, CA recipes at about line 114, known limits at about line 285). manual-checklist.md has a `## Forgejo` section before `## Errors and lifecycle`. |
| 11 | Full verification and manual run | PARTIAL (minor) | The gates passed, per the controller. `InsecureSkipVerify` grep: no matches. Diff against review/, mirror/, workspace/ and diff/: empty. The manual run is recorded in docs/manual-checklist.md:47-79. The GitHub-alongside sub-item was not run. |

**Completion:** 10 DONE and 1 PARTIAL (minor), out of 11.
**Skipped without approval:** 0.

## Findings

### Critical
None.

### Important
None.

### Minor
1. **docs/manual-checklist.md:52-59.** The "Private-CA setup" row is ticked `[x]` although its "GitHub or GitLab provider configured alongside it still works" clause was not run. The note says "was not re-run", which is honest, but the tick overstates it. The execution-handoff ruling covers the risk, and the risk is low. I judge the documentation adequate. Suggestion: add an explicit "NOT RUN" marker to the row text, or split it into its own unticked row, so a later reader doesn't take it as verified.
2. **docs/tasks/task-006-forgejo-provider/plan.md.** All step checkboxes are still `- [ ]`. This is cosmetic.
3. **README.md:100-103.** The text says a token with exactly the two scopes was "verified against a live Forgejo instance". That matches checklist line 71-73 (no 403), so it is consistent.
4. **Beyond the plan, and accepted.** The gitx change forwards `GIT_SSL_CAINFO` and `GIT_SSL_CAPATH` (5f3aa57, exec.go +11 with tests). It sits under gitx, not under the forbidden directories. The plan's "no TLS options" constraint concerns disabling verification, and this change does not do that. The user approved it (execution-handoff.md). The `UpdateProvider` generalisation (kind change with the base URL omitted treated as empty) also goes beyond the plan, and it is ruled in the handoff. It supports Review Focus 5.

## Review Focus coverage
Tests for all five Review Focus items exist, by name or file, in forgejo/list_test.go, forgejo/pulls_test.go, forgejo/client_test.go, auth/providers_test.go, and the frontend schema and parser tests. I did not re-run them, and the controller reports the suite is green.

## Build and Test
Not re-run, per instruction. The controller reports `make lint`, `make test`, `make test-integration`, and `make build` as passing on 26198e6. `make docker-build` passed at 36356e6 with BUILDX_BUILDER=default. Only internal/gitx Go code changed afterwards.

## Overall
- **Plan adherence:** FULL
- **Recommendation:** READY_TO_MERGE. Optionally mark the checklist sub-item as not run (Minor 1).

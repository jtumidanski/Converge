# task-006 execution handoff

Written by the `/execute-task 006` controller at the context-handoff threshold
(session 2). The SDD ledger is `.superpowers/sdd/plan/progress.md`
(git-ignored scratch in this worktree).

## State

- Plan Tasks 1–11 are complete.
- The final-review fix wave (`4e889f2`) passed its scoped re-review:
  M1–M4, M6, README CA placement and `UpdateProvider` re-derivation were all
  addressed, with no new breakage.
- `make docker-build` passes with `BUILDX_BUILDER=default`. The local `atlas`
  buildx builder is broken (cgroup-parent), which is an environment problem.
- Task 11 Step 3, the live run against a private-CA Forgejo, is done and
  recorded in `docs/manual-checklist.md` (commit `b124f10`).
  - Every Forgejo item passes on image `0.0.0-5f3aa57`.
  - The GitHub-alongside sub-item was not run, because no GitHub token was
    available.
- The manual run found a bug. README CA recipe 2 (mounted bundle +
  `GIT_SSL_CAINFO`) failed because `gitx.ExecRunner.baseEnv` gives git an
  isolated environment that dropped the variable.
  - Fix `5f3aa57`: forward only `GIT_SSL_CAINFO` and `GIT_SSL_CAPATH`, and
    only when they are non-empty. The user chose this over dropping recipe 2.
  - The task review was clean (spec ✅, quality approved).
  - After the fix, recipe 2 passed live.
- Since `5f3aa57`, only the targeted gitx tests, `go vet` and `golangci-lint`
  have run, plus `make docker-build`.

## Remaining

1. Re-run the full gate on HEAD, because `5f3aa57` changed Go code: `make lint`,
   `make test`, `make test-integration` and `make build`.
2. Run `superpowers:requesting-code-review`, which CLAUDE.md requires before a
   PR. It dispatches plan-adherence, backend and frontend reviewers into
   `audit.md`.
3. Run `superpowers:finishing-a-development-branch`, and open the PR with
   `tea`, not `gh`. Base it on `main`. The branch is not yet on the remote.
4. When finishing, list every `Ruling:` line from the ledger to the user. Then
   delete `.superpowers/sdd/plan/`.

## Rulings made during execution

- Ruling: the fix wave generalised `UpdateProvider`. A kind change with the
  base URL omitted is treated as empty. Cost if wrong: a small behaviour change
  for kind switches made through the raw API.
- Ruling: M5, the stale comment in migration `0001_init.sql`, is left as is,
  because applied migrations must not be edited. Cost if wrong: one stale
  comment.
- Accepted with no code change:
  - The forgejo client reads `h["Link"]` by its canonical key.
  - The forgejo change request reports commit count 0, as design §5.3
    specifies.
- Ruling: the GitHub-alongside sub-item was left unrun, and the checklist
  notes it. Cost if wrong: an `SSL_CERT_FILE` bundle regression for GitHub
  would go undetected. The risk is low, because the bundle includes the
  system CAs.
- Decision by the user: fix the recipe 2 git environment rather than drop
  the recipe.

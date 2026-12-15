# Execution notes — session 9 (close the merge review, pre-PR review)

Session 8 left merge-review item 3 (Important) and item 4 (Minor) open. Session 9 closed both,
ran the pre-PR code review on everything after the merge (`e975837..HEAD`), and fixed what it
found.

## Commits

| Commit | What |
| --- | --- |
| `72fcf61` | Login, Register, ProviderSettings and AccountSettings drop the `p-10` that doubled AppShell's padding and publish breadcrumbs: "Log in", "Register", "Settings › Providers", "Settings › Account" ("Settings" does not link; there is no settings index route). `RequireAuth`'s placeholder drops `p-10` too. `ModeGate` keeps its `p-10` because it renders outside AppShell. Test: `pages/__tests__/breadcrumbs.test.tsx`. |
| `71e2fad` | `api/isolation_test.go`: unauthenticated-401 row for `GET /api/providers/fake/repositories/owner%2Frepo/branches` (merge-review item 4). |
| `5fefd29` | Settings forms keep their old readable widths (`max-w-3xl` providers, `max-w-2xl` account) on the inner block; the page header spans AppShell's width. |
| `5b75048` | `clearAccountData()` also removes sessionStorage `converge:selection:*`. `useSelection` persists full `Change` objects (titles, authors, repository names) there, so a second user signing in on the same tab inherited them. `test/setup.ts` clears sessionStorage between tests. The breadcrumbs test asserts the latest call (`lastTrail()`), because clearing the call-through spy causes "Invalid hook call". |
| `2a912f0` | Selection key helpers moved to `lib/storage/selection.ts` so `lib/storage` does not import a hooks module. |
| `c84ec3f` | Post-merge frontend audit section in `audit-frontend.md`. |

## Reviews

- **Task review** of `72fcf61..71e2fad`: spec ✅, no Critical or Important findings.
- **Pre-PR review**, two reviewers on `e975837..5fefd29`:
  - The frontend-guidelines audit returned PASS.
  - The general review found one Important issue, the sessionStorage selection leak. It was fixed in `5b75048`, and a scoped re-review marked it ADDRESSED.
  - The re-review raised one layering Minor, fixed in `2a912f0`.

## Deferred Minors

- Page titles on the four hosted pages are string literals, while their breadcrumb labels live in
  `strings.ts`.
- `removeKeys` fires no store notification. Every caller navigates away or clears the cache
  right after, so nothing is visible.
- A failed logout request keeps local data. This is deliberate: the session may still be live.
- Other tabs are not cleared on logout.
- Session 7's residual #1 still stands: the default arm in `api/errors.go` reports `GIT_FAILURE`
  for a hosted database fault. The user deferred it.

## Gates at final code HEAD (`c84ec3f`)

`make lint`, `make test`, `make test-integration`, `make build`, `BUILDX_BUILDER=default make docker-build`: all exit 0. Frontend: 520/520 tests. `dist/.gitkeep` still tracked.

## Resume here

1. Push `task-005-hosted-multi-user-mode` and open the PR:
   `tea pr create --base main --head task-005-hosted-multi-user-mode`. The required check is
   `ci / validate (pull_request)`.
2. After the merge, follow the deploy plan in `execution-notes-8.md` ("Resume here" step 3) on a
   new branch off `main`.

## CI failure after the push, and the decision to replace `modernc.org/sqlite`

After the push, PR #10's `ci / validate` failed twice, the original run and a re-run (Forgejo
run 23136, job 193738). Both attempts died the same way:

- Lint passed.
- `make test` started `go test -race -count=1 ./...`.
- After that the log has no further output: no package `ok`, no `FAIL`, no panic and no
  "Job failed" footer. About 12 minutes later the job was marked failed.
- The Go cache missed (`Cache not found for input keys: go-linux-x64-1.27.5-b0ff…`), because the
  workflow wipes `/work/ci-cache` and the cache is only saved by a post-step after a successful
  job. Every failure therefore leaves the next run cold too.

Cold-cache reproduction (`GOCACHE=$(mktemp -d) go test -race -count=1 ./...`, 24 cores):

| Tree | Time | Peak memory over baseline |
| --- | --- | --- |
| `main` (`48895f8`) | 56s | ~1.5 GB |
| this branch | 71s | ~6.5 GB |

The difference is `modernc.org/sqlite`. It is SQLite's C source machine-translated to Go, plus a
translated libc: 148 MB of source. Under `-race` every line is instrumented, and four test
binaries link it in parallel. The runner most likely runs out of memory. That is inferred, not
confirmed, because the runner host is not reachable from the dev box.

Tooling notes:

- `tea actions runs logs` is broken against this Forgejo (JSON shape mismatch). Use the API
  instead: `GET /api/v1/repos/jtumidanski/Converge/actions/runs/<id>/jobs`, then
  `GET .../actions/jobs/<job-id>/logs`, with the tea token and
  `--cacert ~/.local/share/tumidanski-ca/tumidanski-ca.crt`.
- On WSL, `free`-sampling works for measuring memory; `/usr/bin/time` is not installed.

**User decision (session 9): switch to `github.com/mattn/go-sqlite3`, the cgo driver atlas
uses.** The user rejected the alternatives: Postgres with pgx, and `ncruces/go-sqlite3`. This
amends PRD §316 / design §199, which had ruled mattn out to keep `CGO_ENABLED=0`.

## Resume here (supersedes the section above)

The next unit of work is the driver swap. It needs a fresh session: `/clear`, then
`/execute-task 005`, then dispatch one implementer from this brief.

1. **Driver.** Replace `modernc.org/sqlite` with `github.com/mattn/go-sqlite3`, using the latest
   v1.14.x (atlas pins v1.14.24). `go mod tidy` must remove modernc and `modernc.org/libc` from
   go.mod and go.sum. The only code that touches the driver is `apps/backend/internal/db/db.go`
   (lines 23-26, plus the DSN at 63-67):
   - The driver name changes from `"sqlite"` to `"sqlite3"`.
   - The DSN syntax changes from `_pragma=journal_mode(WAL)&_pragma=busy_timeout(5000)&_pragma=foreign_keys(1)`
     to mattn's `_journal_mode=WAL&_busy_timeout=5000&_foreign_keys=on`. Verify the parameter
     names against mattn's README for the pinned version. Do not recall them from memory.
   - Add a test proving the pragmas took effect: `PRAGMA journal_mode`, `busy_timeout` and
     `foreign_keys` read back the expected values on an opened handle. If an existing test
     already does this, keep it green.
   - Rewrite the comment block that justifies modernc.
2. **cgo-off builds.** Without cgo, mattn compiles to a stub that errors when a connection is
   opened.
   - **Ruling (provisional):** `CGO_ENABLED=0` builds remain valid for standalone mode, which
     never opens the database. Release tarballs from `tools/build-backend.sh` stay
     `CGO_ENABLED=0` and cross-compiled, so they are standalone-only. Hosted mode is supported
     in the Docker image.
   - Hosted mode in a cgo-off binary must **fail fast at startup** with a clear error that says
     hosted mode requires a cgo-enabled build. It must not fail on the first login. Check that
     `db.Open` pings and that `app`/`cmd` surface the error, and add a test if one is practical.
   - Document the limitation in README or the config docs, wherever `CONVERGE_MODE` is
     documented.
   - **If wrong:** the release tarballs would need per-platform cgo toolchains. Surface this to
     the user in the PR description.
3. **Dockerfile.** In the `golang:1.27-alpine` backend stage, `apk add --no-cache build-base`
   and build the `converge` binary with `CGO_ENABLED=1`. `converge-cli` can stay
   `CGO_ENABLED=0` if it does not link `internal/db`; check with
   `go list -deps ./cmd/converge-cli | grep go-sqlite3`.
   - The runtime stage is `alpine:3.25` (musl), the same libc as the builder, so a dynamically
     linked binary runs.
   - Keep `-trimpath`.
   - Smoke-test the image in hosted mode exactly as session 8 did. Use
     `BUILDX_BUILDER=default make docker-build`, then `docker run -e CONVERGE_MODE=hosted -e CONVERGE_SECRET_KEY=...`:
     - healthz reports database ok;
     - register returns 201;
     - `/me` returns 200.
4. **Gates and docs.**
   - CLAUDE.md's `CGO_ENABLED=0 go build ./...` gate stays, because the stub still compiles. Add
     one line noting that hosted mode needs cgo.
   - Amend `prd.md` §316 and `design.md` §199 and §526 with a dated note recording the switch
     and its reason (this section), without rewriting history.
   - Update `context.md` if it names modernc.
   - Run all five gates from a clean tree, then re-measure the cold run with
     `GOCACHE=$(mktemp -d) go test -race -count=1 ./...` and record peak memory. The target is
     close to `main`'s ~1.5 GB.
   - The CI runner already has gcc, because `-race` on linux needs cgo.
5. **Review, push and watch CI.** Run the task review, then push. Watch run status through the
   API, because tea's log command is broken. Only after a green `ci / validate (pull_request)`,
   continue with the old steps: PR #10 title and description (ask the user first), merge, then
   the deploy from execution-notes-8.

Optional, and independent of the above: make the workflow's Go cache save even when the job
fails (`actions/cache/save` with `if: always()`). This only needs doing if cold builds remain
slow after the swap.

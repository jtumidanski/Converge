# Execution notes — session 10 (test memory)

## Summary and resume point

Session 10 found that the session-9 diagnosis was incomplete. `modernc.org/sqlite` was not the
main memory cost: with mattn in place, the cold `-race` run still peaked at about 6.8 GB.

- **Task D** (`d95f9ad`, `6d14324`): the driver swap to `mattn/go-sqlite3`, as briefed in
  execution-notes-9. Review was clean.
- **User decision:** keep the swap, and lower the Argon2 cost in tests.
- **Task E** (`cb71209`, `b0e6b66`): adds the test seam described below, and carries over the
  Task D review Minors. Review was clean.

Parked Minors are listed in `sdd-ledger.md` under session 10.

**Resume here:**

1. Push the branch, then watch `ci / validate (pull_request)` on PR #10 through the API. The
   method is in execution-notes-9's tooling notes.
2. If the job runs out of memory again, add a `-parallel` cap to the Makefile's `go test`.
3. Once CI is green, settle PR #10's title and description with the user. The description must
   say that release tarballs are cgo-off and support standalone mode only. Then merge, and deploy
   as described in execution-notes-8.

## Test memory

CI's `ci / validate` died with no output during `go test -race -count=1 ./...`. Session 10 found
the cause: the `internal/auth` test binary. Most of its tests call `t.Parallel()`, and each one
computed a real Argon2id hash at the production cost (m=65536 KiB). That cost 64 MiB per hash, at
`-parallel=24`, under the race detector.

**Fix.** `HashPassword` now hashes at the package variable `hashParams` (in
`apps/backend/internal/auth/password.go`), which is initialised from the FR-2.3 constants. Only
`_test.go` code writes it. `internal/auth/main_test.go` has a `TestMain` that lowers it to
m=1024 KiB, t=1, p=4 and recomputes `dummyHash` at that cost, so the login timing defence stays
equal-cost inside the test binary. Before lowering anything, `TestMain` records the production
state. `TestProductionHashParamsArePinned` asserts that state is t=1, m=65536, p=4, key 32, salt 16,
and that the dummy hash was built at that cost. `TestEncodedFormIsPHC` still asserts the literal
`$argon2id$v=19$m=65536,t=1,p=4$` prefix, through a test-only export that hashes at the recorded
production parameters. The login allocation-floor test now scales its floor to ¾ of the active
`m`: 768 KiB at test cost. A login that skips the hash allocates about 10 KB, so the margin is
about 72x.

Measurements: 24 cores, 52 GB RAM, WSL2. Peak memory is `free` "used" sampled every 0.5 s,
minus the value just before the run. Per-binary RSS is `ru_maxrss` of a prebuilt
`go test -race -c` binary, run in its package directory.

| Measurement | Before (`6d14324`) | After |
| --- | --- | --- |
| `internal/auth` test binary, peak RSS | 6130 MB | 365–387 MB |
| Cold `GOCACHE=$(mktemp -d) go test -race -count=1 ./...`, wall time | 79 s | 78–80 s |
| Cold run, peak over baseline | 7.77–7.79 GB | 1.95–2.13 GB |
| Warm-cache run, peak over baseline | not measured | 1.94 GB |

The "before" cold runs exit 1 because of one `gitx` test that needs a git repository: the
measured tree was a `git archive` export, not a checkout. That failure has no effect on the
memory figures.

The remaining ~2 GB is runtime, not build: a warm-cache run peaks at the same level. It is the
sum of the test binaries `go test` runs concurrently. Other packages that register or log in
users, measured the same way after the change:

| Package | Peak RSS | Peak RSS if production cost were 1 MiB (scratch experiment) |
| --- | --- | --- |
| `internal/api` | 456 MB | 63 MB |
| `internal/app` | 306 MB | 50 MB |
| `cmd/converge-cli` | 189 MB | 51 MB |
| `internal/provider/github` | 241 MB | 245 MB (not hashing) |
| `cmd/converge` | 164 MB | not measured |

None of these is over the ~500 MB threshold set for applying the seam, so it was not extended.
Extending it would also need an exported setter in non-test `auth` code, because another
package's tests cannot reach an unexported variable, and the requirement forbids that setter.
Hashing accounts for most of `api`, `app` and `converge-cli`. If CI still runs out of memory, the
next lever is one of these:

- a test-support hook for those packages, which needs a decision on how it can be exported without
  a production setter;
- `-p`/`-parallel` limits in the Makefile.

A CI runner with fewer cores also runs fewer test binaries and fewer parallel tests at once. On
such a runner the peak should be lower than this 24-core figure.

## Minors carried over from the Task D review

- `internal/db.Open` now checks `cgoEnabled` first, before it validates the path or creates the
  parent directory. A cgo-off hosted start no longer leaves an empty directory behind. Test:
  `TestOpenWithoutCgoLeavesNoDirectoryBehind` (build tag `!cgo`).
- `design.md` §5 and `context.md` now carry dated (2026-12-15) notes: `mattn/go-sqlite3` is cgo,
  so the "both additions are pure Go" claim is stale. The original text stays visible.

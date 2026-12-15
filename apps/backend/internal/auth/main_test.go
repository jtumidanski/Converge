package auth

import (
	"os"
	"testing"
)

// testHashParams is the Argon2id cost this package's tests hash at. m=1024 KiB
// is far above the Argon2 minimum of 8*p KiB, so every code path is the real
// one, but a hash allocates 1 MiB instead of 64 MiB. At the production cost,
// dozens of parallel tests under -race drove this test binary to ~6 GiB RSS
// and CI out of memory.
var testHashParams = phcParams{memory: 1024, time: 1, threads: 4}

// hashParamsBeforeSeam and dummyHashBeforeSeam record the package state as
// production initialisation left it — after every var initialiser and init()
// function, before TestMain changes anything. TestProductionHashParamsArePinned
// asserts on them, so an edited constant, or a non-test write to hashParams,
// fails loudly even though the rest of the suite runs at testHashParams.
var (
	hashParamsBeforeSeam phcParams
	dummyHashBeforeSeam  string
)

// TestMain lowers the hashing cost for the whole test binary. The internal
// (auth) and external (auth_test) test packages link into one binary and share
// this package's state, and Go permits only one TestMain per binary, so this
// one covers both. It runs before any test starts, so no test goroutine can
// observe the write.
func TestMain(m *testing.M) {
	hashParamsBeforeSeam = hashParams
	dummyHashBeforeSeam = dummyHash
	setHashParams(testHashParams)
	os.Exit(m.Run())
}

// setHashParams changes the cost HashPassword writes at and recomputes
// dummyHash at that cost, so Login's unknown-username path keeps costing
// exactly what a wrong-password login costs. Only TestMain may call it: it is
// not safe once tests are running.
func setHashParams(p phcParams) {
	hashParams = p
	dummyHash = mustDummyHash()
}

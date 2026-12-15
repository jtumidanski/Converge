package auth

import (
	"errors"
	"testing"
)

// TestDummyHashCostsExactlyWhatARealVerifyCosts is the other half of the
// FR-2.5 timing guard, and the deterministic one: verifying against the dummy
// can only cost what verifying a real stored hash costs if it carries the same
// Argon2id parameters. Asserting the parameters is exact, where a wall-clock
// comparison is a measurement of the machine.
func TestDummyHashCostsExactlyWhatARealVerifyCosts(t *testing.T) {
	t.Parallel()
	stored, err := HashPassword("correct horse battery staple")
	if err != nil {
		t.Fatalf("HashPassword: %v", err)
	}
	realParams, _, _, err := decodePHC(stored)
	if err != nil {
		t.Fatalf("decodePHC(stored): %v", err)
	}
	dummyParams, _, _, err := decodePHC(dummyHash)
	if err != nil {
		t.Fatalf("decodePHC(dummyHash): %v", err)
	}
	if dummyParams != realParams {
		t.Fatalf("dummyHash parameters %+v differ from a real hash's %+v; the unknown-username path would cost a different amount and disclose that the username does not exist",
			dummyParams, realParams)
	}
}

// TestProductionHashParamsArePinned pins the FR-2.3 Argon2id cost that a built
// binary hashes at: t=1, m=65536 KiB, p=4, a 32-byte key and a 16-byte salt.
// The rest of this test binary runs at the lowered testHashParams, so this
// asserts on the state TestMain recorded before lowering it. An edited
// constant, or any non-test code that writes hashParams during
// initialisation, fails here.
func TestProductionHashParamsArePinned(t *testing.T) {
	t.Parallel()
	want := phcParams{memory: 65536, time: 1, threads: 4}
	if hashParamsBeforeSeam != want {
		t.Fatalf("production hash parameters = %+v, want %+v (FR-2.3)", hashParamsBeforeSeam, want)
	}
	if argonKeyLen != 32 || argonSaltLen != 16 {
		t.Fatalf("key length %d, salt length %d; want 32 and 16 (FR-2.3)", argonKeyLen, argonSaltLen)
	}
	// The production timing defence: the dummy hash initialisation built must
	// carry the production cost, or an unknown-username login would be cheaper
	// than a wrong-password one.
	dummyParams, _, _, err := decodePHC(dummyHashBeforeSeam)
	if err != nil {
		t.Fatalf("decodePHC(production dummyHash): %v", err)
	}
	if dummyParams != want {
		t.Fatalf("production dummyHash parameters = %+v, want %+v", dummyParams, want)
	}
}

// TestHashParamsSeamIsActive proves TestMain actually lowered the cost, so the
// memory saving the seam exists for is real rather than assumed.
func TestHashParamsSeamIsActive(t *testing.T) {
	t.Parallel()
	if hashParams != testHashParams {
		t.Fatalf("hashParams = %+v, want the test cost %+v", hashParams, testHashParams)
	}
	stored, err := HashPassword("correct horse battery staple")
	if err != nil {
		t.Fatalf("HashPassword: %v", err)
	}
	got, _, _, err := decodePHC(stored)
	if err != nil {
		t.Fatalf("decodePHC: %v", err)
	}
	if got != testHashParams {
		t.Fatalf("HashPassword wrote %+v, want the test cost %+v", got, testHashParams)
	}
}

// TestDummyHashNeverMatchesAnyPassword proves the FR-2.5 timing fixture is a
// well-formed Argon2id encoding (so Login's verify against it costs the same
// as a real one) that can never verify true for any candidate password: it
// is derived from a random secret nothing else can supply.
func TestDummyHashNeverMatchesAnyPassword(t *testing.T) {
	t.Parallel()
	for _, candidate := range []string{"", "password", "correct horse battery staple"} {
		if err := VerifyPassword(dummyHash, candidate); !errors.Is(err, ErrPasswordMismatch) {
			t.Fatalf("VerifyPassword(dummyHash, %q) = %v, want ErrPasswordMismatch", candidate, err)
		}
	}
}

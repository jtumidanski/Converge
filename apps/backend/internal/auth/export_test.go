package auth

// Test-only exports for the auth_test package. This file is compiled only by
// `go test`, so none of these reach a built binary.

// ArgonVerifyFloor is a conservative lower bound on the bytes one Argon2id
// verify must allocate at the cost the test binary hashes at: three quarters
// of the block array, which alone is m KiB. A login whose allocation reaches
// this floor cannot have skipped the hash.
func ArgonVerifyFloor() uint64 {
	return uint64(hashParams.memory) * 1024 * 3 / 4
}

// HashPasswordAtProductionCost hashes at the parameters production
// initialisation set, ignoring the lowered test cost. It exists so the stored
// shape can still be pinned at the FR-2.3 values.
func HashPasswordAtProductionCost(password string) (string, error) {
	return hashPasswordWith(hashParamsBeforeSeam, password)
}

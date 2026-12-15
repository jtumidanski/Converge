//go:build !cgo

package db_test

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"testing"

	"github.com/jtumidanski/converge/internal/db"
)

// TestOpenWithoutCgoFailsFast proves a CGO_ENABLED=0 binary reports the
// missing cgo at Open (hosted startup) rather than on the first login.
func TestOpenWithoutCgoFailsFast(t *testing.T) {
	_, err := db.Open(context.Background(), db.Options{Path: filepath.Join(t.TempDir(), "c.db")})
	if !errors.Is(err, db.ErrCgoRequired) {
		t.Fatalf("Open error = %v, want ErrCgoRequired", err)
	}
}

// TestOpenWithoutCgoLeavesNoDirectoryBehind proves the cgo check runs before
// Open creates the database's parent directory, so a failed cgo-off hosted
// start does not leave an empty directory on disk.
func TestOpenWithoutCgoLeavesNoDirectoryBehind(t *testing.T) {
	parent := filepath.Join(t.TempDir(), "not-yet-created")
	_, err := db.Open(context.Background(), db.Options{Path: filepath.Join(parent, "c.db")})
	if !errors.Is(err, db.ErrCgoRequired) {
		t.Fatalf("Open error = %v, want ErrCgoRequired", err)
	}
	if _, statErr := os.Stat(parent); !errors.Is(statErr, os.ErrNotExist) {
		t.Fatalf("Open created %s before failing on cgo (stat error = %v); the cgo check must come first", parent, statErr)
	}
}

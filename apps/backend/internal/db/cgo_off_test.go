//go:build !cgo

package db_test

import (
	"context"
	"errors"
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

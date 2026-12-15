//go:build !cgo

package db

// cgoEnabled is false when the SQLite driver is the stub that always errors.
const cgoEnabled = false

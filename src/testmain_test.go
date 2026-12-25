package main

import (
	"os"
	"testing"
)

func TestMain(m *testing.M) {
	// Stores still write a temp file and rename it over the old one, but
	// skip the fsync: durability across power loss isn't what tests check,
	// and on macOS each fsync takes milliseconds.
	syncFile = func(*os.File) error { return nil }
	os.Exit(m.Run())
}

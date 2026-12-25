package main

import (
	"os"
	"strings"
	"testing"
)

func TestMain(m *testing.M) {
	// Keep the developer's own settings out of the config tests.
	for _, setting := range os.Environ() {
		key, _, _ := strings.Cut(setting, "=")
		cfg := defaultConfig()
		if err := applyConfigSetting(&cfg, key, "2"); err != nil || cfg != defaultConfig() {
			os.Unsetenv(key)
		}
	}
	// Stores still write a temp file and rename it over the old one, but
	// skip the fsync: durability across power loss isn't what tests check,
	// and on macOS each fsync takes milliseconds.
	syncFile = func(*os.File) error { return nil }
	os.Exit(m.Run())
}

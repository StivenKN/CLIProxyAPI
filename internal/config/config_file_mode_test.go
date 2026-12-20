package config

import (
	"os"
	"path/filepath"
	"testing"
)

// The config holds API keys and the management secret. os.WriteFile keeps an
// existing file's mode, so a config created 0644 stayed world-readable after
// the proxy rewrote it (e.g. when hashing the management secret at startup).
func TestConfigRewriteRestrictsExistingFileToOwner(t *testing.T) {
	path := filepath.Join(t.TempDir(), "config.yaml")
	if err := os.WriteFile(path, []byte("management:\n  secret-key: plain\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(path, 0o644); err != nil {
		t.Fatal(err)
	}
	if err := SaveConfigPreserveCommentsUpdateNestedScalar(path, []string{"management", "secret-key"}, "hashed"); err != nil {
		t.Fatalf("save: %v", err)
	}
	info, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	if mode := info.Mode().Perm(); mode != 0o600 {
		t.Fatalf("config mode = %o, want 600", mode)
	}
}

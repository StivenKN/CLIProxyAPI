package management

import (
	"os"
	"path/filepath"
	"testing"
)

// PUT config.yaml rewrites the config in place; it must leave it owner-only,
// whether it creates the file or replaces a world-readable one.
func TestWriteConfigRestrictsFileToOwner(t *testing.T) {
	dir := t.TempDir()
	existing := filepath.Join(dir, "existing.yaml")
	if err := os.WriteFile(existing, []byte("port: 8317\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(existing, 0o644); err != nil {
		t.Fatal(err)
	}
	for _, path := range []string{existing, filepath.Join(dir, "new.yaml")} {
		if err := WriteConfig(path, []byte("port: 8317\n")); err != nil {
			t.Fatalf("WriteConfig(%s): %v", path, err)
		}
		info, err := os.Stat(path)
		if err != nil {
			t.Fatal(err)
		}
		if mode := info.Mode().Perm(); mode != 0o600 {
			t.Fatalf("%s mode = %o, want 600", filepath.Base(path), mode)
		}
	}
}

package watcher

import (
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/fsnotify/fsnotify"
	"github.com/router-for-me/CLIProxyAPI/v8/internal/config"
)

// A real deletion that lands inside the remove debounce window of an earlier
// REMOVE/RENAME for the same path must still delete the auth.
func TestHandleEventDeleteWithinRemoveDebounceWindow(t *testing.T) {
	cases := []struct {
		name  string
		prime func(t *testing.T, w *Watcher, path string, advance func(time.Duration))
	}{
		{
			// Atomic save (temp file + rename over the target, as the token
			// savers do) surfaces on macOS as REMOVE for the target path.
			name: "atomic_save_then_delete",
			prime: func(t *testing.T, w *Watcher, path string, _ func(time.Duration)) {
				tmp := path + ".tmp"
				if errWrite := os.WriteFile(tmp, []byte(`{"type":"demo","v":2}`), 0o600); errWrite != nil {
					t.Fatal(errWrite)
				}
				if errRename := os.Rename(tmp, path); errRename != nil {
					t.Fatal(errRename)
				}
				w.handleEvent(fsnotify.Event{Name: path, Op: fsnotify.Remove})
				if !w.isKnownAuthFile(path) {
					t.Fatal("atomic save must keep the auth loaded")
				}
			},
		},
		{
			name: "delete_recreate_then_delete",
			prime: func(t *testing.T, w *Watcher, path string, advance func(time.Duration)) {
				if errRemove := os.Remove(path); errRemove != nil {
					t.Fatal(errRemove)
				}
				w.handleEvent(fsnotify.Event{Name: path, Op: fsnotify.Remove})
				if w.isKnownAuthFile(path) {
					t.Fatal("first delete must unload the auth")
				}
				advance(200 * time.Millisecond)
				if errWrite := os.WriteFile(path, []byte(`{"type":"demo","v":3}`), 0o600); errWrite != nil {
					t.Fatal(errWrite)
				}
				w.handleEvent(fsnotify.Event{Name: path, Op: fsnotify.Create})
				if !w.isKnownAuthFile(path) {
					t.Fatal("recreate must load the auth again")
				}
			},
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			dir := t.TempDir()
			path := filepath.Join(dir, "token.json")
			clock := time.Unix(1_700_000_000, 0)
			w := &Watcher{
				authDir:   dir,
				config:    &config.Config{AuthDir: dir},
				authQueue: make(chan AuthUpdate, 16),
				nowFunc:   func() time.Time { return clock },
			}
			advance := func(d time.Duration) { clock = clock.Add(d) }
			if errWrite := os.WriteFile(path, []byte(`{"type":"demo","v":1}`), 0o600); errWrite != nil {
				t.Fatal(errWrite)
			}
			w.addOrUpdateClient(path)
			if !w.isKnownAuthFile(path) || len(w.currentAuths) != 1 {
				t.Fatalf("expected one loaded auth, got %d", len(w.currentAuths))
			}

			tc.prime(t, w, path, advance)

			// The real delete arrives well inside authRemoveDebounceWindow.
			advance(400 * time.Millisecond)
			if errRemove := os.Remove(path); errRemove != nil {
				t.Fatal(errRemove)
			}
			w.handleEvent(fsnotify.Event{Name: path, Op: fsnotify.Remove})

			if w.isKnownAuthFile(path) {
				t.Fatal("deleted auth file is still known to the watcher")
			}
			if len(w.currentAuths) != 0 {
				t.Fatalf("deleted auth is still loaded: %d auths", len(w.currentAuths))
			}
			var deletes int
			for _, update := range w.pendingUpdates {
				if update.Action == AuthUpdateActionDelete && update.IsFileRemoval() {
					deletes++
				}
			}
			if deletes != 1 {
				t.Fatalf("expected one pending file-removal delete, got %d (%+v)", deletes, w.pendingUpdates)
			}
		})
	}
}

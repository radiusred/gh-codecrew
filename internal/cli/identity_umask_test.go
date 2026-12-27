//go:build !windows

package cli

import (
	"os"
	"path/filepath"
	"syscall"
	"testing"
	"time"
)

// TestCredentialsWhateverTheUmask: a first set-up, where the config folder
// itself is missing, ends the same under a umask that gives everything away
// and one that takes even the owner's bits. A parent already there keeps its
// mode.
func TestCredentialsWhateverTheUmask(t *testing.T) {
	for _, umask := range []int{0, 0o022, 0o777} {
		home := t.TempDir()
		os.Chmod(home, 0o755)
		config := filepath.Join(home, ".config")
		prev := syscall.Umask(umask)
		key, stub, err := writeCredentials(config, &appCreds{ID: 1, Slug: "s", PEM: "p"}, time.Unix(0, 0))
		syscall.Umask(prev)
		if err != nil {
			t.Fatalf("umask %04o: %v", umask, err)
		}
		for path, want := range map[string]os.FileMode{home: 0o755, config: 0o700, filepath.Dir(key): 0o700, key: 0o600, stub: 0o600} {
			if got := mode(t, path); got != want {
				t.Errorf("umask %04o: %s is %04o, want %04o", umask, path, got, want)
			}
		}
	}
}

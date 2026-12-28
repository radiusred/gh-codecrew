//go:build !windows

package cli

import (
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// TestAnotherUsersCredentialsFolderRefusesFirst: a folder whose mode is
// already 0700 but which is another user's is private to them. Nothing is
// created on GitHub, and the folder is left as it was.
func TestAnotherUsersCredentialsFolderRefusesFirst(t *testing.T) {
	prev := currentUID
	currentUID = func() int { return prev() + 1 }
	t.Cleanup(func() { currentUID = prev })
	for _, was := range []os.FileMode{0o700, 0o755} {
		config := t.TempDir()
		dir := filepath.Join(config, "codecrew")
		if err := os.Mkdir(dir, was); err != nil {
			t.Fatal(err)
		}
		os.Chmod(dir, was)
		deps := identityNewDeps{
			anonOwnerType: func(string) (string, error) { return "User", nil },
			flow:          func([]byte, string, io.Writer) (string, error) { t.Error("reached the browser step"); return "", nil },
			configDir:     func() (string, error) { return config, nil },
		}
		err := identityNewWith(io.Discard, []string{"qa", "--name", "s", "--owner", "o", "--no-route"}, deps)
		if err == nil || !strings.Contains(err.Error(), "belongs to another user") {
			t.Errorf("mode %04o: got %v", was, err)
		}
		if got := mode(t, dir); got != was {
			t.Errorf("mode %04o became %04o", was, got)
		}
	}
}

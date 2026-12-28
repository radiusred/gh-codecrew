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

// TestShutCredentialsFolderIsOpenedToItsUser: a folder already there that not
// even its own user can enter is made 0700, its parent keeps its mode, and
// trying it leaves no file behind.
func TestShutCredentialsFolderIsOpenedToItsUser(t *testing.T) {
	config := t.TempDir()
	os.Chmod(config, 0o755)
	dir := filepath.Join(config, "codecrew")
	if err := os.Mkdir(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	os.Chmod(dir, 0)
	prev := syscall.Umask(0o777)
	narrowed, err := preparePrivateDir(dir)
	syscall.Umask(prev)
	if err != nil || narrowed != 0 {
		t.Fatalf("narrowed %04o, %v", narrowed, err)
	}
	if got := mode(t, dir); got != 0o700 {
		t.Errorf("folder is %04o", got)
	}
	if got := mode(t, config); got != 0o755 {
		t.Errorf("parent is %04o", got)
	}
	if left, err := os.ReadDir(dir); err != nil || len(left) != 0 {
		t.Errorf("left %v, %v", left, err)
	}
}

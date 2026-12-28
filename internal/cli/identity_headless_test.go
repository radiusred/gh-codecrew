package cli

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"html"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/radiusred/gh-codecrew/internal/gh"
	"github.com/radiusred/gh-codecrew/internal/tracker"
)

// freePort is a port nothing held a moment ago.
func freePort(t *testing.T) int {
	t.Helper()
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer l.Close()
	return l.Addr().(*net.TCPAddr).Port
}

// syncBuffer is a buffer one goroutine writes while another reads it.
type syncBuffer struct {
	mu sync.Mutex
	b  bytes.Buffer
}

func (s *syncBuffer) Write(p []byte) (int, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.b.Write(p)
}

func (s *syncBuffer) String() string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.b.String()
}

// noGH fails the test if anything runs gh.
func noGH(t *testing.T) {
	t.Helper()
	prev := gh.Command
	gh.Command = func(name string, args ...string) *exec.Cmd {
		t.Errorf("ran %s %s", name, strings.Join(args, " "))
		return exec.Command("false")
	}
	t.Cleanup(func() { gh.Command = prev })
}

// TestIdentityNewWithoutCredentials runs the whole verb as a machine with no
// GitHub sign-in does: a named port, a named owner, no routing. The test
// plays the browser and GitHub. Nothing may run gh, look up the hub or send
// a credential.
func TestIdentityNewWithoutCredentials(t *testing.T) {
	noGH(t)
	t.Setenv("GH_TOKEN", "must-not-be-sent")
	var mu sync.Mutex
	var calls []string
	api := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		defer mu.Unlock()
		calls = append(calls, r.Method+" "+r.URL.Path)
		if got := r.Header.Get("Authorization"); got != "" {
			t.Errorf("%s carried a credential", r.URL.Path)
		}
		switch r.URL.Path {
		case "/users/myorg":
			fmt.Fprint(w, `{"type":"Organization"}`)
		case "/app-manifests/realcode/conversions":
			w.WriteHeader(http.StatusCreated)
			fmt.Fprint(w, `{"id":42,"slug":"myorg-coder","client_id":"Iv1.x","pem":"PEMDATA"}`)
		default:
			http.NotFound(w, r)
		}
	}))
	defer api.Close()
	prev := tracker.AppAPIBase
	tracker.AppAPIBase = api.URL
	defer func() { tracker.AppAPIBase = prev }()

	dir := t.TempDir()
	deps := liveIdentityNewDeps()
	deps.hub = func() (string, string, error) {
		t.Error("looked up the hub")
		return "", "", fmt.Errorf("no hub")
	}
	deps.configDir = func() (string, error) { return dir, nil }

	port := freePort(t)
	var out syncBuffer
	done := make(chan error, 1)
	go func() {
		done <- identityNewWith(&out, []string{"implementer", "--name", "myorg-coder", "--owner", "myorg", "--no-route", "--port", fmt.Sprint(port)}, deps)
	}()

	base := fmt.Sprintf("http://127.0.0.1:%d", port)
	var page string
	for deadline := time.Now().Add(5 * time.Second); page == ""; {
		if at := regexp.MustCompile(`open (` + base + `/[0-9a-f]{32}) `).FindStringSubmatch(out.String()); at != nil {
			resp, err := http.Get(at[1])
			if err != nil {
				t.Fatal(err)
			}
			b, _ := io.ReadAll(resp.Body)
			resp.Body.Close()
			page = html.UnescapeString(string(b))
			break
		}
		select {
		case err := <-done:
			t.Fatalf("ended before the browser step: %v\n%s", err, out.String())
		case <-time.After(10 * time.Millisecond):
		}
		if time.Now().After(deadline) {
			t.Fatal("no address was printed")
		}
	}
	form := regexp.MustCompile(`action="https://github\.com/organizations/myorg/settings/apps/new\?state=([0-9a-f]{32})"`).FindStringSubmatch(page)
	if form == nil {
		t.Fatalf("form target:\n%s", page)
	}
	var manifest map[string]any
	if err := json.Unmarshal([]byte(regexp.MustCompile(`value="(\{.*\})"`).FindStringSubmatch(page)[1]), &manifest); err != nil {
		t.Fatal(err)
	}
	if manifest["redirect_url"] != base+"/callback" || manifest["url"] != "https://github.com/myorg" {
		t.Errorf("redirect_url %v, url %v", manifest["redirect_url"], manifest["url"])
	}
	resp, err := http.Get(base + "/callback?" + url.Values{"code": {"realcode"}, "state": {form[1]}}.Encode())
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if err := <-done; err != nil {
		t.Fatalf("%v\n%s", err, out.String())
	}
	if got := strings.Join(calls, ", "); got != "GET /users/myorg, POST /app-manifests/realcode/conversions" {
		t.Errorf("calls = %s", got)
	}
	if key, err := os.ReadFile(pemPath(dir, "myorg-coder", time.Now())); err != nil || string(key) != "PEMDATA" {
		t.Errorf("key %q, %v", key, err)
	}
	if s := out.String(); !strings.Contains(s, fmt.Sprintf("ssh -L %d:127.0.0.1:%d", port, port)) || !strings.Contains(s, "roles.implementer.identity: app:myorg-coder") {
		t.Errorf("output:\n%s", s)
	}
}

// TestIdentityNewKeepsCredentialsOtherwise: either flag alone leaves the hub
// look-up and the credentialed calls as they were.
func TestIdentityNewKeepsCredentialsOtherwise(t *testing.T) {
	for _, extra := range [][]string{nil, {"--owner", "other"}, {"--no-route"}} {
		var used []string
		deps := identityNewDeps{
			hub:       func() (string, string, error) { used = append(used, "hub"); return "myorg/hub", "", nil },
			ownerType: func(string) (string, error) { used = append(used, "type"); return "User", nil },
			flow:      func([]byte, string, io.Writer) (string, error) { return "c", nil },
			convert: func(string) (*appCreds, error) {
				used = append(used, "convert")
				return &appCreds{ID: 1, Slug: "s", PEM: "p"}, nil
			},
			anonOwnerType: func(string) (string, error) { t.Errorf("%v: anonymous look-up", extra); return "", nil },
			anonConvert:   func(string) (*appCreds, error) { t.Errorf("%v: anonymous exchange", extra); return nil, nil },
			configDir:     func() (string, error) { return t.TempDir(), nil },
			now:           time.Now,
		}
		if err := identityNewWith(io.Discard, append([]string{"qa", "--name", "s"}, extra...), deps); err != nil {
			t.Fatal(err)
		}
		if got := strings.Join(used, ","); got != "hub,type,convert" {
			t.Errorf("%v used %s", extra, got)
		}
	}
}

// TestIdentityNewPersonalOwnerWithoutCredentials: an owner GitHub calls a User
// gets the personal form, and the homepage is still that owner's page.
func TestIdentityNewPersonalOwnerWithoutCredentials(t *testing.T) {
	noGH(t)
	api := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/users/someone" || r.Header.Get("Authorization") != "" {
			t.Errorf("%s, credential %q", r.URL.Path, r.Header.Get("Authorization"))
		}
		fmt.Fprint(w, `{"type":"User"}`)
	}))
	defer api.Close()
	prev := tracker.AppAPIBase
	tracker.AppAPIBase = api.URL
	defer func() { tracker.AppAPIBase = prev }()

	dir := t.TempDir()
	deps := liveIdentityNewDeps()
	deps.configDir = func() (string, error) { return dir, nil }
	stop := errors.New("stop at the browser step")
	reached := false
	deps.flow = func(manifestJSON []byte, target string, _ io.Writer) (string, error) {
		reached = true
		if target != "https://github.com/settings/apps/new" {
			t.Errorf("target %s", target)
		}
		var m map[string]any
		if err := json.Unmarshal(manifestJSON, &m); err != nil || m["url"] != "https://github.com/someone" {
			t.Errorf("manifest %s, %v", manifestJSON, err)
		}
		return "", stop
	}
	err := identityNewWith(io.Discard, []string{"qa", "--name", "s", "--owner", "someone", "--no-route"}, deps)
	if !reached || !errors.Is(err, stop) {
		t.Errorf("reached the browser step: %v, error %v", reached, err)
	}
}

func TestIdentityNewPortRefusals(t *testing.T) {
	held, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer held.Close()
	taken := fmt.Sprint(held.Addr().(*net.TCPAddr).Port)
	deps := identityNewDeps{
		hub: func() (string, string, error) {
			t.Error("reached the hub look-up")
			return "", "", fmt.Errorf("stop")
		},
		anonOwnerType: func(string) (string, error) { t.Error("reached GitHub"); return "", fmt.Errorf("stop") },
	}
	for port, want := range map[string]string{
		taken:   "port " + taken + " on 127.0.0.1 is already in use",
		"0":     `invalid value "0" for flag -port: not a port`,
		"-1":    `invalid value "-1" for flag -port: not a port`,
		"65536": `invalid value "65536" for flag -port: not a port`,
		// Go's integer flag takes each of these for another number.
		"065536":               `invalid value "065536" for flag -port: not a port`,
		"010000":               `invalid value "010000" for flag -port: not a port`,
		"0x2000":               `invalid value "0x2000" for flag -port: not a port`,
		"8_765":                `invalid value "8_765" for flag -port: not a port`,
		"+8765":                `invalid value "+8765" for flag -port: not a port`,
		"":                     `invalid value "" for flag -port: not a port`,
		"99999999999999999999": `invalid value "99999999999999999999" for flag -port: not a port`,
	} {
		err := identityNewWith(io.Discard, []string{"qa", "--name", "s", "--owner", "o", "--no-route", "--port", port}, deps)
		if err == nil || (!strings.Contains(err.Error(), want) && runtime.GOOS != "windows") {
			t.Errorf("--port %s: %v, want %q", port, err, want)
		}
	}
	// Each one given is checked, not only the last, which is the one used.
	err = identityNewWith(io.Discard, []string{"qa", "--name", "s", "--owner", "o", "--no-route", "--port", "065536", "--port", "8765"}, deps)
	if err == nil || !strings.Contains(err.Error(), `invalid value "065536"`) {
		t.Errorf("a bad --port before a good one: %v", err)
	}
}

func mode(t *testing.T, path string) os.FileMode {
	t.Helper()
	info, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	return info.Mode().Perm()
}

// TestCredentialsArePrivate: a wider folder is narrowed and said so before
// the browser step, and files already there with a wider mode end at 0600.
func TestCredentialsArePrivate(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("no such modes")
	}
	for _, before := range []os.FileMode{0, 0o755, 0o700, 0o770} {
		dir := t.TempDir()
		creds := filepath.Join(dir, "codecrew")
		now := time.Unix(0, 0)
		key, stub := pemPath(dir, "s", now), stubPath(dir, "s")
		if before != 0 {
			os.Mkdir(creds, 0o700)
			for _, f := range []string{key, stub} {
				os.WriteFile(f, []byte("old and longer than what replaces it, by some way"), 0o600)
				os.Chmod(f, 0o644)
			}
			os.Chmod(creds, before)
		}
		// Somebody who opened the old key while they could still holds it.
		var held *os.File
		if before != 0 {
			var err error
			if held, err = os.Open(key); err != nil {
				t.Fatal(err)
			}
			defer held.Close()
		}
		deps := identityNewDeps{
			anonOwnerType: func(string) (string, error) { return "User", nil },
			anonConvert:   func(string) (*appCreds, error) { return &appCreds{ID: 1, Slug: "s", PEM: "p"}, nil },
			flow: func([]byte, string, io.Writer) (string, error) {
				if got := mode(t, creds); got != 0o700 {
					t.Errorf("before %04o: folder is %04o at the browser step", before, got)
				}
				return "c", nil
			},
			configDir: func() (string, error) { return dir, nil },
			now:       func() time.Time { return now },
		}
		var out bytes.Buffer
		if err := identityNewWith(&out, []string{"qa", "--name", "s", "--owner", "o", "--no-route"}, deps); err != nil {
			t.Fatal(err)
		}
		if d, k, s := mode(t, creds), mode(t, key), mode(t, stub); d != 0o700 || k != 0o600 || s != 0o600 {
			t.Errorf("before %04o: folder %04o, key %04o, stub %04o", before, d, k, s)
		}
		if got, _ := os.ReadFile(key); string(got) != "p" {
			t.Errorf("key = %q", got)
		}
		if held != nil {
			if got, _ := io.ReadAll(held); !strings.HasPrefix(string(got), "old and longer") {
				t.Errorf("before %04o: a file opened earlier now reads %q", before, got)
			}
		}
		if left, _ := os.ReadDir(creds); len(left) != 2 {
			t.Errorf("before %04o: %d files left, want the key and the stub", before, len(left))
		}
		said := strings.Contains(out.String(), fmt.Sprintf("was open to other users (mode %04o)", before))
		if want := before&0o077 != 0; said != want {
			t.Errorf("before %04o: narrowing reported %v, want %v:\n%s", before, said, want, out.String())
		}
	}
}

// TestUnfitCredentialsFolderRefusesFirst: nothing is created on GitHub when
// the key would have nowhere private to go.
func TestUnfitCredentialsFolderRefusesFirst(t *testing.T) {
	for _, file := range []string{"config/codecrew", "config"} { // the folder itself, then its parent
		dir := t.TempDir()
		path := filepath.Join(dir, file)
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte("kept"), 0o600); err != nil {
			t.Fatal(err)
		}
		deps := identityNewDeps{
			anonOwnerType: func(string) (string, error) { return "User", nil },
			flow:          func([]byte, string, io.Writer) (string, error) { t.Error("reached the browser step"); return "", nil },
			configDir:     func() (string, error) { return filepath.Join(dir, "config"), nil },
		}
		if err := identityNewWith(io.Discard, []string{"qa", "--name", "s", "--owner", "o", "--no-route"}, deps); err == nil {
			t.Errorf("%s: accepted a folder it cannot use", file)
		}
		if b, err := os.ReadFile(path); err != nil || string(b) != "kept" {
			t.Errorf("%s: now %q, %v", file, b, err)
		}
	}
}

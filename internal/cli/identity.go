package cli

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"html/template"
	"io"
	"io/fs"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"strconv"
	"strings"
	"syscall"
	"time"

	"github.com/radiusred/gh-codecrew/internal/config"
	"github.com/radiusred/gh-codecrew/internal/tracker"
)

// rolePermissions is the minimal per-role permission set, mirroring the
// table in docs/identities.md. Metadata: read is implicit in the manifest
// flow. Workflows is deliberately absent — an implementer that will touch
// .github/workflows/ files gains it in the App's settings afterwards.
// checks: read and actions: read are what `gh pr checks` needs on a
// private repo — the status check rollup and each suite's workflow run;
// without them task finish refuses NO_CHECKS_PERMISSION (#198).
var rolePermissions = map[string]map[string]string{
	"implementer":     {"contents": "write", "issues": "write", "pull_requests": "write", "checks": "read", "actions": "read"},
	"reviewer":        {"contents": "read", "issues": "write", "pull_requests": "write", "checks": "read", "actions": "read"},
	"qa":              {"contents": "read", "issues": "write", "pull_requests": "write", "checks": "read", "actions": "read"},
	"doc-synthesizer": {"contents": "write", "issues": "write", "pull_requests": "write", "checks": "read", "actions": "read"},
	// The coordinator opens issues, comments and labels and nothing else:
	// it never pushes, reviews or merges, so contents and pull requests
	// stay read (#119 finding 16 specified the set; SPEC §7).
	"coordinator": {"contents": "read", "issues": "write", "pull_requests": "read"},
}

// buildManifest assembles the GitHub App manifest for a role. The App is
// named for a crew member, never the role (identities outlive role
// reassignments), so a name equal to the role is refused. A webhook-less
// manifest carries no hook_attributes at all — GitHub requires
// hook_attributes.url whenever the object is present, regardless of
// active (the #73 live-fire finding) — which registers the App with no
// webhook: a crew App acts, it never listens. withWebhook adds the object,
// active, with the protocol-traffic events delivered to webhookURL (the
// platform's receiver).
func buildManifest(role, name, homepage, redirectURL string, withWebhook bool, webhookURL string, events []string, withApproval bool) (map[string]any, error) {
	perms, ok := rolePermissions[role]
	if !ok {
		return nil, fmt.Errorf("unknown role %q — one of implementer, reviewer, qa, doc-synthesizer, coordinator", role)
	}
	if withApproval {
		// The one permission that makes an App's approvals count toward
		// required-review rules (#73, superseding Decision). Reviewer only:
		// approvals gate merges nowhere else, so anywhere else the flag
		// would be privilege without meaning. Never the default — privilege
		// is not acquired by default (the #59 rule, inverted).
		if role != "reviewer" {
			return nil, fmt.Errorf("--with-approval-permission applies only to the reviewer role — approvals gate merges nowhere else")
		}
		granted := map[string]string{}
		for k, v := range perms {
			granted[k] = v
		}
		granted["contents"] = "write"
		perms = granted
	}
	if name == "" {
		return nil, fmt.Errorf("--name is required: Apps are named for crew members (myorg-coder), not roles")
	}
	if name == role {
		return nil, fmt.Errorf("name the App for a crew member, not the role %q — identities outlive role reassignments", role)
	}
	m := map[string]any{
		"name":                name,
		"url":                 homepage,
		"redirect_url":        redirectURL,
		"public":              false,
		"default_permissions": perms,
	}
	if withWebhook {
		if webhookURL == "" {
			return nil, fmt.Errorf("--with-webhook requires --webhook-url (the receiver events are delivered to)")
		}
		subscribed, err := webhookEvents(role, events)
		if err != nil {
			return nil, err
		}
		m["hook_attributes"] = map[string]any{"active": true, "url": webhookURL}
		m["default_events"] = subscribed
	}
	return m, nil
}

// appCreds is what the one-hour conversion exchange returns — the venue's
// own shape, aliased here because it is what half this file passes around.
// client_secret and webhook_secret are printed once and never written to
// disk.
type appCreds = tracker.AppCredentials

// convertManifest exchanges the temporary code GitHub redirects back with
// for the created App's credentials. Stubbed in tests.
var convertManifest = func(code string) (*appCreds, error) {
	return tracker.GitHub{}.AppManifestConversion(code)
}

// setWebhookSecret signs as the App just created and sets its hook secret;
// stubbed in tests.
var setWebhookSecret = func(creds *appCreds, secret string) error {
	jwt, err := signAppJWT([]byte(creds.PEM), fmt.Sprint(creds.ID), time.Now())
	if err != nil {
		return err
	}
	_, err = patchHookConfig(http.DefaultClient, jwt, "the App's settings page", map[string]string{"secret": secret})
	return err
}

// storeAndReport is identity new after the browser flow: persist the key
// and stub, say what was created, and hand the operator the webhook secret
// — GitHub's once, or, with --webhook-secret, the receiver's set under the
// key just stored. The supplied secret is never printed; on a failed set
// the generated one is shown once with the recovery command.
func storeAndReport(w io.Writer, creds *appCreds, configDir, webhookSecret string, withApproval bool, now time.Time) (keyPath, stub string, err error) {
	keyPath, stub, err = writeCredentials(configDir, creds, now)
	if err != nil {
		return "", "", err
	}
	fmt.Fprintf(w, "\ncreated %s (App ID %d, client ID %s)\n", creds.Slug, creds.ID, creds.ClientID)
	if withApproval {
		fmt.Fprintln(w, "contents: write granted — this App's approvals satisfy required-review rules;")
		fmt.Fprintln(w, "its contract forbids editing code: the write grant exists only to make its judgment count")
	}
	fmt.Fprintf(w, "private key: %s\n", keyPath)
	fmt.Fprintf(w, "credential stub: %s (lets identity token mint without any account lookup)\n", stub)
	if creds.WebhookSecret != "" {
		if webhookSecret != "" {
			if err := setWebhookSecret(creds, webhookSecret); err != nil {
				fmt.Fprintf(w, "webhook secret: GitHub generated one, but setting yours failed (%v) — set it with: gh codecrew identity webhook %s --secret <yours>\n", err, creds.Slug)
				fmt.Fprintf(w, "webhook secret GitHub generated (shown once, not stored): %s\n", creds.WebhookSecret)
			} else {
				fmt.Fprintln(w, "webhook secret set to the one you supplied (not stored, not printed)")
			}
		} else {
			fmt.Fprintf(w, "webhook secret (shown once, not stored): %s — or set the receiver's: gh codecrew identity webhook %s --secret <theirs>\n", creds.WebhookSecret, creds.Slug)
		}
	}
	return keyPath, stub, nil
}

// pemPath is the storage convention from docs/identities.md:
// ~/.config/codecrew/<slug>.<date>.private-key.pem.
func pemPath(configDir, slug string, now time.Time) string {
	return filepath.Join(configDir, "codecrew", fmt.Sprintf("%s.%s.private-key.pem", slug, now.Format("2006-01-02")))
}

// stubPath is the credential stub beside the key: the non-secret half of
// the credential set (App ID, client ID), persisted at minting so
// identity token can mint installation tokens with the App's own JWT and
// no user-credential API lookup (finding 11 on #73).
func stubPath(configDir, slug string) string {
	return filepath.Join(configDir, "codecrew", slug+".json")
}

// preparePrivateDir makes dir a folder only its user can enter, whatever the
// umask, creating it if it is absent. narrowed is the mode a folder that was
// already there had, when that let anyone else in; it is 0 otherwise. A
// folder that is another user's, that stays open to others because its
// filesystem keeps no modes, or that takes no new file is an error. Windows
// has no such modes: the folder is made and only tried.
func preparePrivateDir(dir string) (narrowed os.FileMode, err error) {
	before, statErr := os.Stat(dir)
	if err := makeDirPrivately(dir); err != nil {
		return 0, err
	}
	if runtime.GOOS == "windows" {
		return 0, tryFolder(dir)
	}
	made, err := os.Stat(dir)
	if err != nil {
		return 0, err
	}
	if err := ownedByCaller(dir, made); err != nil {
		return 0, err
	}
	if statErr == nil && before.Mode().Perm()&0o077 != 0 {
		narrowed = before.Mode().Perm()
	}
	if statErr != nil || before.Mode().Perm() != 0o700 {
		if err := os.Chmod(dir, 0o700); err != nil {
			return 0, fmt.Errorf("the credentials folder cannot be made private to you: %w", err)
		}
	}
	after, err := os.Stat(dir)
	if err != nil {
		return 0, err
	}
	if mode := after.Mode().Perm(); mode != 0o700 {
		return 0, fmt.Errorf("the credentials folder %s cannot be made private to you: its mode stays %04o", dir, mode)
	}
	return narrowed, tryFolder(dir)
}

// tryFolder makes a file in dir and removes it, since a mode does not say
// that a file can be made: the filesystem may be read-only, or full.
func tryFolder(dir string) error {
	f, err := os.CreateTemp(dir, ".try.*")
	if err != nil {
		return fmt.Errorf("the credentials folder takes no new file: %w", err)
	}
	f.Close()
	return os.Remove(f.Name())
}

// makeDirPrivately creates dir and whichever of its parents are missing,
// each 0700. The mode is set as each is made, not left to the umask: one
// that takes the owner's own bits away would stop the next from being
// created. A folder that was already there is not touched.
func makeDirPrivately(dir string) error {
	if info, err := os.Stat(dir); err == nil && !info.IsDir() {
		return fmt.Errorf("%s is there already and is not a folder", dir)
	} else if !errors.Is(err, fs.ErrNotExist) {
		return err
	}
	if parent := filepath.Dir(dir); parent != dir {
		if err := makeDirPrivately(parent); err != nil {
			return err
		}
	}
	if err := os.Mkdir(dir, 0o700); err != nil {
		if errors.Is(err, fs.ErrExist) {
			return nil // made by someone else meanwhile; the caller checks its mode
		}
		return err
	}
	return os.Chmod(dir, 0o700)
}

// writePrivate puts data at path in a new file only its user can read. An
// existing file is replaced, never rewritten: whoever opened it while its
// mode was wider keeps the old content and sees none of the new.
func writePrivate(path string, data []byte) error {
	f, err := os.CreateTemp(filepath.Dir(path), "."+filepath.Base(path)+".*")
	if err != nil {
		return err
	}
	defer os.Remove(f.Name()) // gone already once the rename has happened
	_, err = f.Write(data)
	if closeErr := f.Close(); err == nil {
		err = closeErr
	}
	if err == nil {
		err = os.Chmod(f.Name(), 0o600)
	}
	if err != nil {
		return err
	}
	return os.Rename(f.Name(), path)
}

// writeCredentials stores what the conversion returned and must persist:
// the private key and the credential stub, both 0600 in a 0700 folder.
// Secrets other than the key are never written.
func writeCredentials(configDir string, creds *appCreds, now time.Time) (key, stub string, err error) {
	key = pemPath(configDir, creds.Slug, now)
	if _, err := preparePrivateDir(filepath.Dir(key)); err != nil {
		return "", "", err
	}
	if err := writePrivate(key, []byte(creds.PEM)); err != nil {
		return "", "", err
	}
	stub = stubPath(configDir, creds.Slug)
	data, err := json.MarshalIndent(map[string]any{
		"slug": creds.Slug, "app_id": creds.ID, "client_id": creds.ClientID,
	}, "", "  ")
	if err != nil {
		return "", "", err
	}
	if err := writePrivate(stub, append(data, '\n')); err != nil {
		return "", "", err
	}
	return key, stub, nil
}

// formPage serves the auto-submitting manifest form. The manifest flow is a
// form POST, not a link, so the "one-click URL" the verb prints is this
// loopback page; the button is the JavaScript-less fallback.
var formPage = template.Must(template.New("form").Parse(`<!DOCTYPE html>
<html><body onload="document.forms[0].submit()">
<form action="{{.Target}}" method="post">
<input type="hidden" name="manifest" value="{{.Manifest}}">
<noscript><button type="submit">Create the GitHub App</button></noscript>
</form>
</body></html>
`))

// serveFlow runs the loopback half of the manifest flow on l: serves the
// form at /<launch>, receives GitHub's redirect at /callback, and returns the
// temporary code. Blocks until the callback arrives or timeout passes.
//
// The port can be one a caller names, and every user of the machine and every
// page the operator has open can reach it, so two random values guard it.
// launch is in the address the operator is given, and the form is served
// nowhere else; state is in the form, GitHub returns it, and a callback
// without it is refused. Either alone would let somebody hand this run a code
// for an App that is not the operator's. A request that names another host is
// refused as well, which is what a page that has pointed its own name at
// 127.0.0.1 sends.
func serveFlow(l net.Listener, manifestJSON []byte, target, launch, state string, timeout time.Duration) (string, error) {
	target += "?state=" + state
	codes := make(chan string, 1)
	mux := http.NewServeMux()
	mux.HandleFunc("/", func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/"+launch {
			http.Error(w, "open the whole address identity new printed", http.StatusNotFound)
			return
		}
		// The address carries launch: only its origin may go on to GitHub.
		w.Header().Set("Referrer-Policy", "strict-origin")
		w.Header().Set("Cache-Control", "no-store")
		formPage.Execute(w, struct{ Target, Manifest string }{target, string(manifestJSON)})
	})
	mux.HandleFunc("/callback", func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Query().Get("state") != state {
			http.Error(w, "not the answer to this run's request", http.StatusBadRequest)
			return
		}
		code := r.URL.Query().Get("code")
		if code == "" {
			http.Error(w, "missing code", http.StatusBadRequest)
			return
		}
		fmt.Fprintln(w, "App created — return to the terminal.")
		select {
		case codes <- code:
		default:
		}
	})
	srv := &http.Server{Handler: http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Host != l.Addr().String() {
			http.Error(w, "open the address identity new printed, as it was printed", http.StatusForbidden)
			return
		}
		mux.ServeHTTP(w, r)
	})}
	defer func() {
		// Let the browser have its answer before the listener goes: closing
		// at once can cut off the page that says to return to the terminal.
		ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
		defer cancel()
		if srv.Shutdown(ctx) != nil {
			srv.Close()
		}
	}()
	go srv.Serve(l)
	select {
	case code := <-codes:
		return code, nil
	case <-time.After(timeout):
		return "", fmt.Errorf("timed out waiting for the browser flow (the manifest code is valid for one hour — rerun when ready)")
	}
}

// routeRole rewrites role's identity to the App slug in the
// .codecrew/config.yml at path, in the typed `app:<slug>` form the grammar
// requires (SPEC §5), by line surgery so the file's comments and layout
// survive. Both table
// shapes are handled: the scaffold's inline `role: { identity: ~ }` and a
// nested `identity:` line under the role key (whose trailing comment, if
// any, is dropped — it described the old routing). The result must
// re-parse with the role routed to the App, or nothing is written.
func routeRole(path, role, slug string) error {
	routed := config.Identity{Kind: config.KindApp, Value: slug}.String()
	data, err := os.ReadFile(path)
	if err != nil {
		return err
	}
	lines := strings.Split(string(data), "\n")
	inRoles, done := false, false
	roleIndent := -1
	for i, line := range lines {
		trimmed := strings.TrimSpace(line)
		indent := len(line) - len(strings.TrimLeft(line, " "))
		switch {
		case !inRoles:
			if trimmed == "roles:" {
				inRoles = true
			}
		case roleIndent == -1:
			if trimmed == "" || strings.HasPrefix(trimmed, "#") {
				continue
			}
			if indent == 0 {
				return fmt.Errorf("role %q not found in the routing table", role)
			}
			if strings.HasPrefix(trimmed, role+":") {
				rest := strings.TrimSpace(strings.TrimPrefix(trimmed, role+":"))
				if strings.HasPrefix(rest, "{") {
					// Inline shape: rewrite the identity value in the braces.
					re := regexp.MustCompile(`(identity:\s*)[^,}]*`)
					if !re.MatchString(rest) {
						return fmt.Errorf("no identity key on the %s role's line", role)
					}
					lines[i] = line[:indent] + role + ": " + re.ReplaceAllString(rest, "${1}"+routed)
					done = true
				} else {
					roleIndent = indent // nested shape: identity on a deeper line
				}
			}
		default: // scanning inside the role's nested block
			if trimmed == "" || strings.HasPrefix(trimmed, "#") {
				continue
			}
			if indent <= roleIndent {
				return fmt.Errorf("no identity key under the %s role", role)
			}
			if strings.HasPrefix(trimmed, "identity:") {
				lines[i] = line[:indent] + "identity: " + routed
				done = true
			}
		}
		if done {
			break
		}
	}
	if !done {
		return fmt.Errorf("role %q not found in the routing table", role)
	}
	out := strings.Join(lines, "\n")
	cfg, err := config.Parse([]byte(out))
	if err != nil {
		return fmt.Errorf("routing edit produced unparseable YAML: %w", err)
	}
	if got := cfg.Roles[role].Identity; got.Kind != config.KindApp || got.Value != slug {
		return fmt.Errorf("routing edit did not take")
	}
	return os.WriteFile(path, []byte(out), 0o644)
}

// identityNew mints a role's App identity via the manifest flow: the path
// decided at the #68 gate. It builds the manifest, hands the operator a
// one-click loopback URL, exchanges the redirect code, stores the private
// key under the docs/identities.md convention, and prints what remains
// manual: installing the App (per-account — installations do not cross
// account boundaries) and routing the role.
// identityNewDeps are the flow's external pieces, so the wiring from flags
// to conversion to the stored key and the receiver's secret is testable
// without a browser: the hub and owner lookup, the manifest flow, the
// conversion, and where credentials are stored.
type identityNewDeps struct {
	hub       func() (hub, dir string, err error)
	ownerType func(owner string) (string, error)
	flow      func(manifestJSON []byte, target string, w io.Writer) (code string, err error)
	convert   func(code string) (*appCreds, error)
	// The same two calls without credentials, for a machine that has none.
	anonOwnerType func(owner string) (string, error)
	anonConvert   func(code string) (*appCreds, error)
	configDir     func() (string, error)
	now           func() time.Time
}

func liveIdentityNewDeps() identityNewDeps {
	return identityNewDeps{
		hub: func() (string, string, error) {
			c, err := load()
			if err != nil {
				return "", "", err
			}
			dir := ""
			if c.current == c.hub {
				dir = c.cfg.Dir // routing is written only in the hub itself
			}
			return c.hub, dir, nil
		},
		ownerType: func(owner string) (string, error) {
			return tracker.GitHub{}.AccountType(owner)
		},
		flow:          nil, // the live loopback flow; a test supplies one
		convert:       func(code string) (*appCreds, error) { return convertManifest(code) },
		anonOwnerType: tracker.AnonymousGitHub{}.AccountType,
		anonConvert:   tracker.AnonymousGitHub{}.AppManifestConversion,
		configDir:     os.UserConfigDir,
		now:           time.Now,
	}
}

// listenLoopback opens the page's listener on 127.0.0.1 alone: on port, or
// on a random one when port is 0.
func listenLoopback(port int) (net.Listener, error) {
	l, err := net.Listen("tcp", fmt.Sprintf("127.0.0.1:%d", port))
	if port != 0 && errors.Is(err, syscall.EADDRINUSE) {
		return nil, fmt.Errorf("port %d on 127.0.0.1 is already in use — stop what holds it or name another with --port", port)
	}
	if port != 0 && err != nil {
		return nil, fmt.Errorf("cannot listen on --port %d: %w", port, err)
	}
	return l, err
}

func identityNew(w io.Writer, args []string) error {
	return identityNewWith(w, args, liveIdentityNewDeps())
}

func identityNewWith(w io.Writer, args []string, deps identityNewDeps) error {
	fs := flag.NewFlagSet("identity new", flag.ContinueOnError)
	role, args := splitLeadingRef(args)
	name := fs.String("name", "", "App name — a crew member (myorg-coder), not a role (required)")
	owner := fs.String("owner", "", "account to own the App (default: the hub's owner)")
	noRoute := fs.Bool("no-route", false, "print the routing step instead of writing it into the hub's "+config.Pointer)
	withWebhook := fs.Bool("with-webhook", false, "subscribe the App to protocol-traffic events (platform users)")
	webhookURL := fs.String("webhook-url", "", "receiver for --with-webhook deliveries")
	withApproval := fs.Bool("with-approval-permission", false, "reviewer only: grant contents: write so the App's approvals satisfy required-review rules")
	eventsFlag := fs.String("events", "", "with --with-webhook: comma-separated events to subscribe (default pull_request,pull_request_review; issues for gates)")
	webhookSecret := fs.String("webhook-secret", "", "with --with-webhook: set the hook secret to the receiver's right after creation")
	portFlag := fs.String("port", "", "port on 127.0.0.1 the local page listens on (default: a random one)")
	if err := fs.Parse(args); err != nil {
		return err
	}
	portGiven := false
	fs.Visit(func(f *flag.Flag) { portGiven = portGiven || f.Name == "port" })
	port := 0
	if portGiven {
		// Not a flag.Int, which reads 010000 as octal: the port opened has to
		// be the one that was typed.
		n, err := strconv.Atoi(*portFlag)
		if err != nil || strconv.Itoa(n) != *portFlag || n < 1 || n > 65535 {
			return fmt.Errorf("--port %s is not a port: name one from 1 to 65535, in plain digits", *portFlag)
		}
		port = n
	}
	if role == "" && fs.NArg() == 1 {
		role = fs.Arg(0)
	}
	if role == "" || fs.NArg() > 1 {
		return fmt.Errorf("usage: gh codecrew identity new <role> --name <app-name>")
	}
	// Validate the manifest inputs before any repo or API work, so bad
	// invocations refuse instantly; the real manifest (with the loopback
	// redirect) is rebuilt once the listener's address is known.
	var events []string
	if *eventsFlag != "" {
		events = strings.Split(*eventsFlag, ",")
	}
	if _, err := buildManifest(role, *name, "", "", *withWebhook, *webhookURL, events, *withApproval); err != nil {
		return err
	}
	if *webhookSecret != "" && !*withWebhook {
		return fmt.Errorf("--webhook-secret applies with --with-webhook")
	}

	// Before anything is asked of GitHub: a port that is taken is the
	// caller's to fix first.
	var l net.Listener
	if deps.flow == nil {
		var err error
		if l, err = listenLoopback(port); err != nil {
			return err
		}
		defer l.Close()
	}

	// With the owner named and no routing asked for, the hub has nothing to
	// add, and the calls that remain need no credentials: this is the form
	// that works on a machine with no GitHub sign-in yet (#485).
	var hubDir, homepage string
	ownerTypeOf, convert := deps.ownerType, deps.convert
	if *owner != "" && *noRoute {
		homepage = tracker.AccountURL(*owner)
		ownerTypeOf, convert = deps.anonOwnerType, deps.anonConvert
	} else {
		hub, dir, err := deps.hub()
		if err != nil {
			return err
		}
		if *owner == "" {
			*owner, _, _ = strings.Cut(hub, "/")
		}
		hubDir, homepage = dir, tracker.RepoURL(hub)
	}
	ownerType, err := ownerTypeOf(*owner)
	if err != nil {
		return err
	}

	// Before the browser step too: the code GitHub answers with is good for
	// one exchange, so a folder found unfit after it would cost the key.
	configDir, err := deps.configDir()
	if err != nil {
		return err
	}
	credsDir := filepath.Join(configDir, "codecrew")
	narrowed, err := preparePrivateDir(credsDir)
	if err != nil {
		return err
	}
	if narrowed != 0 {
		fmt.Fprintf(w, "%s was open to other users (mode %04o) — it is now 0700, yours alone\n", credsDir, narrowed)
	}

	callback := "http://127.0.0.1/callback" // a test's flow has no live address
	if l != nil {
		callback = fmt.Sprintf("http://%s/callback", l.Addr())
	}
	manifest, err := buildManifest(role, *name, homepage, callback, *withWebhook, *webhookURL, events, *withApproval)
	if err != nil {
		return err
	}
	manifestJSON, err := json.Marshal(manifest)
	if err != nil {
		return err
	}
	target := tracker.AppManifestURL(*owner, ownerType)
	var code string
	if deps.flow != nil {
		code, err = deps.flow(manifestJSON, target, w)
	} else {
		if portGiven {
			fmt.Fprintf(w, "browser on another machine? forward the port from there first: ssh -L %d:127.0.0.1:%d <this machine>\n", port, port)
		}
		secrets := make([]byte, 32)
		if _, err := rand.Read(secrets); err != nil {
			return err
		}
		launch, state := hex.EncodeToString(secrets[:16]), hex.EncodeToString(secrets[16:])
		fmt.Fprintf(w, "open http://%s/%s — it submits the manifest for %q to %s and GitHub asks you to confirm\n", l.Addr(), launch, *name, *owner)
		fmt.Fprintln(w, "waiting for the browser flow…")
		code, err = serveFlow(l, manifestJSON, target, launch, state, time.Hour)
	}
	if err != nil {
		return err
	}
	creds, err := convert(code)
	if err != nil {
		return err
	}
	// The receiver's secret, when given, is set under the key just stored.
	// Repository events reach an App only through an installation, and
	// this App has none until the operator installs it (step 1 below), so
	// the only delivery that can precede this PATCH is the creation ping,
	// signed with GitHub's generated secret — rejected by the receiver,
	// harmlessly: a ping fires nothing (#157, #164 finding 60).
	if _, _, err := storeAndReport(w, creds, configDir, *webhookSecret, *withApproval, deps.now()); err != nil {
		return err
	}
	fmt.Fprintf(w, "\nnext:\n")
	fmt.Fprintf(w, "  1. install it: %s\n", tracker.AppInstallURL(creds.Slug))
	fmt.Fprintln(w, "     (installations are per-account — repeat for any other account it must reach)")
	routed := false
	if !*noRoute && hubDir != "" {
		routed = routeRole(filepath.Join(hubDir, filepath.FromSlash(config.Pointer)), role, creds.Slug) == nil
	}
	typed := config.Identity{Kind: config.KindApp, Value: creds.Slug}
	if routed {
		fmt.Fprintf(w, "  2. routed %s → %s in %s — commit it via your next PR (--no-route to skip)\n", role, typed, config.Pointer)
	} else {
		fmt.Fprintf(w, "  2. route the role in the hub's %s: roles.%s.identity: %s\n", config.Pointer, role, typed)
	}
	fmt.Fprintf(w, "  3. optional: give it the crew logo under Display information: %s\n", tracker.AppSettingsURL(*owner, ownerType, creds.Slug))
	return nil
}

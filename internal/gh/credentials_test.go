package gh

import (
	"errors"
	"testing"
)

// A 401 is unreachable like a dead network is, and unlike it no later read
// gets past it: the wait in task finish tells the two apart by this.
func TestBadCredentials(t *testing.T) {
	for msg, want := range map[string]bool{
		"gh pr: HTTP 401: Bad credentials (https://api.github.com/graphql)": true,
		"gh api: gh: Bad credentials (HTTP 401)":                            true,
		"gh pr: dial tcp 127.0.0.1:443: connect: connection refused":        false,
		"gh pr: error connecting to api.github.com":                         false,
		"gh api: gh: Not Found (HTTP 404)":                                  false,
	} {
		if got := BadCredentials(errors.New(msg)); got != want {
			t.Errorf("BadCredentials(%q) = %v, want %v", msg, got, want)
		}
	}
	if BadCredentials(nil) {
		t.Error("nil is no refusal")
	}
}

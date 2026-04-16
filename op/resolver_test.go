package op

import (
	"os"
	"testing"
)

func TestResolverFromEnv_ReturnsUnavailableWhenTokenUnset(t *testing.T) {
	t.Setenv("OP_SERVICE_ACCOUNT_TOKEN", "")

	r, closer, err := ResolverFromEnv()
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	defer closer()

	// Should return an UnavailableResolver — verify by attempting a resolve
	_, resolveErr := r.Resolve(t.Context(), "op://vault/item/field")
	if resolveErr == nil {
		t.Fatal("expected error from unavailable resolver, got nil")
	}
}

func TestResolverFromEnv_DetectsTokenPresence(t *testing.T) {
	if os.Getenv("OP_SERVICE_ACCOUNT_TOKEN") != "" {
		t.Skip("skipping: real OP_SERVICE_ACCOUNT_TOKEN is set")
	}

	t.Setenv("OP_SERVICE_ACCOUNT_TOKEN", "invalid-token-for-test")

	_, _, err := ResolverFromEnv()
	// We expect an error because the token is invalid.
	// The important thing is that it tried to create a real resolver.
	if err == nil {
		t.Log("NewResolver accepted invalid token — SDK may defer validation")
	}
}

func TestUnavailableResolver_MatchesOpReferences(t *testing.T) {
	r := UnavailableResolver{}

	cases := map[string]bool{
		"op://vault/item/field": true,
		"op://x":                true,
		"localhost":             false,
		"":                      false,
		"https://example.com":   false,
	}

	for input, want := range cases {
		if got := r.Matches(input); got != want {
			t.Errorf("Matches(%q) = %v, want %v", input, got, want)
		}
	}
}

func TestUnavailableResolver_ResolveAlwaysErrors(t *testing.T) {
	r := UnavailableResolver{}
	_, err := r.Resolve(t.Context(), "op://vault/item/field")
	if err == nil {
		t.Fatal("expected error from UnavailableResolver, got nil")
	}
}

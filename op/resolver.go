// Package op provides a 1Password-backed SecretResolver for strata.
//
// Import this package only if you use 1Password for secrets. If you use a
// different backend, implement strata.SecretResolver directly and skip this
// dependency.
package op

import (
	"context"
	"fmt"
	"os"
	"strings"

	"github.com/1password/onepassword-sdk-go"
	"github.com/sam-atkins/strata"
)

// RefPrefix is the URI scheme that identifies a 1Password secret reference.
const RefPrefix = "op://"

type resolver struct {
	client *onepassword.Client
}

// NewResolver creates a SecretResolver backed by the 1Password SDK,
// authenticated with the given service account token.
func NewResolver(ctx context.Context, token string) (strata.SecretResolver, func(), error) {
	client, err := onepassword.NewClient(
		ctx,
		onepassword.WithServiceAccountToken(token),
		onepassword.WithIntegrationInfo("strata", "0.1.0"),
	)
	if err != nil {
		return nil, nil, fmt.Errorf("creating 1password client: %w", err)
	}

	return &resolver{client: client}, func() { /* SDK doesn't expose Close yet */ }, nil
}

func (r *resolver) Matches(s string) bool {
	return strings.HasPrefix(s, RefPrefix)
}

func (r *resolver) Resolve(ctx context.Context, ref string) (string, error) {
	secret, err := r.client.Secrets().Resolve(ctx, ref)
	if err != nil {
		return "", fmt.Errorf("resolving secret %q: %w", ref, err)
	}

	return secret, nil
}

// UnavailableResolver stands in when no 1Password credentials are present.
// It still recognizes op:// references via Matches, but Resolve always errors.
// Configs without any op:// references load fine; configs with them fail loudly
// rather than silently leaving the literal "op://..." string in place.
type UnavailableResolver struct{}

func (UnavailableResolver) Matches(s string) bool {
	return strings.HasPrefix(s, RefPrefix)
}

func (UnavailableResolver) Resolve(_ context.Context, ref string) (string, error) {
	return "", fmt.Errorf("1password resolver unavailable (OP_SERVICE_ACCOUNT_TOKEN not set), cannot resolve %q", ref)
}

// ResolverFromEnv builds a SecretResolver from the OP_SERVICE_ACCOUNT_TOKEN
// environment variable. If the variable is unset or empty, it returns an
// UnavailableResolver that errors only when an op:// reference is actually
// encountered — allowing configs without secrets to load without 1Password.
func ResolverFromEnv() (strata.SecretResolver, func(), error) {
	token := os.Getenv("OP_SERVICE_ACCOUNT_TOKEN")
	if token == "" {
		return UnavailableResolver{}, func() {}, nil
	}

	return NewResolver(context.Background(), token)
}

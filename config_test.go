package strata

import (
	"context"
	"errors"
	"strings"
	"testing"
)

// stubResolver returns preconfigured secrets or errors for given references.
// Matches op:// prefixed strings, mirroring the real op resolver.
type stubResolver struct {
	secrets map[string]string
	err     error
}

func (s *stubResolver) Matches(ref string) bool {
	return strings.HasPrefix(ref, "op://")
}

func (s *stubResolver) Resolve(_ context.Context, ref string) (string, error) {
	if s.err != nil {
		return "", s.err
	}
	if v, ok := s.secrets[ref]; ok {
		return v, nil
	}
	return "", errors.New("unknown ref: " + ref)
}

func noopResolver() *stubResolver {
	return &stubResolver{secrets: map[string]string{}}
}

func TestLoadFromBytes_ParsesTOMLAndResolvesSecrets(t *testing.T) {
	type DB struct {
		URL string `toml:"url"`
	}
	type Config struct {
		Host     string `toml:"host"`
		Database DB     `toml:"database"`
	}

	tomlData := []byte(`
host = "localhost"

[database]
url = "op://vault/db/url"
`)

	r := &stubResolver{secrets: map[string]string{
		"op://vault/db/url": "postgres://prod:5432",
	}}

	cfg, err := LoadFromBytes[Config](context.Background(), tomlData, r)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	if cfg.Host != "localhost" {
		t.Errorf("expected Host=localhost, got %q", cfg.Host)
	}
	if cfg.Database.URL != "postgres://prod:5432" {
		t.Errorf("expected resolved URL, got %q", cfg.Database.URL)
	}
}

func TestLoadFromBytes_ReturnsErrorForInvalidTOML(t *testing.T) {
	type Config struct {
		Host string `toml:"host"`
	}

	_, err := LoadFromBytes[Config](context.Background(), []byte(`[invalid`), noopResolver())
	if err == nil {
		t.Fatal("expected error for invalid TOML, got nil")
	}
}

func TestLoadFromBytes_ReturnsErrorWhenResolutionFails(t *testing.T) {
	type Config struct {
		Secret string `toml:"secret"`
	}

	tomlData := []byte(`secret = "op://vault/item/field"`)
	r := &stubResolver{err: errors.New("1password unavailable")}

	_, err := LoadFromBytes[Config](context.Background(), tomlData, r)
	if err == nil {
		t.Fatal("expected error, got nil")
	}
}

func TestLoadFromBytes_NoSecretsToResolve(t *testing.T) {
	type Config struct {
		Host string `toml:"host"`
		Port int    `toml:"port"`
	}

	tomlData := []byte(`
host = "localhost"
port = 8080
`)

	cfg, err := LoadFromBytes[Config](context.Background(), tomlData, noopResolver())
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	if cfg.Host != "localhost" {
		t.Errorf("expected Host=localhost, got %q", cfg.Host)
	}
	if cfg.Port != 8080 {
		t.Errorf("expected Port=8080, got %d", cfg.Port)
	}
}

func TestLoad_ReturnsErrorForMissingFile(t *testing.T) {
	_, err := Load[struct{}](context.Background(), "nonexistent.toml", noopResolver())
	if err == nil {
		t.Fatal("expected error for missing file, got nil")
	}
}

func TestResolveSecrets_ReplacesOpReferences(t *testing.T) {
	type Config struct {
		Host     string
		Password string
	}

	cfg := Config{
		Host:     "localhost",
		Password: "op://vault/item/field",
	}

	r := &stubResolver{secrets: map[string]string{
		"op://vault/item/field": "s3cret",
	}}

	if err := resolveSecrets(context.Background(), r, &cfg); err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	if cfg.Password != "s3cret" {
		t.Errorf("expected Password to be resolved, got %q", cfg.Password)
	}
}

func TestResolveSecrets_LeavesPlainStringsUntouched(t *testing.T) {
	type Config struct {
		Host string
		Port string
	}

	cfg := Config{Host: "localhost", Port: "5432"}

	if err := resolveSecrets(context.Background(), noopResolver(), &cfg); err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	if cfg.Host != "localhost" || cfg.Port != "5432" {
		t.Errorf("plain strings were modified: Host=%q Port=%q", cfg.Host, cfg.Port)
	}
}

func TestResolveSecrets_ResolvesNestedStructs(t *testing.T) {
	type DB struct {
		URL string
	}
	type Config struct {
		Database DB
	}

	cfg := Config{Database: DB{URL: "op://vault/db/url"}}
	r := &stubResolver{secrets: map[string]string{
		"op://vault/db/url": "postgres://prod:5432",
	}}

	if err := resolveSecrets(context.Background(), r, &cfg); err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	if cfg.Database.URL != "postgres://prod:5432" {
		t.Errorf("nested field not resolved, got %q", cfg.Database.URL)
	}
}

func TestResolveSecrets_ResolvesSliceElements(t *testing.T) {
	type Endpoint struct {
		Token string
	}
	type Config struct {
		Endpoints []Endpoint
	}

	cfg := Config{Endpoints: []Endpoint{
		{Token: "op://vault/svc1/token"},
		{Token: "plain-token"},
		{Token: "op://vault/svc2/token"},
	}}
	r := &stubResolver{secrets: map[string]string{
		"op://vault/svc1/token": "resolved1",
		"op://vault/svc2/token": "resolved2",
	}}

	if err := resolveSecrets(context.Background(), r, &cfg); err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	if cfg.Endpoints[0].Token != "resolved1" {
		t.Errorf("slice[0] not resolved, got %q", cfg.Endpoints[0].Token)
	}
	if cfg.Endpoints[1].Token != "plain-token" {
		t.Errorf("slice[1] was modified, got %q", cfg.Endpoints[1].Token)
	}
	if cfg.Endpoints[2].Token != "resolved2" {
		t.Errorf("slice[2] not resolved, got %q", cfg.Endpoints[2].Token)
	}
}

func TestResolveSecrets_ReturnsErrorWhenResolveFails(t *testing.T) {
	type Config struct {
		Secret string
	}

	cfg := Config{Secret: "op://vault/missing/field"}
	r := &stubResolver{err: errors.New("service unavailable")}

	err := resolveSecrets(context.Background(), r, &cfg)
	if err == nil {
		t.Fatal("expected error, got nil")
	}
}

func TestResolveSecrets_SkipsNilPointerFields(t *testing.T) {
	type Inner struct {
		Secret string
	}
	type Config struct {
		Optional *Inner
		Name     string
	}

	cfg := Config{Optional: nil, Name: "hello"}

	if err := resolveSecrets(context.Background(), noopResolver(), &cfg); err != nil {
		t.Fatalf("unexpected error on nil pointer: %v", err)
	}

	if cfg.Name != "hello" {
		t.Errorf("Name was modified, got %q", cfg.Name)
	}
}

func TestResolveSecrets_ResolvesPointerFields(t *testing.T) {
	type Inner struct {
		Secret string
	}
	type Config struct {
		Optional *Inner
	}

	inner := &Inner{Secret: "op://vault/item/key"}
	cfg := Config{Optional: inner}
	r := &stubResolver{secrets: map[string]string{
		"op://vault/item/key": "resolved-ptr",
	}}

	if err := resolveSecrets(context.Background(), r, &cfg); err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	if cfg.Optional.Secret != "resolved-ptr" {
		t.Errorf("pointer field not resolved, got %q", cfg.Optional.Secret)
	}
}

func TestResolveSecrets_SkipsUnexportedFields(t *testing.T) {
	type Config struct {
		Public  string
		private string //nolint:unused
	}

	cfg := Config{Public: "op://vault/item/pub"}
	r := &stubResolver{secrets: map[string]string{
		"op://vault/item/pub": "resolved",
	}}

	if err := resolveSecrets(context.Background(), r, &cfg); err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	if cfg.Public != "resolved" {
		t.Errorf("Public not resolved, got %q", cfg.Public)
	}
}

// recordingResolver records every Matches/Resolve call to verify that the
// walker only calls Resolve for strings where Matches returned true.
type recordingResolver struct {
	matchPrefix   string
	matchedCalls  []string
	resolvedCalls []string
}

func (r *recordingResolver) Matches(s string) bool {
	r.matchedCalls = append(r.matchedCalls, s)
	return strings.HasPrefix(s, r.matchPrefix)
}

func (r *recordingResolver) Resolve(_ context.Context, ref string) (string, error) {
	r.resolvedCalls = append(r.resolvedCalls, ref)
	return "resolved-" + ref, nil
}

func TestResolveSecrets_OnlyResolvesStringsThatMatch(t *testing.T) {
	type Config struct {
		Plain  string
		Secret string
		Other  string
	}

	cfg := Config{
		Plain:  "localhost",
		Secret: "custom://vault/key",
		Other:  "unrelated",
	}

	r := &recordingResolver{matchPrefix: "custom://"}

	if err := resolveSecrets(context.Background(), r, &cfg); err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	if len(r.resolvedCalls) != 1 || r.resolvedCalls[0] != "custom://vault/key" {
		t.Errorf("expected Resolve called once for custom://vault/key, got %v", r.resolvedCalls)
	}
	if cfg.Secret != "resolved-custom://vault/key" {
		t.Errorf("expected matching field to be resolved, got %q", cfg.Secret)
	}
	if cfg.Plain != "localhost" || cfg.Other != "unrelated" {
		t.Errorf("non-matching fields were modified: Plain=%q Other=%q", cfg.Plain, cfg.Other)
	}
}

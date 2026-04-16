package strata

import (
	"bytes"
	"context"
	"errors"
	"flag"
	"io"
	"os"
	"strings"
	"testing"
)

// --- applyEnv: env-var overlay onto a struct ---

func TestApplyEnv_StringFieldOverriddenByEnvVar(t *testing.T) {
	type Config struct {
		Host string `env:"TEST_HOST"`
	}

	t.Setenv("TEST_HOST", "from-env")

	cfg := Config{Host: "from-toml"}
	if err := applyEnv(&cfg); err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	if cfg.Host != "from-env" {
		t.Errorf("expected Host=from-env, got %q", cfg.Host)
	}
}

func TestApplyEnv_StringFieldUntouchedWhenEnvVarUnset(t *testing.T) {
	type Config struct {
		Host string `env:"TEST_UNSET_HOST"`
	}

	cfg := Config{Host: "from-toml"}
	if err := applyEnv(&cfg); err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	if cfg.Host != "from-toml" {
		t.Errorf("expected Host=from-toml, got %q", cfg.Host)
	}
}

func TestApplyEnv_StringFieldUntouchedWhenEnvVarEmpty(t *testing.T) {
	type Config struct {
		Host string `env:"TEST_EMPTY_HOST"`
	}

	t.Setenv("TEST_EMPTY_HOST", "")

	cfg := Config{Host: "from-toml"}
	if err := applyEnv(&cfg); err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	if cfg.Host != "from-toml" {
		t.Errorf("expected Host=from-toml, got %q", cfg.Host)
	}
}

func TestApplyEnv_IntFieldOverriddenByEnvVar(t *testing.T) {
	type Config struct {
		Port int `env:"TEST_PORT"`
	}

	t.Setenv("TEST_PORT", "9000")

	cfg := Config{Port: 8035}
	if err := applyEnv(&cfg); err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	if cfg.Port != 9000 {
		t.Errorf("expected Port=9000, got %d", cfg.Port)
	}
}

func TestApplyEnv_InvalidIntReturnsError(t *testing.T) {
	type Config struct {
		Port int `env:"TEST_BAD_PORT"`
	}

	t.Setenv("TEST_BAD_PORT", "not-a-number")

	cfg := Config{}
	if err := applyEnv(&cfg); err == nil {
		t.Fatal("expected error for non-numeric int env var, got nil")
	}
}

func TestApplyEnv_BoolFieldOverriddenByEnvVar(t *testing.T) {
	type Config struct {
		Debug bool `env:"TEST_DEBUG"`
	}

	t.Setenv("TEST_DEBUG", "true")

	cfg := Config{Debug: false}
	if err := applyEnv(&cfg); err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	if !cfg.Debug {
		t.Error("expected Debug=true")
	}
}

func TestApplyEnv_UnsupportedKindReturnsError(t *testing.T) {
	type Config struct {
		Ratio float64 `env:"TEST_RATIO"`
	}

	t.Setenv("TEST_RATIO", "0.5")

	cfg := Config{}
	if err := applyEnv(&cfg); err == nil {
		t.Fatal("expected error for unsupported kind, got nil")
	}
}

func TestApplyEnv_NestedStructFieldOverridden(t *testing.T) {
	type Server struct {
		Port int `env:"TEST_NESTED_PORT"`
	}
	type Config struct {
		Server Server
	}

	t.Setenv("TEST_NESTED_PORT", "9090")

	cfg := Config{Server: Server{Port: 8035}}
	if err := applyEnv(&cfg); err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	if cfg.Server.Port != 9090 {
		t.Errorf("expected nested Port=9090, got %d", cfg.Server.Port)
	}
}

func TestApplyEnv_FieldsWithoutEnvTagAreIgnored(t *testing.T) {
	type Config struct {
		Name string
		Port int `env:"TEST_TAGGED_PORT"`
	}

	t.Setenv("TEST_TAGGED_PORT", "9001")

	cfg := Config{Name: "flux", Port: 8035}
	if err := applyEnv(&cfg); err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	if cfg.Name != "flux" {
		t.Errorf("untagged field was modified: %q", cfg.Name)
	}
	if cfg.Port != 9001 {
		t.Errorf("expected Port=9001, got %d", cfg.Port)
	}
}

// --- Register + Loader: flag layer with full precedence ---

type layeredConfig struct {
	Server layeredServer `toml:"server"`
}

type layeredServer struct {
	Port int    `toml:"port" env:"LAYERED_PORT" flag:"port" flagUsage:"server port"`
	Host string `toml:"host" env:"LAYERED_HOST" flag:"host" flagUsage:"server host"`
}

func newTestFlagSet(t *testing.T) *flag.FlagSet {
	t.Helper()

	fs := flag.NewFlagSet("test", flag.ContinueOnError)
	fs.SetOutput(io.Discard)

	return fs
}

func writeTempTOML(t *testing.T, body string) string {
	t.Helper()

	dir := t.TempDir()
	path := dir + "/config.toml"

	if err := os.WriteFile(path, []byte(body), 0o600); err != nil {
		t.Fatalf("writing temp TOML: %v", err)
	}

	return path
}

func registerTestLoader(t *testing.T, fs *flag.FlagSet) *Loader[layeredConfig] {
	t.Helper()

	loader, err := Register[layeredConfig](fs)
	if err != nil {
		t.Fatalf("Register: %v", err)
	}

	return loader
}

func TestLoader_FlagBeatsEnvBeatsTOML(t *testing.T) {
	path := writeTempTOML(t, "[server]\nport = 8035\nhost = \"toml-host\"\n")
	t.Setenv("LAYERED_PORT", "9001")

	fs := newTestFlagSet(t)
	loader := registerTestLoader(t, fs)

	if err := fs.Parse([]string{"--port=9002"}); err != nil {
		t.Fatalf("parse: %v", err)
	}

	cfg, err := loader.Load(context.Background(), path, &stubResolver{secrets: map[string]string{}})
	if err != nil {
		t.Fatalf("load: %v", err)
	}

	if cfg.Server.Port != 9002 {
		t.Errorf("expected Port=9002 (flag wins), got %d", cfg.Server.Port)
	}
}

func TestLoader_EnvBeatsTOMLWhenFlagUnset(t *testing.T) {
	path := writeTempTOML(t, "[server]\nport = 8035\n")
	t.Setenv("LAYERED_PORT", "9001")

	fs := newTestFlagSet(t)
	loader := registerTestLoader(t, fs)

	if err := fs.Parse([]string{}); err != nil {
		t.Fatalf("parse: %v", err)
	}

	cfg, err := loader.Load(context.Background(), path, &stubResolver{secrets: map[string]string{}})
	if err != nil {
		t.Fatalf("load: %v", err)
	}

	if cfg.Server.Port != 9001 {
		t.Errorf("expected Port=9001 (env wins), got %d", cfg.Server.Port)
	}
}

func TestLoader_TOMLUsedWhenNoFlagOrEnv(t *testing.T) {
	path := writeTempTOML(t, "[server]\nport = 8035\n")

	fs := newTestFlagSet(t)
	loader := registerTestLoader(t, fs)

	if err := fs.Parse([]string{}); err != nil {
		t.Fatalf("parse: %v", err)
	}

	cfg, err := loader.Load(context.Background(), path, &stubResolver{secrets: map[string]string{}})
	if err != nil {
		t.Fatalf("load: %v", err)
	}

	if cfg.Server.Port != 8035 {
		t.Errorf("expected Port=8035 (TOML), got %d", cfg.Server.Port)
	}
}

func TestLoader_ZeroValueWhenNoSourceSetsField(t *testing.T) {
	path := writeTempTOML(t, "")

	fs := newTestFlagSet(t)
	loader := registerTestLoader(t, fs)

	if err := fs.Parse([]string{}); err != nil {
		t.Fatalf("parse: %v", err)
	}

	cfg, err := loader.Load(context.Background(), path, &stubResolver{secrets: map[string]string{}})
	if err != nil {
		t.Fatalf("load: %v", err)
	}

	if cfg.Server.Port != 0 {
		t.Errorf("expected Port=0 (default), got %d", cfg.Server.Port)
	}
}

func TestLoader_HelpOutputIncludesFlagUsage(t *testing.T) {
	fs := newTestFlagSet(t)

	var buf bytes.Buffer
	fs.SetOutput(&buf)

	_ = registerTestLoader(t, fs)
	fs.Usage()

	out := buf.String()
	if !strings.Contains(out, "-port") || !strings.Contains(out, "server port") {
		t.Errorf("help output missing flag or usage, got:\n%s", out)
	}
}

func TestLoader_ResolvesOpReferencesFromFlagValue(t *testing.T) {
	path := writeTempTOML(t, "[server]\nhost = \"toml-host\"\n")

	fs := newTestFlagSet(t)
	loader := registerTestLoader(t, fs)

	if err := fs.Parse([]string{"--host=op://vault/svc/host"}); err != nil {
		t.Fatalf("parse: %v", err)
	}

	r := &stubResolver{secrets: map[string]string{
		"op://vault/svc/host": "secret-host.example.com",
	}}

	cfg, err := loader.Load(context.Background(), path, r)
	if err != nil {
		t.Fatalf("load: %v", err)
	}

	if cfg.Server.Host != "secret-host.example.com" {
		t.Errorf("expected resolved Host, got %q", cfg.Server.Host)
	}
}

func TestLoader_SurfaceErrorWhenResolverFails(t *testing.T) {
	path := writeTempTOML(t, "[server]\nhost = \"op://vault/missing/host\"\n")

	fs := newTestFlagSet(t)
	loader := registerTestLoader(t, fs)

	if err := fs.Parse([]string{}); err != nil {
		t.Fatalf("parse: %v", err)
	}

	r := &stubResolver{err: errors.New("1password down")}

	if _, err := loader.Load(context.Background(), path, r); err == nil {
		t.Fatal("expected error from resolver failure, got nil")
	}
}

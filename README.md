# strata

A Go library for loading layered TOML configuration with secret resolution.

Configuration sources are merged in precedence order:

```
zero-value defaults < TOML file < env vars < CLI flags
```

String fields matched by a pluggable `SecretResolver` interface are resolved to their secret values after all layers are merged.

## Install

```bash
go get github.com/sam-atkins/strata
```

For 1Password integration:

```bash
go get github.com/sam-atkins/strata/op
```

## Usage

### Basic (no secrets)

If your config has no secret references, supply any `SecretResolver` whose
`Matches` returns false for every string. The `op.UnavailableResolver` works,
or you can implement a trivial no-op resolver yourself.

```go
type Config struct {
    Host string `toml:"host" env:"HOST" flag:"host" flagUsage:"server host"`
    Port int    `toml:"port" env:"PORT" flag:"port" flagUsage:"server port"`
}

cfg, err := strata.Load[Config](ctx, "config.toml", op.UnavailableResolver{})
```

### With 1Password

```go
import (
    "github.com/sam-atkins/strata"
    "github.com/sam-atkins/strata/op"
)

r, closer, err := op.ResolverFromEnv()
if err != nil {
    log.Fatal(err)
}
defer closer()

cfg, err := strata.Load[Config](ctx, "config.toml", r)
```

### With layered sources (TOML + env + flags)

```go
fs := flag.NewFlagSet("myapp", flag.ExitOnError)
loader, err := strata.Register[Config](fs)
if err != nil {
    log.Fatal(err)
}

fs.Parse(os.Args[1:])

r, closer, err := op.ResolverFromEnv()
if err != nil {
    log.Fatal(err)
}
defer closer()

cfg, err := loader.Load(ctx, "config.toml", r)
```

### Custom secret resolver

Implement `strata.SecretResolver` to use any backend. The walker calls
`Matches` on every string field; only matching strings are passed to `Resolve`.
This means the secret-reference URI scheme (e.g. `op://`, `vault://`,
`aws-sm://`) is owned entirely by the resolver — the core has no opinion.

```go
type SecretResolver interface {
    Matches(s string) bool
    Resolve(ctx context.Context, ref string) (string, error)
}
```

Example:

```go
type vaultResolver struct{ client *vault.Client }

func (vaultResolver) Matches(s string) bool {
    return strings.HasPrefix(s, "vault://")
}

func (r vaultResolver) Resolve(ctx context.Context, ref string) (string, error) {
    return r.client.Read(ctx, strings.TrimPrefix(ref, "vault://"))
}
```

## Struct tags

| Tag                 | Purpose                                      |
|---------------------|----------------------------------------------|
| `toml:"key"`        | TOML field mapping (via BurntSushi/toml)     |
| `env:"NAME"`        | Override from environment variable           |
| `flag:"name"`       | Override from CLI flag                       |
| `flagUsage:"text"`  | Help text for the CLI flag                   |

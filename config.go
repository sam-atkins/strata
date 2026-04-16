package strata

import (
	"context"
	"fmt"
	"os"
	"reflect"

	"github.com/BurntSushi/toml"
)

// SecretResolver resolves secret references (e.g. op:// URIs) to their values.
// Implement this interface to integrate with your secret backend.
//
// Matches reports whether a given string is a secret reference this resolver
// recognizes (typically by URI scheme). The walker calls Matches on every
// string field; only matching strings are passed to Resolve.
type SecretResolver interface {
	// Matches reports whether s is a secret reference this resolver handles.
	Matches(s string) bool
	// Resolve returns the plaintext value for a reference. Only called for
	// strings where Matches returned true.
	Resolve(ctx context.Context, ref string) (string, error)
}

// Load parses a TOML file at path into T, then resolves any `op://` references
// in string fields using the provided SecretResolver.
func Load[T any](ctx context.Context, path string, r SecretResolver) (*T, error) {
	//nolint:gosec // G304: path is controlled by application config, not user input
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, fmt.Errorf("reading config file: %w", err)
	}

	return LoadFromBytes[T](ctx, data, r)
}

// LoadFromBytes parses TOML data into T and resolves any op:// secret references.
func LoadFromBytes[T any](ctx context.Context, data []byte, r SecretResolver) (*T, error) {
	cfg, err := parseTOML[T](data)
	if err != nil {
		return nil, err
	}

	if err := resolveSecrets(ctx, r, cfg); err != nil {
		return nil, fmt.Errorf("resolving secrets: %w", err)
	}

	return cfg, nil
}

func parseTOML[T any](data []byte) (*T, error) {
	var cfg T
	if err := toml.Unmarshal(data, &cfg); err != nil {
		return nil, fmt.Errorf("parsing TOML: %w", err)
	}

	return &cfg, nil
}

// resolveSecrets walks the struct recursively, replacing any string field
// containing an op:// URI with the resolved secret value.
func resolveSecrets[T any](ctx context.Context, r SecretResolver, cfg *T) error {
	return walkAndResolve(ctx, r, reflect.ValueOf(cfg).Elem())
}

func walkAndResolve(ctx context.Context, r SecretResolver, v reflect.Value) error {
	//nolint:exhaustive // We only care about specific kinds; others are skipped
	switch v.Kind() {
	case reflect.Struct:
		return walkStruct(ctx, r, v)
	case reflect.String:
		return resolveString(ctx, r, v)
	case reflect.Ptr:
		if !v.IsNil() {
			return walkAndResolve(ctx, r, v.Elem())
		}
	case reflect.Slice:
		for i := range v.Len() {
			if err := walkAndResolve(ctx, r, v.Index(i)); err != nil {
				return fmt.Errorf("index %d: %w", i, err)
			}
		}
	default:
		break
	}

	return nil
}

func walkStruct(ctx context.Context, r SecretResolver, v reflect.Value) error {
	for i := range v.NumField() {
		field := v.Field(i)
		if !field.CanSet() {
			continue
		}

		if err := walkAndResolve(ctx, r, field); err != nil {
			return fmt.Errorf("field %s: %w", v.Type().Field(i).Name, err)
		}
	}

	return nil
}

func resolveString(ctx context.Context, r SecretResolver, v reflect.Value) error {
	val := v.String()
	if !r.Matches(val) {
		return nil
	}

	secret, err := r.Resolve(ctx, val)
	if err != nil {
		return fmt.Errorf("resolving %q: %w", val, err)
	}

	v.SetString(secret)

	return nil
}

package strata

import (
	"context"
	"flag"
	"fmt"
	"os"
	"reflect"
	"strconv"
)

const (
	intParseBase  = 10
	intFlagZero   = int64(0)
	boolFlagFalse = false
	emptyString   = ""
)

// Loader merges configuration sources into a *T in the order:
// zero-value defaults < TOML file < env vars < CLI flags.
// Obtain one via Register, then call Load after fs.Parse.
type Loader[T any] struct {
	fs    *flag.FlagSet
	flags []registeredFlag
}

type registeredFlag struct {
	name      string
	fieldPath []int
	stringVal *string
	intVal    *int64
	boolVal   *bool
}

// Register walks T and registers CLI flags on fs for every field tagged
// `flag:"name"`. Optional `flagUsage:"..."` supplies help text. Returned
// Loader must be used *after* fs.Parse — see Loader.Load.
func Register[T any](fs *flag.FlagSet) (*Loader[T], error) {
	l := &Loader[T]{fs: fs}

	if err := collectFlags(reflect.TypeFor[T](), nil, fs, &l.flags); err != nil {
		return nil, err
	}

	return l, nil
}

func collectFlags(t reflect.Type, path []int, fs *flag.FlagSet, out *[]registeredFlag) error {
	if t.Kind() != reflect.Struct {
		return nil
	}

	for i := range t.NumField() {
		f := t.Field(i)
		childPath := append(append([]int{}, path...), i)

		if f.Type.Kind() == reflect.Struct {
			if err := collectFlags(f.Type, childPath, fs, out); err != nil {
				return err
			}

			continue
		}

		name, ok := f.Tag.Lookup("flag")
		if !ok {
			continue
		}

		rf, err := registerSingleFlag(fs, name, f.Tag.Get("flagUsage"), childPath, f)
		if err != nil {
			return err
		}

		*out = append(*out, rf)
	}

	return nil
}

func registerSingleFlag(fs *flag.FlagSet, name, usage string, path []int, f reflect.StructField) (registeredFlag, error) {
	rf := registeredFlag{name: name, fieldPath: path}

	//nolint:exhaustive // We deliberately support only the scalar kinds listed.
	switch f.Type.Kind() {
	case reflect.String:
		rf.stringVal = fs.String(name, "", usage)
	case reflect.Int, reflect.Int8, reflect.Int16, reflect.Int32, reflect.Int64:
		var v int64

		rf.intVal = &v

		fs.Int64Var(&v, name, intFlagZero, usage)
	case reflect.Bool:
		rf.boolVal = fs.Bool(name, boolFlagFalse, usage)
	default:
		return registeredFlag{}, fmt.Errorf("field %s: unsupported kind %s for flag %q", f.Name, f.Type.Kind(), name)
	}

	return rf, nil
}

// Load reads path as TOML, applies env-var overrides, applies explicitly-set
// CLI flags, then resolves op:// secret references using the provided resolver.
func (l *Loader[T]) Load(ctx context.Context, path string, r SecretResolver) (*T, error) {
	//nolint:gosec // G304: path is controlled by application config, not user input
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, fmt.Errorf("reading config file: %w", err)
	}

	cfg, err := parseTOML[T](data)
	if err != nil {
		return nil, err
	}

	if err := applyEnv(cfg); err != nil {
		return nil, fmt.Errorf("applying env vars: %w", err)
	}

	if err := l.applyFlags(cfg); err != nil {
		return nil, fmt.Errorf("applying flags: %w", err)
	}

	if err := resolveSecrets(ctx, r, cfg); err != nil {
		return nil, fmt.Errorf("resolving secrets: %w", err)
	}

	return cfg, nil
}

func (l *Loader[T]) applyFlags(cfg *T) error {
	set := explicitlySetFlags(l.fs)

	root := reflect.ValueOf(cfg).Elem()

	for _, rf := range l.flags {
		if !set[rf.name] {
			continue
		}

		if err := rf.writeTo(fieldByPath(root, rf.fieldPath)); err != nil {
			return err
		}
	}

	return nil
}

func explicitlySetFlags(fs *flag.FlagSet) map[string]bool {
	set := map[string]bool{}

	fs.Visit(func(f *flag.Flag) {
		set[f.Name] = true
	})

	return set
}

func fieldByPath(v reflect.Value, path []int) reflect.Value {
	for _, idx := range path {
		v = v.Field(idx)
	}

	return v
}

func (rf registeredFlag) writeTo(field reflect.Value) error {
	switch {
	case rf.stringVal != nil:
		field.SetString(*rf.stringVal)
	case rf.intVal != nil:
		field.SetInt(*rf.intVal)
	case rf.boolVal != nil:
		field.SetBool(*rf.boolVal)
	default:
		return fmt.Errorf("flag %q has no value pointer", rf.name)
	}

	return nil
}

func applyEnv[T any](cfg *T) error {
	return walkEnv(reflect.ValueOf(cfg).Elem(), reflect.TypeFor[T]())
}

func walkEnv(v reflect.Value, t reflect.Type) error {
	//nolint:exhaustive // Only struct recursion is meaningful; other kinds are leaf fields handled by the caller.
	switch v.Kind() {
	case reflect.Struct:
		for i := range v.NumField() {
			field := v.Field(i)
			fieldType := t.Field(i)

			if !field.CanSet() {
				continue
			}

			if field.Kind() == reflect.Struct {
				if err := walkEnv(field, fieldType.Type); err != nil {
					return fmt.Errorf("field %s: %w", fieldType.Name, err)
				}

				continue
			}

			tag, ok := fieldType.Tag.Lookup("env")
			if !ok {
				continue
			}

			if err := setFieldFromEnv(field, fieldType.Name, tag); err != nil {
				return err
			}
		}
	default:
		break
	}

	return nil
}

func setFieldFromEnv(field reflect.Value, fieldName, envName string) error {
	raw, ok := os.LookupEnv(envName)
	if !ok || raw == emptyString {
		return nil
	}

	return setScalar(field, fieldName, envName, raw)
}

func setScalar(field reflect.Value, fieldName, sourceLabel, raw string) error {
	//nolint:exhaustive // We deliberately support only the scalar kinds listed.
	switch field.Kind() {
	case reflect.String:
		field.SetString(raw)
	case reflect.Int, reflect.Int8, reflect.Int16, reflect.Int32, reflect.Int64:
		n, err := strconv.ParseInt(raw, intParseBase, field.Type().Bits())
		if err != nil {
			return fmt.Errorf("field %s: parsing %s=%q as int: %w", fieldName, sourceLabel, raw, err)
		}

		field.SetInt(n)
	case reflect.Bool:
		b, err := strconv.ParseBool(raw)
		if err != nil {
			return fmt.Errorf("field %s: parsing %s=%q as bool: %w", fieldName, sourceLabel, raw, err)
		}

		field.SetBool(b)
	default:
		return fmt.Errorf("field %s: unsupported kind %s for %s", fieldName, field.Kind(), sourceLabel)
	}

	return nil
}

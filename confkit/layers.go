package confkit

import (
	"errors"
	"flag"
	"fmt"
	"io"
	"reflect"
	"strconv"
	"strings"
)

func stringErr(f *field, src, value string, err error) error {
	if f.secret {
		value = "[redacted]"
	} else {
		value = strconv.Quote(value)
	}
	return fmt.Errorf("%s: %s=%s: %w", f.key, src, value, err)
}

// WithDefaults sets every field that has a `default:"..."` tag. Defaults are
// parsed with the same rules as env values. An empty default sets nothing.
func WithDefaults() Option {
	return optionFunc(func(s *settings) error { return s.add(defaultsLayer{}) })
}

type defaultsLayer struct{}

func (defaultsLayer) sourceName() string { return "defaults" }
func (defaultsLayer) collect(*run) error { return nil }

func (defaultsLayer) apply(r *run) []error {
	var errs []error
	for _, f := range r.tbl.fields {
		if !f.hasDef || f.def == "" {
			continue
		}
		if err := assignStrings(fieldValue(r.root, f.index), f, []string{f.def}); err != nil {
			errs = append(errs, stringErr(f, "default", f.def, err))
		}
	}
	return errs
}

// WithFunc calls fn with the config as the earlier layers left it. Use it for
// programmatic defaults or per-binary presets. T must be the Loader's type.
func WithFunc[T any](fn func(*T)) Option {
	return optionFunc(func(s *settings) error {
		return s.add(funcLayer{fn: func(cfg any) error {
			p, ok := cfg.(*T)
			if !ok {
				return fmt.Errorf("confkit: WithFunc for %T used with a loader for %T", (*T)(nil), cfg)
			}
			fn(p)
			return nil
		}})
	})
}

type funcLayer struct{ fn func(any) error }

func (funcLayer) sourceName() string { return "code" }
func (funcLayer) collect(*run) error { return nil }

func (l funcLayer) apply(r *run) []error {
	if err := l.fn(r.cfgPtr); err != nil {
		return []error{err}
	}
	return nil
}

// WithEnv reads environment variables from environ, in os.Environ() form.
// Names get prefix and an underscore in front, except names a field marks
// with "$". A variable that is empty counts as unset. When a field lists
// several names, the first one that is set wins.
func WithEnv(prefix string, environ []string) Option {
	return optionFunc(func(s *settings) error {
		return s.add(&envLayer{prefix: prefix, environ: environ})
	})
}

type envLayer struct {
	prefix  string
	environ []string
	vars    map[string]string
}

func (*envLayer) sourceName() string { return "environment" }

func (l *envLayer) collect(r *run) error {
	l.vars = make(map[string]string, len(l.environ))
	for _, kv := range l.environ {
		if k, v, ok := strings.Cut(kv, "="); ok {
			l.vars[k] = v
		}
	}
	r.envStages = append(r.envStages, l)
	return nil
}

func (l *envLayer) apply(r *run) []error {
	var errs []error
	for _, f := range r.tbl.fields {
		for _, e := range f.env {
			name := e.full(l.prefix)
			val := l.vars[name]
			if val == "" {
				continue
			}
			if err := assignStrings(fieldValue(r.root, f.index), f, []string{val}); err != nil {
				errs = append(errs, stringErr(f, "env "+name, val, err))
			}
			break
		}
	}
	return errs
}

func (l *envLayer) checkNames(tbl *table) error {
	seen := map[string]string{}
	for _, f := range tbl.fields {
		for _, e := range f.env {
			name := e.full(l.prefix)
			if other, ok := seen[name]; ok && other != f.path {
				return fmt.Errorf("confkit: env name %q is used by both %s and %s", name, other, f.path)
			}
			seen[name] = f.path
		}
	}
	return nil
}

// ArgsOption configures [WithArgs].
type ArgsOption struct {
	apply func(l *argsLayer)
}

// Rest stores the positional arguments left after the flags in dst. Without
// Rest, a positional argument is an error.
func Rest(dst *[]string) ArgsOption {
	return ArgsOption{apply: func(l *argsLayer) { l.rest = dst }}
}

// WithArgs parses command-line flags from args, usually os.Args[1:]. Flags
// use the stdlib flag syntax with a single dash. A repeated flag appends for
// slice and map fields; for other fields the last one wins.
func WithArgs(args []string, opts ...ArgsOption) Option {
	return optionFunc(func(s *settings) error {
		l := &argsLayer{args: args}
		for _, o := range opts {
			o.apply(l)
		}
		return s.add(l)
	})
}

type argsLayer struct {
	args      []string
	rest      *[]string
	pathFlags []string
	staged    map[*field][]string
	names     map[*field]string
}

func (*argsLayer) sourceName() string { return "flags" }

func (l *argsLayer) collect(r *run) error {
	l.staged = map[*field][]string{}
	l.names = map[*field]string{}
	fs := flag.NewFlagSet("", flag.ContinueOnError)
	fs.SetOutput(io.Discard)
	for _, f := range r.tbl.fields {
		if f.flag == "" {
			continue
		}
		for _, name := range []string{f.flag, f.short} {
			if name == "" {
				continue
			}
			stage := func(s string) error {
				l.staged[f] = append(l.staged[f], s)
				l.names[f] = name
				return nil
			}
			if isBool(f) {
				fs.BoolFunc(name, f.help, stage)
			} else {
				fs.Func(name, f.help, stage)
			}
		}
	}
	for _, name := range l.pathFlags {
		fs.Func(name, "config file path", func(s string) error {
			r.pathArgs[name] = append(r.pathArgs[name], s)
			return nil
		})
	}
	if err := fs.Parse(l.args); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return ErrHelp
		}
		return fmt.Errorf("confkit: %w", err)
	}
	if l.rest != nil {
		*l.rest = append([]string{}, fs.Args()...)
	} else if fs.NArg() > 0 {
		return fmt.Errorf("confkit: unexpected argument %q", fs.Arg(0))
	}
	return nil
}

func (l *argsLayer) apply(r *run) []error {
	var errs []error
	for _, f := range r.tbl.fields {
		vals, ok := l.staged[f]
		if !ok {
			continue
		}
		if err := assignStrings(fieldValue(r.root, f.index), f, vals); err != nil {
			errs = append(errs, stringErr(f, "flag -"+l.names[f], strings.Join(vals, " "), err))
		}
	}
	return errs
}

func isBool(f *field) bool {
	return !f.list && !isTextUnmarshaler(f.typ) && derefKind(f.typ) == reflect.Bool
}

// WithMap sets values from a tree keyed like a config file. Unknown keys are
// an error, because the caller controls the map.
func WithMap(name string, m map[string]any) Option {
	return optionFunc(func(s *settings) error { return s.add(mapLayer{name: name, m: m}) })
}

type mapLayer struct {
	name string
	m    map[string]any
}

func (l mapLayer) sourceName() string { return l.name }
func (mapLayer) collect(*run) error   { return nil }

func (l mapLayer) apply(r *run) []error {
	tree, _ := normalize(l.m).(map[string]any)
	return assignTree(r.root, r.tbl, "", tree, "map "+l.name, decodeCtx{strict: true})
}

// WithFieldFunc calls fn once for every field that has a string form, such as
// a secret store keyed by [Field.Key]. When fn returns ok, the value is parsed
// with the same rules as env values. name only labels the layer in help
// output and errors.
func WithFieldFunc(name string, fn func(f Field) (value string, ok bool)) Option {
	return optionFunc(func(s *settings) error { return s.add(fieldFuncLayer{name: name, fn: fn}) })
}

type fieldFuncLayer struct {
	name string
	fn   func(Field) (string, bool)
}

func (l fieldFuncLayer) sourceName() string { return l.name }
func (fieldFuncLayer) collect(*run) error   { return nil }

func (l fieldFuncLayer) apply(r *run) []error {
	var errs []error
	for _, f := range r.tbl.fields {
		if f.fileOnly {
			continue
		}
		val, ok := l.fn(f.public())
		if !ok {
			continue
		}
		if err := assignStrings(fieldValue(r.root, f.index), f, []string{val}); err != nil {
			errs = append(errs, stringErr(f, l.name, val, err))
		}
	}
	return errs
}

package confkit

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"reflect"
	"strings"
)

// FileOption configures [WithFile].
type FileOption struct {
	apply func(l *fileLayer)
}

type format struct {
	unmarshal func(data []byte, v any) error
	exts      []string
}

// Format adds a file format. unmarshal has the signature of json.Unmarshal,
// so yaml.Unmarshal or toml.Unmarshal from the caller's own imports can be
// passed directly. confkit always unmarshals into a map[string]any. Formats
// are matched by extension in the order given; a path whose extension
// matches none uses the first format.
func Format(unmarshal func(data []byte, v any) error, exts ...string) FileOption {
	f := format{unmarshal: unmarshal}
	for _, e := range exts {
		f.exts = append(f.exts, strings.ToLower("."+strings.TrimPrefix(e, ".")))
	}
	return FileOption{apply: func(l *fileLayer) { l.formats = append(l.formats, f) }}
}

// JSON is the built-in JSON format, for ".json" files. WithFile uses it when
// no Format is given.
var JSON = Format(json.Unmarshal, ".json")

// PathFlag lets the user pick the file with the flag -name and the env var
// {PREFIX}_{NAME}_FILE, for example -config and APP_CONFIG_FILE. An explicit
// path replaces the Resolve candidates. With [Merge], the flag can repeat and
// the env var can hold a list separated by os.PathListSeparator.
func PathFlag(name string) FileOption {
	return FileOption{apply: func(l *fileLayer) { l.pathFlag = strings.TrimLeft(name, "-") }}
}

// Resolve sets the function that lists candidate files in priority order.
// Candidates that do not exist are skipped. It runs only when no explicit
// path was given.
func Resolve(fn func() ([]string, error)) FileOption {
	return FileOption{apply: func(l *fileLayer) { l.resolve = fn }}
}

// Merge loads every existing candidate (or every explicit path) in order,
// and later files win per value. Without Merge, only the first is loaded.
func Merge() FileOption {
	return FileOption{apply: func(l *fileLayer) { l.merge = true }}
}

// FileRequired makes it an error when no file is found.
func FileRequired() FileOption {
	return FileOption{apply: func(l *fileLayer) { l.required = true }}
}

// Strict makes unknown keys in a file an error. By default they are ignored.
func Strict() FileOption {
	return FileOption{apply: func(l *fileLayer) { l.strict = true }}
}

// KeyTag makes the file keys of this layer follow the struct tag name, such
// as "yaml", so structs that already carry yaml or toml tags need no conf
// tags. For a field with that tag:
//
//   - `yaml:"mode"` gives the file-key segment "mode".
//   - `yaml:"-"` gives the field, and every field below it, no file key.
//   - `yaml:",inline"` on a struct field adds no segment, so its fields sit at
//     the parent's level. On other fields it is an error.
//   - An empty name, as in `yaml:",omitempty"`, keeps the derived segment.
//     Other tag options are ignored.
//
// A name in the conf tag wins over the key tag. Fields without the tag keep
// the derived key. Embedded structs stay flattened. The rules also apply to
// structs inside lists and maps. KeyTag changes only how this layer reads
// files: env names, flags, [Field.Key] and [WithMap] keys still derive from
// the field path and the conf tag.
func KeyTag(name string) FileOption {
	return FileOption{apply: func(l *fileLayer) { l.keyTag = name }}
}

// WithFile loads a config file. See [Format], [PathFlag], [Resolve],
// [Merge], [FileRequired], [Strict] and [KeyTag].
func WithFile(opts ...FileOption) Option {
	return optionFunc(func(s *settings) error {
		l := &fileLayer{}
		for _, o := range opts {
			o.apply(l)
		}
		if len(l.formats) == 0 {
			JSON.apply(l)
		}
		return s.add(l)
	})
}

type fileLayer struct {
	formats  []format
	pathFlag string
	resolve  func() ([]string, error)
	merge    bool
	required bool
	strict   bool
	keyTag   string
	tbl      *table // file-key table: the loader's table, or the KeyTag one
}

func (l *fileLayer) bindTable(t reflect.Type, tbl *table) error {
	if l.keyTag == "" {
		l.tbl = tbl
		return nil
	}
	var err error
	l.tbl, err = tableFor(t, l.keyTag)
	return err
}

func (*fileLayer) sourceName() string { return "config file" }
func (*fileLayer) collect(*run) error { return nil }

func (l *fileLayer) envName(prefix string) string {
	name := strings.ToUpper(strings.ReplaceAll(l.pathFlag, "-", "_")) + "_FILE"
	return envName{name: name}.full(prefix)
}

// explicitPaths returns the paths from the flag, else from the last env
// layer that sets the variable.
func (l *fileLayer) explicitPaths(r *run) []string {
	if l.pathFlag == "" {
		return nil
	}
	if vals := r.pathArgs[l.pathFlag]; len(vals) > 0 {
		return vals
	}
	for i := len(r.envStages) - 1; i >= 0; i-- {
		e := r.envStages[i]
		if v := e.vars[l.envName(e.prefix)]; v != "" {
			if l.merge {
				return filepath.SplitList(v)
			}
			return []string{v}
		}
	}
	return nil
}

func (l *fileLayer) paths(r *run) ([]string, error) {
	if paths := l.explicitPaths(r); len(paths) > 0 {
		if !l.merge && len(paths) > 1 {
			return nil, fmt.Errorf("confkit: %d config files given, but WithFile has no Merge", len(paths))
		}
		return paths, nil
	}
	if l.resolve == nil {
		return nil, nil
	}
	candidates, err := l.resolve()
	if err != nil {
		return nil, fmt.Errorf("confkit: resolve config files: %w", err)
	}
	var found []string
	for _, c := range candidates {
		_, err := os.Stat(c)
		switch {
		case err == nil:
			found = append(found, c)
		case errors.Is(err, fs.ErrNotExist):
		default:
			return nil, fmt.Errorf("confkit: %w", err)
		}
		if len(found) > 0 && !l.merge {
			break
		}
	}
	return found, nil
}

func (l *fileLayer) apply(r *run) []error {
	paths, err := l.paths(r)
	if err != nil {
		return []error{err}
	}
	if len(paths) == 0 {
		if l.required {
			return []error{errors.New("confkit: no config file found")}
		}
		return nil
	}
	var errs []error
	for _, p := range paths {
		tree, err := l.read(p)
		if err != nil {
			errs = append(errs, err)
			continue
		}
		errs = append(errs, assignTree(r.root, l.tbl, "", tree, "file "+p, decodeCtx{strict: l.strict, keyTag: l.keyTag})...)
	}
	return errs
}

func (l *fileLayer) read(path string) (map[string]any, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, fmt.Errorf("confkit: %w", err)
	}
	if len(bytes.TrimSpace(data)) == 0 {
		return map[string]any{}, nil
	}
	var m map[string]any
	if err := l.formatFor(path).unmarshal(data, &m); err != nil {
		return nil, fmt.Errorf("confkit: file %s: %w", path, err)
	}
	tree, _ := normalize(m).(map[string]any)
	if tree == nil {
		tree = map[string]any{}
	}
	return tree, nil
}

func (l *fileLayer) formatFor(path string) format {
	ext := strings.ToLower(filepath.Ext(path))
	for _, f := range l.formats {
		for _, e := range f.exts {
			if e == ext {
				return f
			}
		}
	}
	return l.formats[0]
}

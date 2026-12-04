package confkit

import (
	"encoding"
	"errors"
	"fmt"
	"reflect"
	"strings"
	"sync"
	"time"
	"unicode"

	"github.com/hay-kot/appkit/secret"
)

var (
	textUnmarshalerType = reflect.TypeFor[encoding.TextUnmarshaler]()
	durationType        = reflect.TypeFor[time.Duration]()
	bytesType           = reflect.TypeFor[[]byte]()
	secretType          = reflect.TypeFor[secret.Secret]()
)

// Field describes one configurable value of the struct a [Loader] fills.
// [WithFieldFunc] functions receive it to decide which value to return.
type Field struct {
	Path    string   // Go field path, such as "Postgres.Host"
	Key     string   // file key, such as "postgres.host"
	Env     []string // env names without any prefix, in lookup order; empty when the field has no env binding
	Flag    string   // flag name without the dash; empty when the field has no flag
	Help    string
	Default string
	Secret  bool
}

// envName is one entry of a field's env list. A raw name is used as written;
// other names get the layer's prefix.
type envName struct {
	name string
	raw  bool
}

func (e envName) full(prefix string) string {
	if e.raw || prefix == "" {
		return e.name
	}
	return prefix + "_" + e.name
}

type field struct {
	path     string
	index    []int
	typ      reflect.Type
	key      string
	env      []envName
	flag     string
	short    string
	help     string
	def      string
	hasDef   bool
	secret   bool
	sep      string
	list     bool // slice or map with a string form
	fileOnly bool // slice or map of structs: only files and WithMap can set it

	catFlag string // first flag segment, empty for top-level leaves
	catKey  string // first file-key segment, empty for top-level leaves
}

func (f *field) public() Field {
	env := make([]string, len(f.env))
	for i, e := range f.env {
		env[i] = e.name
	}
	return Field{Path: f.path, Key: f.key, Env: env, Flag: f.flag, Help: f.help, Default: f.def, Secret: f.secret}
}

type table struct {
	fields   []*field
	byKey    map[string]*field
	branches map[string]bool
}

var tableCache sync.Map // reflect.Type -> tableResult

type tableResult struct {
	tbl *table
	err error
}

func tableFor(t reflect.Type) (*table, error) {
	if c, ok := tableCache.Load(t); ok {
		r := c.(tableResult)
		return r.tbl, r.err
	}
	tbl, err := buildTable(t)
	tableCache.Store(t, tableResult{tbl, err})
	return tbl, err
}

func buildTable(t reflect.Type) (*table, error) {
	if t.Kind() != reflect.Struct {
		return nil, fmt.Errorf("confkit: config type must be a struct, got %s", t)
	}
	b := &builder{tbl: &table{byKey: map[string]*field{}, branches: map[string]bool{}}, seen: map[reflect.Type]bool{}}
	b.walk(t, walkState{})
	b.checkCollisions()
	return b.tbl, errors.Join(b.errs...)
}

type walkState struct {
	index   []int
	path    []string
	keys    []string
	envs    []string
	flags   []string
	envOff  bool
	flagOff bool
}

type builder struct {
	tbl  *table
	errs []error
	seen map[reflect.Type]bool
}

type tags struct {
	name     string
	secret   bool
	env      string
	hasEnv   bool
	flag     string
	hasFlag  bool
	short    string
	help     string
	def      string
	hasDef   bool
	sep      string
	skip     bool
	optError error
}

func parseTags(sf reflect.StructField) tags {
	var tg tags
	conf, _ := sf.Tag.Lookup("conf")
	name, opts, _ := strings.Cut(conf, ",")
	tg.name = strings.TrimSpace(name)
	tg.skip = tg.name == "-"
	if opts != "" {
		for opt := range strings.SplitSeq(opts, ",") {
			switch strings.TrimSpace(opt) {
			case "secret":
				tg.secret = true
			case "":
			default:
				tg.optError = fmt.Errorf("unknown conf option %q", opt)
			}
		}
	}
	tg.env, tg.hasEnv = sf.Tag.Lookup("env")
	tg.flag, tg.hasFlag = sf.Tag.Lookup("flag")
	tg.flag = strings.TrimLeft(tg.flag, "-")
	tg.short = strings.TrimLeft(sf.Tag.Get("short"), "-")
	tg.help = sf.Tag.Get("help")
	tg.def, tg.hasDef = sf.Tag.Lookup("default")
	tg.sep = sf.Tag.Get("sep")
	if tg.sep == "" {
		tg.sep = ","
	}
	return tg
}

func (b *builder) walk(t reflect.Type, st walkState) {
	if b.seen[t] {
		b.errs = append(b.errs, fmt.Errorf("confkit: %s: recursive struct type %s", strings.Join(st.path, "."), t))
		return
	}
	b.seen[t] = true
	defer delete(b.seen, t)

	for i := range t.NumField() {
		sf := t.Field(i)
		if !sf.IsExported() {
			continue
		}
		tg := parseTags(sf)
		if tg.skip {
			continue
		}
		goPath := append(clone(st.path), sf.Name)
		if tg.optError != nil {
			b.errs = append(b.errs, fmt.Errorf("confkit: %s: %w", strings.Join(goPath, "."), tg.optError))
		}

		next := st
		next.index = append(clone(st.index), i)
		next.path = goPath

		switch k := classify(sf.Type); k {
		case kindBranch:
			elem := derefStruct(sf.Type)
			if !sf.Anonymous {
				words := fieldWords(sf.Name, tg.name)
				next.keys = append(clone(st.keys), strings.ToLower(strings.Join(words, "_")))
				next.envs, next.envOff = branchSegment(st.envs, st.envOff, tg.env, tg.hasEnv, strings.ToUpper(strings.Join(words, "_")))
				next.flags, next.flagOff = branchSegment(st.flags, st.flagOff, tg.flag, tg.hasFlag, strings.ToLower(strings.Join(words, "-")))
				b.tbl.branches[strings.Join(next.keys, ".")] = true
			}
			b.walk(elem, next)
		case kindInvalid:
			b.errs = append(b.errs, fmt.Errorf("confkit: %s: unsupported type %s (tag it conf:\"-\" to skip it)", strings.Join(goPath, "."), sf.Type))
		default:
			b.addLeaf(sf, tg, next, k)
		}
	}
}

func branchSegment(parts []string, off bool, tag string, hasTag bool, derived string) ([]string, bool) {
	switch {
	case off || tag == "-":
		return nil, true
	case hasTag && tag != "":
		return append(clone(parts), strings.TrimLeft(tag, "-")), false
	default:
		return append(clone(parts), derived), false
	}
}

func (b *builder) addLeaf(sf reflect.StructField, tg tags, st walkState, k kind) {
	words := fieldWords(sf.Name, tg.name)
	keys := append(clone(st.keys), strings.ToLower(strings.Join(words, "_")))
	f := &field{
		path:     strings.Join(st.path, "."),
		index:    st.index,
		typ:      sf.Type,
		key:      strings.Join(keys, "."),
		short:    tg.short,
		help:     tg.help,
		def:      tg.def,
		hasDef:   tg.hasDef,
		secret:   tg.secret || isSecretType(sf.Type),
		sep:      tg.sep,
		list:     k == kindList,
		fileOnly: k == kindFileOnly,
	}
	if len(st.keys) > 0 {
		f.catKey = st.keys[0]
		if len(st.flags) > 0 {
			f.catFlag = st.flags[0]
		} else {
			f.catFlag = strings.ReplaceAll(st.keys[0], "_", "-")
		}
	}

	if !f.fileOnly {
		f.env = leafEnv(st, tg, words)
		f.flag = leafFlag(st, tg, words)
	} else if tg.hasDef {
		b.errs = append(b.errs, fmt.Errorf("confkit: %s: default tag is not supported on %s, which only files can set", f.path, sf.Type))
	}
	b.tbl.fields = append(b.tbl.fields, f)
}

func leafEnv(st walkState, tg tags, words []string) []envName {
	if st.envOff || tg.env == "-" {
		return nil
	}
	if tg.hasEnv && tg.env != "" {
		var out []envName
		for name := range strings.SplitSeq(tg.env, ",") {
			name = strings.TrimSpace(name)
			if raw, ok := strings.CutPrefix(name, "$"); ok {
				out = append(out, envName{name: raw, raw: true})
			} else if name != "" {
				out = append(out, envName{name: name})
			}
		}
		return out
	}
	parts := append(clone(st.envs), strings.ToUpper(strings.Join(words, "_")))
	return []envName{{name: strings.Join(parts, "_")}}
}

func leafFlag(st walkState, tg tags, words []string) string {
	if st.flagOff || tg.flag == "-" {
		return ""
	}
	if tg.hasFlag && tg.flag != "" {
		return tg.flag
	}
	parts := append(clone(st.flags), strings.ToLower(strings.Join(words, "-")))
	return strings.Join(parts, "-")
}

func (b *builder) checkCollisions() {
	keys := map[string]string{}
	flags := map[string]string{"h": "-h", "help": "-help"}
	envs := map[string]string{}
	for _, f := range b.tbl.fields {
		b.claim(keys, f.key, f.path, "file key")
		if b.tbl.branches[f.key] {
			b.errs = append(b.errs, fmt.Errorf("confkit: %s: file key %q is also a section", f.path, f.key))
		}
		if f.flag != "" {
			b.claim(flags, f.flag, f.path, "flag")
		}
		if f.short != "" {
			b.claim(flags, f.short, f.path, "flag")
		}
		for _, e := range f.env {
			b.claim(envs, e.full("\x00"), f.path, "env name")
		}
	}
	for _, f := range b.tbl.fields {
		b.tbl.byKey[f.key] = f
	}
}

func (b *builder) claim(seen map[string]string, name, path, what string) {
	if other, ok := seen[name]; ok {
		b.errs = append(b.errs, fmt.Errorf("confkit: %s %q is used by both %s and %s", what, strings.TrimPrefix(name, "\x00_"), other, path))
		return
	}
	seen[name] = path
}

type kind int

const (
	kindScalar kind = iota
	kindList
	kindFileOnly
	kindBranch
	kindInvalid
)

func classify(t reflect.Type) kind {
	if isScalar(t) {
		return kindScalar
	}
	switch t.Kind() {
	case reflect.Struct:
		return kindBranch
	case reflect.Pointer:
		if t.Elem().Kind() == reflect.Struct {
			return kindBranch
		}
	case reflect.Slice:
		if isScalar(t.Elem()) {
			return kindList
		}
		if decodable(t.Elem(), map[reflect.Type]bool{}) {
			return kindFileOnly
		}
	case reflect.Map:
		if !isScalar(t.Key()) || t.Key().Kind() == reflect.Pointer {
			return kindInvalid
		}
		if isScalar(t.Elem()) {
			return kindList
		}
		if decodable(t.Elem(), map[reflect.Type]bool{}) {
			return kindFileOnly
		}
	default:
	}
	return kindInvalid
}

func isScalar(t reflect.Type) bool {
	if t.Kind() == reflect.Pointer {
		t = t.Elem()
	}
	if t == durationType || t == bytesType || reflect.PointerTo(t).Implements(textUnmarshalerType) {
		return true
	}
	switch t.Kind() {
	case reflect.String, reflect.Bool,
		reflect.Int, reflect.Int8, reflect.Int16, reflect.Int32, reflect.Int64,
		reflect.Uint, reflect.Uint8, reflect.Uint16, reflect.Uint32, reflect.Uint64,
		reflect.Float32, reflect.Float64:
		return true
	default:
		return false
	}
}

// decodable reports whether a decoded file value can fill t.
func decodable(t reflect.Type, seen map[reflect.Type]bool) bool {
	if isScalar(t) || seen[t] {
		return true
	}
	seen[t] = true
	switch t.Kind() {
	case reflect.Pointer, reflect.Slice:
		return decodable(t.Elem(), seen)
	case reflect.Map:
		return isScalar(t.Key()) && decodable(t.Elem(), seen)
	case reflect.Struct:
		for i := range t.NumField() {
			sf := t.Field(i)
			if sf.IsExported() && parseTags(sf).name != "-" && !decodable(sf.Type, seen) {
				return false
			}
		}
		return true
	default:
		return false
	}
}

func derefStruct(t reflect.Type) reflect.Type {
	if t.Kind() == reflect.Pointer {
		return t.Elem()
	}
	return t
}

func isSecretType(t reflect.Type) bool {
	if t.Kind() == reflect.Pointer {
		t = t.Elem()
	}
	return t == secretType
}

func fieldWords(goName, confName string) []string {
	if confName != "" {
		return strings.FieldsFunc(confName, func(r rune) bool { return r == '_' || r == '-' })
	}
	return splitWords(goName)
}

// splitWords splits a Go identifier into words and keeps acronyms whole:
// "DBHost" gives [DB Host] and "HTTP2Port" gives [HTTP2 Port].
func splitWords(s string) []string {
	runes := []rune(s)
	var words []string
	start := 0
	for i := 1; i < len(runes); i++ {
		cur, prev := runes[i], runes[i-1]
		if !unicode.IsUpper(cur) {
			continue
		}
		nextLower := i+1 < len(runes) && unicode.IsLower(runes[i+1])
		if unicode.IsLower(prev) || unicode.IsDigit(prev) || (unicode.IsUpper(prev) && nextLower && !pluralS(runes, i+1)) {
			words = append(words, string(runes[start:i]))
			start = i
		}
	}
	return append(words, string(runes[start:]))
}

// pluralS reports whether runes[i] is a lone "s" that ends a word, as in
// IDs or URIs. It then belongs to the acronym before it, so UserIDs splits
// into User and IDs, not User, I and Ds.
func pluralS(runes []rune, i int) bool {
	if runes[i] != 's' {
		return false
	}
	return i+1 == len(runes) || unicode.IsUpper(runes[i+1]) || unicode.IsDigit(runes[i+1])
}

func clone[S ~[]E, E any](s S) S {
	return append(S(nil), s...)
}

func isTextUnmarshaler(t reflect.Type) bool {
	if t.Kind() == reflect.Pointer {
		t = t.Elem()
	}
	return reflect.PointerTo(t).Implements(textUnmarshalerType)
}

func derefKind(t reflect.Type) reflect.Kind {
	if t.Kind() == reflect.Pointer {
		return t.Elem().Kind()
	}
	return t.Kind()
}

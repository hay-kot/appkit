package confkit

import (
	"encoding"
	"errors"
	"fmt"
	"maps"
	"reflect"
	"slices"
	"strconv"
	"strings"
	"time"
)

// setString parses s into v using the string rules shared by env, flags and
// default tags. TextUnmarshaler is checked before the kind, so a named type
// with UnmarshalText always uses it.
func setString(v reflect.Value, s string) error {
	if v.Kind() == reflect.Pointer {
		p := reflect.New(v.Type().Elem())
		if err := setString(p.Elem(), s); err != nil {
			return err
		}
		v.Set(p)
		return nil
	}
	if u, ok := v.Addr().Interface().(encoding.TextUnmarshaler); ok {
		return u.UnmarshalText([]byte(s))
	}
	switch {
	case v.Type() == durationType:
		d, err := time.ParseDuration(s)
		if err != nil {
			return err
		}
		v.SetInt(int64(d))
		return nil
	case v.Type() == bytesType:
		v.SetBytes([]byte(s))
		return nil
	}
	switch v.Kind() {
	case reflect.String:
		v.SetString(s)
	case reflect.Bool:
		b, err := strconv.ParseBool(s)
		if err != nil {
			return numErr(err)
		}
		v.SetBool(b)
	case reflect.Int, reflect.Int8, reflect.Int16, reflect.Int32, reflect.Int64:
		n, err := strconv.ParseInt(s, 10, v.Type().Bits())
		if err != nil {
			return numErr(err)
		}
		v.SetInt(n)
	case reflect.Uint, reflect.Uint8, reflect.Uint16, reflect.Uint32, reflect.Uint64:
		n, err := strconv.ParseUint(s, 10, v.Type().Bits())
		if err != nil {
			return numErr(err)
		}
		v.SetUint(n)
	case reflect.Float32, reflect.Float64:
		n, err := strconv.ParseFloat(s, v.Type().Bits())
		if err != nil {
			return numErr(err)
		}
		v.SetFloat(n)
	default:
		return fmt.Errorf("cannot parse a string into %s", v.Type())
	}
	return nil
}

// numErr drops strconv's "strconv.ParseInt: parsing ..." wrapper, because the
// caller already names the value and its source.
func numErr(err error) error {
	var ne *strconv.NumError
	if errors.As(err, &ne) {
		return ne.Err
	}
	return err
}

func splitList(s, sep string) []string {
	if strings.TrimSpace(s) == "" {
		return []string{}
	}
	parts := strings.Split(s, sep)
	for i, p := range parts {
		parts[i] = strings.TrimSpace(p)
	}
	return parts
}

// setList fills a slice or map leaf from parts. Map parts are "key:value".
func setList(v reflect.Value, parts []string) error {
	t := v.Type()
	if t.Kind() == reflect.Map {
		m := reflect.MakeMapWithSize(t, len(parts))
		for _, p := range parts {
			k, val, ok := strings.Cut(p, ":")
			if !ok {
				return fmt.Errorf("expected key:value, got %q", p)
			}
			kv := reflect.New(t.Key()).Elem()
			if err := setString(kv, strings.TrimSpace(k)); err != nil {
				return fmt.Errorf("key %q: %w", k, err)
			}
			vv := reflect.New(t.Elem()).Elem()
			if err := setString(vv, strings.TrimSpace(val)); err != nil {
				return fmt.Errorf("key %q: %w", k, err)
			}
			m.SetMapIndex(kv, vv)
		}
		v.Set(m)
		return nil
	}
	out := reflect.MakeSlice(t, 0, len(parts))
	for _, p := range parts {
		e := reflect.New(t.Elem()).Elem()
		if err := setString(e, p); err != nil {
			return err
		}
		out = reflect.Append(out, e)
	}
	v.Set(out)
	return nil
}

// assignStrings sets a leaf from one or more string occurrences. List leaves
// split and append every occurrence; scalars take the last one.
func assignStrings(v reflect.Value, f *field, values []string) error {
	if f.list {
		var parts []string
		for _, s := range values {
			parts = append(parts, splitList(s, f.sep)...)
		}
		if parts == nil {
			parts = []string{}
		}
		return setList(v, parts)
	}
	return setString(v, values[len(values)-1])
}

type decodeCtx struct {
	strict bool
	keyTag string // struct tag that names file keys of struct elements; see KeyTag
	sep    string
}

// setDecoded fills v from a value a Format produced (or a WithMap tree).
func setDecoded(v reflect.Value, raw any, dc decodeCtx) error {
	if raw == nil {
		v.Set(reflect.Zero(v.Type()))
		return nil
	}
	if v.Kind() == reflect.Pointer {
		p := reflect.New(v.Type().Elem())
		if err := setDecoded(p.Elem(), raw, dc); err != nil {
			return err
		}
		v.Set(p)
		return nil
	}
	if s, ok := raw.(string); ok {
		if (v.Kind() == reflect.Slice && v.Type() != bytesType) || v.Kind() == reflect.Map {
			return setList(v, splitList(s, dc.sep))
		}
		return setString(v, s)
	}
	if isScalar(v.Type()) {
		rv := reflect.ValueOf(raw)
		if rv.Type().AssignableTo(v.Type()) {
			v.Set(rv)
			return nil
		}
		s, err := scalarString(raw)
		if err != nil {
			return err
		}
		return setString(v, s)
	}
	switch v.Kind() {
	case reflect.Slice:
		items, ok := raw.([]any)
		if !ok {
			return fmt.Errorf("expected a list, got %T", raw)
		}
		out := reflect.MakeSlice(v.Type(), len(items), len(items))
		for i, item := range items {
			if err := setDecoded(out.Index(i), item, dc); err != nil {
				return fmt.Errorf("[%d]: %w", i, err)
			}
		}
		v.Set(out)
		return nil
	case reflect.Map:
		m, ok := raw.(map[string]any)
		if !ok {
			return fmt.Errorf("expected a table, got %T", raw)
		}
		out := reflect.MakeMapWithSize(v.Type(), len(m))
		for _, k := range slices.Sorted(maps.Keys(m)) {
			kv := reflect.New(v.Type().Key()).Elem()
			if err := setString(kv, k); err != nil {
				return fmt.Errorf("key %q: %w", k, err)
			}
			vv := reflect.New(v.Type().Elem()).Elem()
			if err := setDecoded(vv, m[k], dc); err != nil {
				return fmt.Errorf("%s: %w", k, err)
			}
			out.SetMapIndex(kv, vv)
		}
		v.Set(out)
		return nil
	case reflect.Struct:
		m, ok := raw.(map[string]any)
		if !ok {
			return fmt.Errorf("expected a table, got %T", raw)
		}
		tbl, err := tableFor(v.Type(), dc.keyTag)
		if err != nil {
			return err
		}
		return errors.Join(assignTree(v, tbl, "", m, "", dc)...)
	default:
		return fmt.Errorf("cannot decode into %s", v.Type())
	}
}

func scalarString(raw any) (string, error) {
	switch x := raw.(type) {
	case bool:
		return strconv.FormatBool(x), nil
	case float64:
		return strconv.FormatFloat(x, 'f', -1, 64), nil
	case float32:
		return strconv.FormatFloat(float64(x), 'f', -1, 32), nil
	case int, int8, int16, int32, int64, uint, uint8, uint16, uint32, uint64:
		return fmt.Sprint(x), nil
	case encoding.TextMarshaler:
		b, err := x.MarshalText()
		return string(b), err
	case fmt.Stringer:
		return x.String(), nil
	default:
		return "", fmt.Errorf("expected a single value, got %T", raw)
	}
}

// assignTree assigns every key of m that names a field, recursing into
// sections. Errors name the key and src.
func assignTree(root reflect.Value, tbl *table, prefix string, m map[string]any, src string, dc decodeCtx) []error {
	var errs []error
	for _, k := range slices.Sorted(maps.Keys(m)) {
		val := m[k]
		full := k
		if prefix != "" {
			full = prefix + "." + k
		}
		if f, ok := tbl.byKey[full]; ok {
			fdc := dc
			fdc.sep = f.sep
			if err := setDecoded(fieldValue(root, f.index), val, fdc); err != nil {
				errs = append(errs, keyErr(full, src, err))
			}
			continue
		}
		if tbl.branches[full] {
			switch sub := val.(type) {
			case nil:
			case map[string]any:
				errs = append(errs, assignTree(root, tbl, full, sub, src, dc)...)
			default:
				errs = append(errs, keyErr(full, src, fmt.Errorf("expected a table, got %T", val)))
			}
			continue
		}
		if dc.strict {
			errs = append(errs, keyErr(full, src, errors.New("unknown key")))
		}
	}
	return errs
}

func keyErr(key, src string, err error) error {
	if src == "" {
		return fmt.Errorf("%s: %w", key, err)
	}
	return fmt.Errorf("%s: %s: %w", key, src, err)
}

// fieldValue walks index from root and allocates nil struct pointers on the
// way, so a leaf under a pointer section can be set.
func fieldValue(root reflect.Value, index []int) reflect.Value {
	v := root
	for _, i := range index {
		if v.Kind() == reflect.Pointer {
			if v.IsNil() {
				v.Set(reflect.New(v.Type().Elem()))
			}
			v = v.Elem()
		}
		v = v.Field(i)
	}
	return v
}

// normalize turns any map into map[string]any and any slice into []any, so
// unmarshal functions that produce map[any]any (yaml.v2) or typed slices
// (TOML arrays of tables) need no glue code.
func normalize(x any) any {
	switch t := x.(type) {
	case nil, string, bool, []byte:
		return x
	case map[string]any:
		out := make(map[string]any, len(t))
		for k, v := range t {
			out[k] = normalize(v)
		}
		return out
	case []any:
		out := make([]any, len(t))
		for i, v := range t {
			out[i] = normalize(v)
		}
		return out
	}
	rv := reflect.ValueOf(x)
	switch rv.Kind() {
	case reflect.Map:
		out := make(map[string]any, rv.Len())
		iter := rv.MapRange()
		for iter.Next() {
			out[fmt.Sprint(iter.Key().Interface())] = normalize(iter.Value().Interface())
		}
		return out
	case reflect.Slice, reflect.Array:
		out := make([]any, rv.Len())
		for i := range out {
			out[i] = normalize(rv.Index(i).Interface())
		}
		return out
	default:
		return x
	}
}

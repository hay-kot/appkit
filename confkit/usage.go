package confkit

import (
	"fmt"
	"io"
	"reflect"
	"strconv"
	"strings"
)

// Usage writes help text in the layout of urfave/cli: NAME, USAGE, a CONFIG
// section with the source order and config file, and OPTIONS grouped by the
// top-level sections of the struct. It is what Load prints for -help.
func (l *Loader[T]) Usage(w io.Writer) {
	if l.tbl == nil {
		_, _ = fmt.Fprintln(w, l.err)
		return
	}
	u := usage{s: &l.s, tbl: l.tbl}
	for _, ly := range l.s.layers {
		switch ly := ly.(type) {
		case *argsLayer:
			u.args = ly
		case *fileLayer:
			if u.file == nil || ly.pathFlag != "" {
				u.file = ly
			}
		case *envLayer:
			u.envs = append(u.envs, ly)
		}
	}
	u.write(w)
}

type usage struct {
	s    *settings
	tbl  *table
	args *argsLayer
	file *fileLayer
	envs []*envLayer
}

type usageLine struct{ left, right string }

type usageGroup struct {
	title string
	lines []usageLine
}

func (u usage) write(w io.Writer) {
	var b strings.Builder
	name := u.s.program
	if u.s.description != "" {
		name += " - " + u.s.description
	}
	fmt.Fprintf(&b, "NAME:\n   %s\n\nUSAGE:\n   %s", name, u.s.program)
	if u.args != nil {
		b.WriteString(" [options]")
	}
	b.WriteString("\n\nCONFIG:\n")
	for _, line := range u.configLines() {
		fmt.Fprintf(&b, "   %s\n", line)
	}

	groups := u.groups()
	width := 0
	for _, g := range groups {
		for _, ln := range g.lines {
			width = max(width, len(ln.left))
		}
	}
	b.WriteString("\nOPTIONS:\n")
	for i, g := range groups {
		if g.title != "" {
			fmt.Fprintf(&b, "\n   %s\n\n", g.title)
		} else if i > 0 {
			b.WriteString("\n")
		}
		for _, ln := range g.lines {
			fmt.Fprintf(&b, "   %s\n", strings.TrimRight(fmt.Sprintf("%-*s  %s", width, ln.left, ln.right), " "))
		}
	}
	_, _ = io.WriteString(w, b.String())
}

func (u usage) configLines() []string {
	names := make([]string, len(u.s.layers))
	for i, ly := range u.s.layers {
		names[i] = ly.sourceName()
	}
	lines := []string{"Sources, later wins: " + strings.Join(names, " < ")}
	if u.file == nil {
		return lines
	}
	var from []string
	if u.file.pathFlag != "" {
		if u.args != nil {
			from = append(from, "-"+u.file.pathFlag)
		}
		for _, e := range u.envs {
			from = append(from, "$"+u.file.envName(e.prefix))
		}
	}
	if u.file.resolve != nil {
		if cands, err := u.file.resolve(); err == nil && len(cands) > 0 {
			how := "the first that exists of "
			if u.file.merge {
				how = "every one that exists, merged, of "
			}
			from = append(from, how+strings.Join(cands, ", "))
		}
	}
	if len(from) > 0 {
		lines = append(lines, "File: "+joinOr(from))
	}
	if u.file.keyTag != "" {
		lines = append(lines, fmt.Sprintf("File keys follow the %s struct tags", u.file.keyTag))
	} else if u.args != nil {
		for _, f := range u.tbl.fields {
			if f.flag != "" && strings.Contains(f.key, ".") && strings.NewReplacer(".", "-", "_", "-").Replace(f.key) == f.flag {
				lines = append(lines, fmt.Sprintf("File keys are the flag names in snake_case, nested by section: -%s is %s", f.flag, f.key))
				break
			}
		}
	}
	return lines
}

// fileSections returns the file section of a field's group. With KeyTag it
// comes from the file layer's own table, matched by Go path.
func (u usage) fileSections() func(f *field) string {
	if u.file == nil || u.file.keyTag == "" || u.file.tbl == nil {
		return func(f *field) string { return f.catKey }
	}
	byPath := make(map[string]string, len(u.file.tbl.fields))
	for _, kf := range u.file.tbl.fields {
		byPath[kf.path] = kf.catKey
	}
	return func(f *field) string { return byPath[f.path] }
}

func joinOr(parts []string) string {
	if len(parts) == 1 {
		return parts[0]
	}
	return strings.Join(parts[:len(parts)-1], ", ") + " or " + parts[len(parts)-1]
}

func (u usage) groups() []usageGroup {
	top := usageGroup{}
	if u.args != nil {
		if u.file != nil && u.file.pathFlag != "" {
			right := "path to the config file"
			if u.file.merge {
				right = "path to a config file, can repeat"
			}
			var envs []string
			for _, e := range u.envs {
				envs = append(envs, "$"+u.file.envName(e.prefix))
			}
			top.lines = append(top.lines, usageLine{"-" + u.file.pathFlag + " string", joinNonEmpty(right, envList(envs))})
		}
		top.lines = append(top.lines, usageLine{"-help, -h", "show help"})
	}
	groups := []usageGroup{top}
	index := map[string]int{}
	fileCat := u.fileSections()
	for _, f := range u.tbl.fields {
		ln := u.line(f)
		if f.catKey == "" {
			groups[0].lines = append(groups[0].lines, ln)
			continue
		}
		title := f.catKey
		if u.args != nil {
			title = f.catFlag
			if cat := fileCat(f); cat != "" && cat != strings.ReplaceAll(f.catFlag, "-", "_") {
				title += " (file: " + cat + ")"
			}
		}
		i, ok := index[title]
		if !ok {
			i = len(groups)
			index[title] = i
			groups = append(groups, usageGroup{title: title})
		}
		groups[i].lines = append(groups[i].lines, ln)
	}
	if len(groups[0].lines) == 0 {
		groups = groups[1:]
	}
	return groups
}

func (u usage) line(f *field) usageLine {
	ph := placeholder(f)
	var left string
	switch {
	case f.fileOnly:
		return usageLine{f.key, joinNonEmpty(f.help, "(file only)")}
	case u.args != nil && f.flag != "":
		left = joinNonEmpty("-"+f.flag, ph)
		if f.short != "" {
			left += ", " + joinNonEmpty("-"+f.short, ph)
		}
	default:
		left = joinNonEmpty(f.key, ph)
	}
	var envs []string
	for _, e := range u.envs {
		for _, n := range f.env {
			envs = append(envs, "$"+n.full(e.prefix))
		}
	}
	return usageLine{left, joinNonEmpty(f.help, defaultText(f, ph), envList(envs))}
}

func envList(names []string) string {
	if len(names) == 0 {
		return ""
	}
	return "[" + strings.Join(names, ", ") + "]"
}

func joinNonEmpty(parts ...string) string {
	var out []string
	for _, p := range parts {
		if p != "" {
			out = append(out, p)
		}
	}
	return strings.Join(out, " ")
}

func placeholder(f *field) string {
	if f.secret {
		return "secret"
	}
	t := f.typ
	if f.list {
		if t.Kind() == reflect.Map {
			return "key:value"
		}
		t = t.Elem()
	}
	if t.Kind() == reflect.Pointer {
		t = t.Elem()
	}
	switch {
	case t == durationType:
		return "duration"
	case t == bytesType:
		return "string"
	case isTextUnmarshaler(t):
		return "value"
	}
	switch t.Kind() {
	case reflect.Bool:
		return ""
	case reflect.Int, reflect.Int8, reflect.Int16, reflect.Int32, reflect.Int64:
		return "int"
	case reflect.Uint, reflect.Uint8, reflect.Uint16, reflect.Uint32, reflect.Uint64:
		return "uint"
	case reflect.Float32, reflect.Float64:
		return "float"
	default:
		return "string"
	}
}

func defaultText(f *field, ph string) string {
	if !f.hasDef || f.def == "" {
		return ""
	}
	switch {
	case f.secret:
		return "(default: [redacted])"
	case ph == "":
		if b, _ := strconv.ParseBool(f.def); b {
			return "(default: true)"
		}
		return ""
	case ph == "string" || ph == "value" || ph == "key:value":
		return "(default: " + strconv.Quote(f.def) + ")"
	default:
		return "(default: " + f.def + ")"
	}
}

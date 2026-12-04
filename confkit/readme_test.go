package confkit_test

import (
	"go/ast"
	"go/parser"
	"go/token"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
)

// Agents learn the API from the package README and llmtxt.txt rather than
// from go doc, so an export missing there is effectively undiscoverable.
func TestDocsListExports(t *testing.T) {
	readme, err := os.ReadFile("README.md")
	if err != nil {
		t.Fatal(err)
	}
	llmtxt, err := os.ReadFile(filepath.Join("..", "llmtxt.txt"))
	if err != nil {
		t.Fatal(err)
	}
	section := llmtxtSection(t, string(llmtxt), "confkit")

	for _, name := range exportedNames(t) {
		re := regexp.MustCompile(`\b` + name + `\b`)
		if !re.Match(readme) {
			t.Errorf("confkit/README.md does not mention exported %s", name)
		}
		if !re.MatchString(section) {
			t.Errorf("llmtxt.txt confkit section does not mention exported %s", name)
		}
	}
}

func llmtxtSection(t *testing.T, doc, pkg string) string {
	t.Helper()
	_, rest, ok := strings.Cut(doc, "## Package: "+pkg+"\n")
	if !ok {
		t.Fatalf("llmtxt.txt has no %q section", pkg)
	}
	section, _, _ := strings.Cut(rest, "\n## Package: ")
	return section
}

// exportedNames returns the exported top-level funcs, types, vars and
// consts, plus exported methods, of the package's non-test files.
func exportedNames(t *testing.T) []string {
	t.Helper()
	entries, err := os.ReadDir(".")
	if err != nil {
		t.Fatal(err)
	}
	fset := token.NewFileSet()
	var names []string
	for _, e := range entries {
		if !strings.HasSuffix(e.Name(), ".go") || strings.HasSuffix(e.Name(), "_test.go") {
			continue
		}
		file, err := parser.ParseFile(fset, e.Name(), nil, 0)
		if err != nil {
			t.Fatal(err)
		}
		for _, decl := range file.Decls {
			names = append(names, declNames(decl)...)
		}
	}
	if len(names) == 0 {
		t.Fatal("found no exported names")
	}
	return names
}

func declNames(decl ast.Decl) []string {
	var names []string
	switch d := decl.(type) {
	case *ast.FuncDecl:
		if d.Name.IsExported() {
			names = append(names, d.Name.Name)
		}
	case *ast.GenDecl:
		for _, spec := range d.Specs {
			switch s := spec.(type) {
			case *ast.TypeSpec:
				if s.Name.IsExported() {
					names = append(names, s.Name.Name)
				}
			case *ast.ValueSpec:
				for _, n := range s.Names {
					if n.IsExported() {
						names = append(names, n.Name)
					}
				}
			}
		}
	}
	return names
}

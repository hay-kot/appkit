package appkit

import (
	"go/ast"
	"go/parser"
	"go/token"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"
)

// Agents and readers learn each package from its README and examples, not
// from go doc, so a package without a README, or an export missing from it,
// is effectively undiscoverable.

// docsExempt lists packages that have no README yet, with the reason. The
// check fails once the README exists, so the entry gets removed.
var docsExempt = map[string]string{
	"httpclient": "PR #6 rewrites the package and adds its README and examples (approval #70)",
}

// interfaceMethods are methods that satisfy standard interfaces. A README
// does not need to name them.
var interfaceMethods = []string{
	"Error", "String", "Unwrap", "Is", "As", "Format", "GoString",
	"MarshalText", "UnmarshalText", "MarshalJSON", "UnmarshalJSON", "LogValue",
}

func TestPackageDocs(t *testing.T) {
	rootReadme := readFile(t, "README.md")
	llmtxt := readFile(t, "llmtxt.txt")

	for _, pkg := range packages(t) {
		t.Run(pkg, func(t *testing.T) {
			if !strings.Contains(rootReadme, "`github.com/hay-kot/appkit/"+pkg+"`") {
				t.Errorf("README.md package table does not list %s", pkg)
			}
			if !regexp.MustCompile(`\b` + pkg + `\b`).MatchString(llmtxt) {
				t.Errorf("llmtxt.txt does not list %s", pkg)
			}

			readme, err := os.ReadFile(filepath.Join(pkg, "README.md"))
			if reason, ok := docsExempt[pkg]; ok {
				if err == nil {
					t.Errorf("%s/README.md exists: remove %s from docsExempt (%s)", pkg, pkg, reason)
				}
				return
			}
			if err != nil {
				t.Fatalf("%s has no README.md: %v", pkg, err)
			}
			link := pkg + "/README.md"
			if !strings.Contains(rootReadme, "./"+link) {
				t.Errorf("README.md does not link ./%s", link)
			}
			if !strings.Contains(llmtxt, link) {
				t.Errorf("llmtxt.txt does not link %s", link)
			}
			for _, name := range exportedNames(t, pkg) {
				if !regexp.MustCompile(`\b` + name + `\b`).Match(readme) {
					t.Errorf("%s/README.md does not mention exported %s", pkg, name)
				}
			}
		})
	}
}

func readFile(t *testing.T, path string) string {
	t.Helper()
	b, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

// packages returns the top-level directories that hold Go source files.
func packages(t *testing.T) []string {
	t.Helper()
	entries, err := os.ReadDir(".")
	if err != nil {
		t.Fatal(err)
	}
	var pkgs []string
	for _, e := range entries {
		if !e.IsDir() || strings.HasPrefix(e.Name(), ".") {
			continue
		}
		if len(sourceFiles(t, e.Name())) > 0 {
			pkgs = append(pkgs, e.Name())
		}
	}
	if len(pkgs) == 0 {
		t.Fatal("found no packages")
	}
	return pkgs
}

func sourceFiles(t *testing.T, dir string) []string {
	t.Helper()
	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	var files []string
	for _, e := range entries {
		if strings.HasSuffix(e.Name(), ".go") && !strings.HasSuffix(e.Name(), "_test.go") {
			files = append(files, filepath.Join(dir, e.Name()))
		}
	}
	return files
}

// exportedNames returns the exported top-level funcs, types, vars and
// consts of dir, plus the exported methods of exported types, except
// methods in interfaceMethods.
func exportedNames(t *testing.T, dir string) []string {
	t.Helper()
	fset := token.NewFileSet()
	var names []string
	for _, path := range sourceFiles(t, dir) {
		file, err := parser.ParseFile(fset, path, nil, 0)
		if err != nil {
			t.Fatal(err)
		}
		for _, decl := range file.Decls {
			names = append(names, declNames(decl)...)
		}
	}
	return names
}

func declNames(decl ast.Decl) []string {
	var names []string
	switch d := decl.(type) {
	case *ast.FuncDecl:
		if !d.Name.IsExported() {
			return nil
		}
		if d.Recv != nil && (!ast.IsExported(receiverType(d.Recv)) || slices.Contains(interfaceMethods, d.Name.Name)) {
			return nil
		}
		names = append(names, d.Name.Name)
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

// receiverType returns the base type name of a method receiver, such as
// Loader for (l *Loader[T]).
func receiverType(recv *ast.FieldList) string {
	expr := recv.List[0].Type
	for {
		switch e := expr.(type) {
		case *ast.StarExpr:
			expr = e.X
		case *ast.IndexExpr:
			expr = e.X
		case *ast.IndexListExpr:
			expr = e.X
		case *ast.Ident:
			return e.Name
		default:
			return ""
		}
	}
}

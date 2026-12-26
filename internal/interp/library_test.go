package interp

import (
	"io"
	"testing"

	"github.com/venerons/loch/internal/ast"
	"github.com/venerons/loch/internal/loader"
	"github.com/venerons/loch/internal/parser"
	"github.com/venerons/loch/internal/stdlib"
)

// TestLibrary verifies that the functions declared without a body by the
// standard library are exactly those implemented in Go. It also verifies that a
// program can import all the modules with "import .", without conflicts between
// them or with the predeclared names.
func TestLibrary(t *testing.T) {
	in := New(io.Discard)
	exporters := make(map[string]string) // the module that exports each name
	for _, path := range stdlib.Paths() {
		tree, err := parser.Parse("main.loch", `import m "`+path+`"`)
		if err != nil {
			t.Fatal(err)
		}
		program, err := loader.New().LoadImports(tree, "")
		if err != nil {
			t.Fatal(err)
		}
		for _, mistake := range check(program, true) {
			t.Error(mistake)
		}

		module := program.Imports[path].File
		for _, name := range module.ExportedNames() {
			if other := exporters[name]; other != "" {
				t.Errorf("both %s and %s export %s", other, path, name)
			}
			if in.predeclared.get(name) != nil {
				t.Errorf("%s exports %s, which is a predeclared name", path, name)
			}
			exporters[name] = path
		}

		implemented := make(map[string]bool)
		for name := range in.libraryFunctions[path] {
			implemented[name] = true
		}
		for name := range in.fixedFunctions[path] {
			if implemented[name] {
				t.Errorf("%s of %s is implemented twice", name, path)
			}
			implemented[name] = true
		}
		declared := make(map[string]bool)
		for _, statement := range module.Statements {
			name := ""
			switch n := statement.(type) {
			case *ast.FunctionDecl:
				if n.Function.Body == nil {
					name = n.Name
				}
			case *ast.MethodDecl:
				if n.Function.Body == nil {
					name = n.Static.Name + "." + n.Name
				}
			}
			if name != "" {
				declared[name] = true
				if !implemented[name] {
					t.Errorf("%s: %s is not implemented", statement.Pos(), name)
				}
			}
		}
		for name := range implemented {
			if !declared[name] {
				t.Errorf("%s does not declare %s, which is implemented", path, name)
			}
		}
	}
	for path := range in.libraryFunctions {
		if _, ok := stdlib.Source(path); !ok {
			t.Errorf("there is no source file for %s", path)
		}
	}
}

package resolver

import (
	"fmt"
	"strings"
	"testing"

	"github.com/venerons/loch/internal/ast"
	"github.com/venerons/loch/internal/checker"
	"github.com/venerons/loch/internal/loader"
	"github.com/venerons/loch/internal/parser"
)

// TestResolve verifies the location of the last name used in the body of a
// function f, not considering the functions that are called, and the frame of
// the function to which it belongs.
func TestResolve(t *testing.T) {
	tests := []struct{ name, body, want string }{
		{"parameter", "g(a)", "local 0, frame of 2"},
		{"variable", "var x = 1; g(x)", "local 2, frame of 3"},
		{"module", "g(m)", "global 1, frame of 2"},
		{"module variable declared later", "g(later)", "global 2, frame of 2"},
		{"imported", "g(imported)", "global 0, frame of 2"},
		{"predeclared", "g(println)", "predeclared 1, frame of 2"},
		{"hidden by the module", "g(nil)", "global 3, frame of 2"},
		{"type", "g(T)", "none, frame of 2"},
		{"blank", "_ = 1", "none, frame of 2"},
		{"index used again", "{ var x, y = 1, 2 }; { var z = 3; g(z) }", "local 2, frame of 4"},
		{"shadowed", "{ var a = 1; g(a) }", "local 2, frame of 3"},
		{"no longer shadowed", "{ var a = 1 }; g(a)", "local 0, frame of 3"},
		{"in its own value", "{ var a = a + 1 }", "local 0, frame of 3"},
		{"assigned again", "x := 1; x, y := 2, 3; g(x)", "local 2, frame of 4"},
		{"captured", "g(fn () { g(a) }); g(a)", "cell 0, frame of 2 with cells"},
		{"used by a function", "g(fn () { g(b) })", "captured 0 (cell 1), frame of 0"},
		{"captured twice", "g(fn () { g(a); g(b); g(a) })", "captured 0 (cell 0, cell 1), frame of 0"},
		{"through a function", "g(fn (x) { g(fn () { g(b) }) })", "captured 0 (captured 0), frame of 0"},
		{"declared after the function", "var h = fn () { g(later) }; var later = 1", "global 2, frame of 0"},
		{"recursive function", "fn h() { g(h) }", "captured 0 (cell 2), frame of 0"},
		{"loop", "for i := 0; i < 1; i++ { g(i) }", "local 2, frame of 3"},
		{"optional chain", "a?.b.c(a)", "local 0, frame of 3"},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			source := "var m = 1\nfn f(a, b) {\n" + test.body + "\n}\nvar later, nil = 2, 3\ntype T int\n"
			file := parse(t, source)
			module, predeclared := NewNames(), NewNames()
			module.Add("imported")
			module.Add("m")
			module.Add("later")
			module.Add("nil")
			predeclared.Add("nil")
			predeclared.Add("println")
			Resolve(file, module, predeclared)

			function := file.Statements[1].(*ast.FunctionDecl).Function
			name, function := lastName(function)
			if got := describe(name.Location, function); got != test.want {
				t.Errorf("got  %s\nwant %s", got, test.want)
			}
		})
	}
}

// parse returns the syntax tree of a program, with the types found by the
// checker. The mistakes it reports are not important here, such as the names
// that do not exist.
func parse(t *testing.T, source string) *ast.File {
	t.Helper()
	file, err := parser.Parse("test.loch", source)
	if err != nil {
		t.Fatal(err)
	}
	checker.New().Check(&loader.Module{File: file})
	return file
}

// lastName returns the last name in the body of a function, or in the functions
// that it contains, and the function to which it belongs.
func lastName(function *ast.FunctionLit) (name *ast.Ident, owner *ast.FunctionLit) {
	var visit func(node ast.Node, inside *ast.FunctionLit)
	visitExprs := func(list []ast.Expr, inside *ast.FunctionLit) {
		for _, expr := range list {
			visit(expr, inside)
		}
	}
	visit = func(node ast.Node, inside *ast.FunctionLit) {
		switch n := node.(type) {
		case *ast.Ident:
			name, owner = n, inside
		case *ast.FunctionLit:
			visit(n.Body, n)
		case *ast.FunctionDecl:
			visit(n.Function, inside)
		case *ast.Block:
			for _, statement := range n.Statements {
				visit(statement, inside)
			}
		case *ast.ExprStmt:
			visit(n.Expr, inside)
		case *ast.Assignment:
			visitExprs(n.Targets, inside)
		case *ast.VarDecl:
			visitExprs(n.Values, inside)
		case *ast.For:
			visit(n.Body, inside)
		case *ast.Binary:
			visit(n.Left, inside)
		case *ast.Call:
			visitExprs(n.Arguments, inside)
		case *ast.OptionalChain:
			visit(n.Rest, inside)
		}
	}
	visit(function, nil)
	return name, owner
}

func describe(location *ast.Location, function *ast.FunctionLit) string {
	text := "none"
	if location != nil {
		text = position(location)
		if location.Kind == ast.Captured {
			var captured []string
			for _, variable := range function.Captured {
				captured = append(captured, position(variable))
			}
			text += " (" + strings.Join(captured, ", ") + ")"
		}
	}
	text += fmt.Sprintf(", frame of %d", function.Frame.Size)
	if function.Frame.HasCells {
		text += " with cells"
	}
	return text
}

func position(location *ast.Location) string {
	kinds := []string{"local", "cell", "captured", "global", "predeclared"}
	return fmt.Sprintf("%s %d", kinds[location.Kind], location.Index)
}

// TestRenewed verifies which variables each iteration of a loop must have for
// itself.
func TestRenewed(t *testing.T) {
	const source = "fn f() { for i, j, k := 0, 1, 2; i < 1; i++ { var x = 1; g(fn () { g(j + x) }) } }"
	file := parse(t, source)
	Resolve(file, NewNames(), NewNames())
	loop := file.Statements[0].(*ast.FunctionDecl).Function.Body.Statements[0].(*ast.For)
	if len(loop.Renewed) != 1 || position(loop.Renewed[0]) != "cell 1" {
		t.Errorf("got %d variables, the first one is %v", len(loop.Renewed), loop.Renewed)
	}
}

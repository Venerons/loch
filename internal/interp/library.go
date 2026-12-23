package interp

import (
	"github.com/venerons/loch/internal/ast"
	"github.com/venerons/loch/internal/token"
)

// library returns the bodies of the functions that the standard library declares
// without one, by module and name. See the package stdlib.
func (in *Interpreter) library() map[string]map[string]nativeFunction {
	return map[string]map[string]nativeFunction{
		"std/arrays":  in.arrayFunctions(),
		"std/fmt":     in.formatFunctions(),
		"std/io":      in.ioFunctions(),
		"std/json":    in.jsonFunctions(),
		"std/math":    in.mathFunctions(),
		"std/os":      in.osFunctions(),
		"std/strings": in.stringFunctions(),
		"std/time":    in.timeFunctions(),
	}
}

// libraryFunction returns the function declared without a body by a module of
// the standard library.
func (in *Interpreter) libraryFunction(n *ast.FunctionDecl) *Function {
	// The name of the file is the path of the module: see the package loader.
	native := in.libraryFunctions[n.Pos().File][n.Name]
	if native == nil {
		panic("the function " + n.Name + " of " + n.Pos().File + " has no body")
	}
	return &Function{name: n.Name, typ: n.Function.Static, native: native}
}

func (in *Interpreter) timeFunctions() map[string]nativeFunction {
	return map[string]nativeFunction{
		"sleep": func(pos token.Position, arguments []Value) []Value {
			in.wakeAfter(arguments[0].asFloat())
			in.suspend(pos)
			return nil
		},
	}
}

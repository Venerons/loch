package interp

import (
	"slices"

	"github.com/venerons/loch/internal/ast"
	"github.com/venerons/loch/internal/token"
)

// library returns the bodies of the functions that the standard library declares
// without one, by module and name. See the package stdlib.
func (in *Interpreter) library() map[string]map[string]nativeFunction {
	return map[string]map[string]nativeFunction{
		"std/arrays":  in.arrayFunctions(),
		"std/cli":     in.cliFunctions(),
		"std/fmt":     in.formatFunctions(),
		"std/io":      in.ioFunctions(),
		"std/json":    in.jsonFunctions(),
		"std/math":    in.mathFunctions(),
		"std/os":      in.osFunctions(),
		"std/random":  in.randomFunctions(),
		"std/strings": in.stringFunctions(),
		"std/time":    in.timeFunctions(),
	}
}

// libraryFunction returns the body of a function that a module of the standard
// library declares without one. For a method, the name is "Type.method".
func (in *Interpreter) libraryFunction(declaration token.Position, name string) nativeFunction {
	// The name of the file is the path of the module: see the package loader.
	native := in.libraryFunctions[declaration.File][name]
	if native == nil {
		panic("the function " + name + " of " + declaration.File + " has no body")
	}
	return native
}

// libraryMethod returns a method declared without a body by a module of the
// standard library. Its Go function receives the receiver as the first argument.
func (in *Interpreter) libraryMethod(name string, n *ast.MethodDecl) *Function {
	native := in.libraryFunction(n.Pos(), name)
	return &Function{name: name, typ: n.Function.Static, native: func(pos token.Position, arguments []Value) []Value {
		return native(pos, slices.Concat([]Value{in.current.native.receiver}, arguments))
	}}
}

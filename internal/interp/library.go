package interp

import (
	"slices"

	"github.com/venerons/loch/internal/ast"
	"github.com/venerons/loch/internal/token"
	"github.com/venerons/loch/internal/types"
)

// fixedFunction is a function implemented in Go that has at most three arguments,
// and at most one result. The arguments have already been verified: those that
// the function does not have are nil. The result is ignored if its type has none.
//
// Unlike a nativeFunction, it can be called without creating slices for the
// arguments and the results, which often takes longer than the function itself:
// see directCall. It cannot use Interpreter.resultType, because the interpreter
// does not record that it has been called.
type fixedFunction func(pos token.Position, first, second, third Value) Value

// native returns the same function in the form used when it is a value, or when
// it is not known in advance which function is called. The type is its own.
func (function fixedFunction) native(t *types.Type) nativeFunction {
	hasResult := len(t.Results) > 0
	return func(pos token.Position, arguments []Value) []Value {
		var all [3]Value
		copy(all[:], arguments)
		result := function(pos, all[0], all[1], all[2])
		if !hasResult {
			return nil
		}
		return []Value{result}
	}
}

// fixedLibrary returns the predeclared functions and those of the standard library
// that are fixed, by module and name. The module of the predeclared ones is empty.
func (in *Interpreter) fixedLibrary() map[string]map[string]fixedFunction {
	return map[string]map[string]fixedFunction{
		"":            in.fixedPredeclared(),
		"std/arrays":  in.fixedArrayFunctions(),
		"std/fmt":     formatFunctions(),
		"std/math":    in.mathFunctions(),
		"std/os":      pathFunctions(),
		"std/random":  in.randomFunctions(),
		"std/strings": in.fixedStringFunctions(),
	}
}

// library returns the other functions that the standard library declares without a
// body, by module and name. See the package stdlib.
func (in *Interpreter) library() map[string]map[string]nativeFunction {
	return map[string]map[string]nativeFunction{
		"std/arrays":  in.arrayFunctions(),
		"std/cli":     in.cliFunctions(),
		"std/io":      in.ioFunctions(),
		"std/json":    in.jsonFunctions(),
		"std/os":      in.osFunctions(),
		"std/strings": in.stringFunctions(),
		"std/time":    in.timeFunctions(),
	}
}

// libraryFunction returns the body of a function of the given type that a module
// of the standard library declares without one. For a method, the name is
// "Type.method".
func (in *Interpreter) libraryFunction(declaration token.Position, name string, t *types.Type) nativeFunction {
	// The name of the file is the path of the module: see the package loader.
	if function := in.fixedFunctions[declaration.File][name]; function != nil {
		return function.native(t)
	}
	native := in.libraryFunctions[declaration.File][name]
	if native == nil {
		panic("the function " + name + " of " + declaration.File + " has no body")
	}
	return native
}

// libraryMethod returns a method declared without a body by a module of the
// standard library. Its Go function receives the receiver as the first argument.
func (in *Interpreter) libraryMethod(name string, n *ast.MethodDecl) *Function {
	native := in.libraryFunction(n.Pos(), name, n.Function.Static)
	return &Function{name: name, typ: n.Function.Static, native: func(pos token.Position, arguments []Value) []Value {
		return native(pos, slices.Concat([]Value{in.current.native.receiver}, arguments))
	}}
}

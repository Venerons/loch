// Package jit translates some functions to machine code.
//
// This is a prototype. It only compiles the functions whose variables, parameters
// and result are of type int, float or bool, and which only use arithmetic, conditions,
// loops and calls to other functions of the same kind. For the others, Compile
// returns an error that tells why, and the interpreter executes them as usual.
//
// The types are those found by the checker, so the generated code never needs to
// verify them, as the compilers for dynamic languages do. Moreover, since these
// functions have no side effects, the generated code does not handle errors. If
// something goes wrong, such as a division by zero, it gives up: the interpreter
// executes the call again from its beginning, and finds the same error, which it
// can describe with a stack trace.
package jit

import (
	"github.com/venerons/loch/internal/ast"
	"github.com/venerons/loch/internal/types"
)

// Function is a function to be compiled.
type Function struct {
	Literal *ast.FunctionLit
	// Callee returns the function that a global name denotes, or nil if it is not
	// certain: the generated code calls it directly.
	Callee func(location *ast.Location) *Function
}

// Code is a compiled function.
type Code struct {
	entry      uintptr
	Parameters int
	Result     *types.Type
	Size       int // in bytes, including the functions compiled with it
}

// maxParameters is the number of arguments passed in registers.
const maxParameters = 8

// unsupported is the error for a function that cannot be compiled.
type unsupported string

func (u unsupported) Error() string { return "not compiled: " + string(u) }

func isScalar(t *types.Type) bool {
	return t == types.IntType || t == types.FloatType || t == types.BoolType
}

// Package jit translates some functions to machine code.
//
// This is a prototype. It only compiles the functions whose variables, parameters
// and result are of type int, float or bool, and which only use arithmetic,
// conditions, loops and calls to other functions of the same kind. They can also
// read arrays of these types, or of other such arrays, but not modify or create
// them. For the other functions, Compile returns an error that tells why, and the
// interpreter executes them as usual.
//
// The types are those found by the checker, so the generated code never needs to
// verify them, as the compilers for dynamic languages do. Moreover, since these
// functions have no side effects, the generated code does not handle errors. If
// something goes wrong, such as a division by zero, it gives up: the interpreter
// executes the call again from its beginning, and finds the same error, which it
// can describe with a stack trace.
//
// The generated code refers to arrays by their address, in registers and on a stack
// that the garbage collector does not know. This is safe because it only reaches
// them from its arguments, which the caller must keep alive, and nothing can modify
// the arrays in the meantime: the code itself does not, and the other tasks wait
// for it. Go never moves the objects that are not on the stack of a goroutine.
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

// Layout tells where the interpreter keeps the elements of an array. All the numbers
// are distances in bytes.
type Layout struct {
	Numbers   uint32 // from the array to the slice of elements, if they are scalars
	Values    uint32 // from the array to the slice of the other elements
	ValueSize uint32 // of each of the latter
	Reference uint32 // from one of them to the address of the array that it contains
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

// isArray reports whether a type is an array that the generated code can read. The
// declared types are excluded, because they can have metamethods.
func isArray(t *types.Type) bool {
	return t.Kind == types.Array && t.Name == "" && (isScalar(t.Element) || isArray(t.Element))
}

func isSupported(t *types.Type) bool { return isScalar(t) || isArray(t) }

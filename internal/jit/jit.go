// Package jit translates some functions and loops to machine code.
//
// This is a prototype. It only compiles the functions whose variables, parameters
// and result are of type int, float or bool, and which only use arithmetic,
// conditions, loops and calls to other functions of the same kind. They can also
// use structs and arrays, whose fields and elements can in turn be structs and
// arrays, and assign the fields and elements of the three basic types. They cannot
// create structs and arrays, change the length of an array, or replace a struct or
// an array in another one. For the other functions, Compile returns an error that tells why, and the
// interpreter executes them as usual.
//
// The loops of those functions can still be compiled by themselves. The generated
// code executes the iterations that remain, so the interpreter can begin a loop and
// switch to it later: it receives the variables declared outside the loop, and
// returns those that the loop has assigned.
//
// The types are those found by the checker, so the generated code never needs to
// verify them, as the compilers for dynamic languages do.
//
// The generated code does not handle errors, such as a division by zero: it leaves
// them to the interpreter, which can describe them with a stack trace. If it has
// no side effects, it gives up: the interpreter executes the call again from its
// beginning, or the same iterations of a loop, and finds the same error.
//
// This would be wrong for code that has already modified an object. In this case,
// each statement verifies everything before its first side effect. If something is
// wrong, the code returns the values of all the variables, and tells which
// statement or expression has failed: the interpreter executes only that one, which
// throws the exception. Such code cannot call other functions, and be called by
// them, because their variables would also be necessary.
//
// The generated code refers to objects by their address, in registers and on a stack
// that the garbage collector does not know. This is safe because it only reaches
// them from the values it receives, which the caller must keep alive, and nothing
// can replace a reference or change the length of an array in the meantime: the code
// itself does not, and the other tasks wait for it. Go never moves the objects that are not on the stack of a goroutine.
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

// Loop is a loop to be compiled, without what is executed before its first
// iteration.
type Loop struct {
	Statement ast.Stmt    // an *ast.For or an *ast.ForIn
	Array     *types.Type // the type of the array on which an *ast.ForIn iterates, or nil
	Callee    func(location *ast.Location) *Function
}

// Variable is a variable of the function that contains a loop.
type Variable struct {
	Index int // see ast.Location
	Type  *types.Type
}

// Layout tells where the interpreter keeps the elements of an array and the fields
// of a struct. All the numbers are distances in bytes.
type Layout struct {
	Numbers uint32 // from an array to the slice of its elements, if they are scalars
	Values  uint32 // from an array to the slice of the other elements
	Fields  uint32 // from a struct to the slice of its fields

	// The last two slices contain values of this size, each of which contains the
	// data of a scalar or the address of an object.
	ValueSize uint32
	Bits      uint32 // from a value to its data
	Reference uint32 // from a value to the address
}

// Code is a compiled function or loop.
type Code struct {
	entry uintptr
	Size  int // in bytes, including the functions compiled with it

	// For a function:
	Parameters int
	Result     *types.Type

	// For a loop, the arguments are the state of the iteration, followed by the
	// variables in Inputs. The state consists of two values: the first and the last
	// number that remain for a range, the array and the next index for an array. An
	// *ast.For has none. The results are the variables in Outputs.
	Inputs, Outputs []Variable

	// Failures describes the errors that can happen, if the code modifies arrays.
	Failures []Failure
}

// Failure is a point of the code where an error can happen.
type Failure struct {
	Node      ast.Node   // the statement or expression that the interpreter must execute
	Variables []Variable // their values are the results of the call
}

// Outcome is how a call to the generated code ended.
type Outcome int

const (
	Finished Outcome = iota
	GaveUp           // it has done nothing, and the interpreter must take its place
	Failed           // see Machine.Failure
)

// maxParameters is the number of arguments passed in registers.
const maxParameters = 8

// maxValues is the number of values that the generated code and Go can exchange,
// which is at least that of the registers for variables.
const maxValues = 32

// unsupported is the error for a function that cannot be compiled.
type unsupported string

func (u unsupported) Error() string { return "not compiled: " + string(u) }

func isScalar(t *types.Type) bool {
	return t == types.IntType || t == types.FloatType || t == types.BoolType
}

// isArray reports whether a type is an array that the generated code can use. The
// declared types are excluded, because they can have metamethods.
func isArray(t *types.Type) bool {
	return t.Kind == types.Array && t.Name == "" && isSupported(t.Element)
}

// isStruct is like isArray. Some of the fields may have a type that is not
// supported: it only matters if they are used. In a generic function, the actual
// type of a struct can be unknown.
func isStruct(t *types.Type) bool { return t.Kind == types.Struct && !t.HasParameters() }

func isSupported(t *types.Type) bool { return isScalar(t) || isArray(t) || isStruct(t) }

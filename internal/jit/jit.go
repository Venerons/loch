// Package jit translates some functions and loops to machine code.
//
// This is a prototype. It only compiles the functions whose variables, parameters
// and result are of type int, float or bool, or structs and arrays, whose fields and
// elements can in turn be structs and arrays. All the structs and arrays can be nil.
// The functions can use arithmetic, conditions, loops and calls to other functions and
// methods of the same kind, create structs, assign the fields and elements of the three
// basic types, and add such elements to an array with push. They cannot create arrays, or
// replace a struct or an array in another one. For the other functions, Compile returns
// an error that tells why, and the interpreter executes them as usual.
//
// The loops of those functions can still be compiled by themselves. The generated
// code executes the iterations that remain, so the interpreter can begin a loop and
// switch to it later: it receives the variables declared outside the loop, and
// returns those that the loop has assigned.
//
// The types are those found by the checker, so the generated code never needs to
// verify them, as the compilers for dynamic languages do. In the same way, the checker
// guarantees that a value of type ?T is not nil where the program uses it as a T.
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
// throws the exception. If this happens in a function called by the generated code,
// each caller returns immediately after recording where the call is, so that the
// interpreter knows the whole stack. A statement that calls a function that modifies
// objects cannot be executed again: it is not compiled if it can still fail after
// the call.
//
// The generated code refers to objects by their address, in registers and on a stack
// that the garbage collector does not know. This is safe for the objects that it
// reaches from the values it receives, which the caller must keep alive, because nothing
// can replace a reference in the meantime: the code itself does not, and the other
// tasks wait for it. The structs that it creates need more care: see
// references_arm64.go. Go never moves the objects that are not on the stack of a
// goroutine. Only the elements of an array can move, when it becomes longer: their
// address is read again whenever they are used.
package jit

import (
	"slices"
	"unsafe"

	"github.com/venerons/loch/internal/ast"
	"github.com/venerons/loch/internal/types"
)

// Function is a function to be compiled.
type Function struct {
	Literal *ast.FunctionLit
	// Callee returns the function that a global name denotes, or nil if it is not
	// certain: the generated code calls it directly.
	Callee func(location *ast.Location) *Function
	// Method returns a method declared for a type, or nil if it cannot be compiled.
	Method func(t *types.Type, name string) *Function
	// Origin is what the interpreter needs to recognize the function.
	Origin any
}

// parameters returns the types of the parameters, including the receiver of a
// method.
func (f *Function) parameters() []*types.Type {
	list := f.Literal.Static.Parameters
	if len(f.Literal.Parameters) == len(list)+1 {
		return slices.Concat([]*types.Type{f.Literal.Parameters[0].Static}, list)
	}
	return list
}

// Loop is a loop to be compiled, without what is executed before its first
// iteration.
type Loop struct {
	Statement ast.Stmt    // an *ast.For or an *ast.ForIn
	Array     *types.Type // the type of the array on which an *ast.ForIn iterates, or nil
	Function  *Function   // the one that contains the loop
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
	Type      uint32 // from a value to the address of its type
	Bits      uint32 // to its data
	Kind      uint32 // to the word that tells what the address refers to
	Reference uint32 // to the address
}

// Allocator is what the generated code needs from Go to create objects.
type Allocator interface {
	// Grow makes room for at least another element in the array with this address.
	Grow(array uint64)
	// Create fills the list with new structs of the same type. The fields already have their types, and only the data or the
	// addresses are missing, except those with a type that Supports refuses: they are
	// nil.
	Create(t *types.Type, list []unsafe.Pointer)
}

// Code is a compiled function or loop.
type Code struct {
	entry uintptr
	Size  int // in bytes, including the functions compiled with it

	// For a function:
	Parameters []*types.Type
	Result     *types.Type // nil if there is none

	// For a loop, the arguments are the state of the iteration, followed by the
	// variables in Inputs. The state consists of two values: the first and the last
	// number that remain for a range, the array and the next index for an array. An
	// *ast.For has none. The results are the variables in Outputs.
	Inputs, Outputs []Variable

	// failures describes the errors that can happen, if the code modifies objects,
	// and the calls to functions where they can happen.
	failures []failurePoint
}

type failurePoint struct {
	node      ast.Node   // to be executed by the interpreter, or the call
	callee    *Function  // nil if it is not a call
	variables []Variable // for a call, only if it is in a loop compiled by itself
}

// Failure describes an error that has happened.
type Failure struct {
	// Calls contains the calls being executed, from the outermost one, not counting
	// that of the function called by Go.
	Calls []FailedCall
	// Outer contains the variables of the function that contains the loop, if there
	// are calls. They are not necessary for a function, which has been abandoned.
	Outer []Result
	// Node is the statement or expression that the interpreter must execute, in the
	// innermost function, after giving these values to its variables. It is nil if
	// the innermost call has not begun, because there are too many.
	Node      ast.Node
	Variables []Result
}

// FailedCall is a call to a function that has been abandoned.
type FailedCall struct {
	Node   ast.Node
	Callee *Function
}

// Result is the value of a variable, as Machine.Result returns it.
type Result struct {
	Variable
	Bits uint64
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
	return t.Kind == types.Array && t.Name == "" && Supports(t.Element)
}

// isStruct is like isArray. Some of the fields may have a type that is not
// supported: it only matters if they are used. In a generic function, the actual
// type of a struct can be unknown.
func isStruct(t *types.Type) bool { return t.Kind == types.Struct && !t.HasParameters() }

// isReference reports whether the generated code represents the values of a type with
// the address of an object, which is 0 for nil.
func isReference(t *types.Type) bool {
	t = withoutNil(t)
	return isArray(t) || isStruct(t)
}

// withoutNil returns T if a type is ?T, where T is an array or a struct. The other
// optional types are not supported: nil would need another register.
func withoutNil(t *types.Type) *types.Type {
	if t.Kind == types.Optional && (isArray(t.Element) || isStruct(t.Element)) {
		return t.Element
	}
	return t
}

// Supports reports whether the generated code can use the values of a type.
func Supports(t *types.Type) bool { return isScalar(t) || isReference(t) }

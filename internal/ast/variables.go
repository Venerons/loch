package ast

import "github.com/venerons/loch/internal/types"

// Location tells where the value of a variable is while the program is
// executed. The package resolver finds it for each name before the execution,
// so that the interpreter never looks for variables by name.
//
// All the uses of a variable in the function that declares it share the same
// Location. When the resolver finds that the variable is also used by an inner
// function, it only has to change that one.
type Location struct {
	Kind  LocationKind
	Index int
	// Static is the type of the variable. It is nil for the names that this
	// module does not declare.
	Static *types.Type
}

// LocationKind is the place that the index of a Location refers to.
type LocationKind uint8

const (
	// Local is a variable of the function being executed, used only by it. It
	// is in the frame of the call, and ceases to exist with it.
	Local LocationKind = iota
	// Cell is a variable of the function being executed that is also used by
	// functions created inside it. They can be called after this one has ended,
	// so the variable has a memory cell of its own, which the frame refers to.
	Cell
	// Captured is a variable of an enclosing function. The function being
	// executed has received its cell when it was created. The index is that of
	// FunctionLit.Captured.
	Captured
	// Global is a name declared at the top level of the module, or imported.
	Global
	// Predeclared is a name such as nil or println.
	Predeclared
)

// Frame tells how much space the variables of a function need, or those in the
// blocks of the top level of a module.
type Frame struct {
	Size     int  // the indexes of the variables are less than Size
	HasCells bool // some of them are of the kind Cell
}

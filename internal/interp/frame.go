package interp

import (
	"github.com/venerons/loch/internal/ast"
	"github.com/venerons/loch/internal/resolver"
	"github.com/venerons/loch/internal/types"
)

// variable is a storage location.
type variable struct {
	value Value
	typ   *types.Type // the values stored in the variable must conform to it

	// module is set for the names of the imported modules, which are not really
	// variables.
	module *Module

	predeclared bool // it is a predeclared name, and not a variable of a module
}

// frame contains the variables of a function call, or those in the blocks of
// the top level of a module. The package resolver has decided where each
// variable is: see ast.Location.
type frame struct {
	locals []variable
	// cells contains the variables that are also used by the functions created
	// during the call, which can outlive the frame. It is nil if there are none.
	// Each execution of a declaration creates a new cell, so that, for example,
	// each iteration of a loop has its own variables.
	cells []*variable
	// captured contains the variables of the enclosing functions.
	captured []*variable
	module   *namespace

	// deferred contains the calls scheduled by the defer statements of the
	// innermost block that has some, in the order in which they were executed.
	deferred []func()
}

func newFrame(size ast.Frame, captured []*variable, module *namespace) *frame {
	f := &frame{locals: make([]variable, size.Size), captured: captured, module: module}
	if size.HasCells {
		f.cells = make([]*variable, size.Size)
	}
	return f
}

// namespace contains the variables declared at the top level of a module and the
// imported ones, or the predeclared names.
type namespace struct {
	names *resolver.Names
	// variables contains the variable of each name. It is nil until the
	// declaration is executed: functions can be called before it.
	variables []*variable
}

func newNamespace() *namespace {
	return &namespace{names: resolver.NewNames()}
}

// set gives a variable to a name.
func (n *namespace) set(name string, v *variable) {
	index := n.names.Add(name)
	n.grow()
	n.variables[index] = v
}

// get returns the variable with the given name, or nil if there is none.
func (n *namespace) get(name string) *variable {
	if index, ok := n.names.Index(name); ok {
		return n.variables[index]
	}
	return nil
}

// grow makes room for the variables of all the names.
func (n *namespace) grow() {
	if missing := n.names.Len() - len(n.variables); missing > 0 {
		n.variables = append(n.variables, make([]*variable, missing)...)
	}
}

// variable returns the variable at the given location. It is nil if there is
// none, or if it is a variable of the module that has not been declared yet.
func (in *Interpreter) variable(location *ast.Location, f *frame) *variable {
	if location == nil {
		return nil
	}
	switch location.Kind {
	case ast.Local:
		return &f.locals[location.Index]
	case ast.Cell:
		return f.cells[location.Index]
	case ast.Captured:
		return f.captured[location.Index]
	case ast.Global:
		return f.module.variables[location.Index]
	default:
		return in.predeclared.variables[location.Index]
	}
}

// declare creates a variable of the current function or of the module. The
// location is nil for the blank identifier, which is ignored.
func (f *frame) declare(location *ast.Location, t *types.Type, value Value) {
	if location == nil {
		return
	}
	v := variable{value: value, typ: t}
	switch location.Kind {
	case ast.Local:
		f.locals[location.Index] = v
	case ast.Cell:
		f.cells[location.Index] = &v
	default: // the other kinds are not declared by the function
		f.module.variables[location.Index] = &v
	}
}

package interp

import (
	"math"

	"github.com/venerons/loch/internal/ast"
	"github.com/venerons/loch/internal/types"
)

// variable is a storage location. Closures share the variables of the enclosing
// functions because they refer to the same scopes, and so to the same variables.
type variable struct {
	value Value
	typ   *types.Type // the values stored in the variable must conform to it
	order int         // when it was declared: see scope.lookup

	// module is set for the names of the imported modules, which are not really
	// variables.
	module *Module
}

// scope holds the variables declared in a block. Names that are not found in a
// scope are looked up in its parent, which is the scope of the enclosing block.
type scope struct {
	parent *scope
	// variables is nil until the first declaration. The variables of a module
	// are present from the beginning, but they are nil until their declaration
	// is executed: see lookup.
	variables map[string]*variable

	// deferred contains the calls scheduled by the defer statements of the
	// block, in the order in which they were executed.
	deferred []func()

	isModule bool // for the top level of a module
	// created is set for the scope of a function being called, and tells when
	// the function was created: see lookup.
	created int
}

func newScope(parent *scope) *scope {
	return &scope{parent: parent}
}

// lookup returns the variable with the given name, or nil if there is none.
//
// A function does not see the variables declared after it in the enclosing
// blocks, although they may be there when it is called. Therefore, each function
// has a number, given by a counter that is incremented whenever a function is
// created, and each variable the value of the counter when it was declared: the
// variables visible to a function are those with a lower number.
//
// The variables of the module, instead, are always visible to functions. If one
// of them has not been declared yet the result is nil, and not the predeclared
// name that it may hide.
func (s *scope) lookup(name string) *variable {
	limit := math.MaxInt
	for ; s != nil; s = s.parent {
		v, found := s.variables[name]
		switch inFunction := limit != math.MaxInt; {
		case found && v == nil && inFunction:
			return nil
		case v != nil && (v.order < limit || s.isModule):
			return v
		}
		if s.created != 0 {
			limit = s.created
		}
	}
	return nil
}

// share makes a variable of another scope visible in this one. The blank
// identifier is ignored.
func (s *scope) share(name string, v *variable) {
	if name == "_" {
		return
	}
	if s.variables == nil {
		s.variables = make(map[string]*variable)
	}
	s.variables[name] = v
}

// reserve records the names of the variables that a declaration is going to
// create at the top level of a module. In the interactive session they may
// already exist.
func (s *scope) reserve(n *ast.VarDecl) {
	for _, name := range n.Names {
		if s.variables[name.Name] == nil {
			s.share(name.Name, nil)
		}
	}
}

// declare creates a variable.
func (in *Interpreter) declare(name string, t *types.Type, value Value, s *scope) {
	s.share(name, &variable{value: value, typ: t, order: in.created})
}

// copy returns a new scope with the same parent and a copy of the variables.
func (s *scope) copy() *scope {
	duplicate := newScope(s.parent)
	for name, v := range s.variables {
		variable := *v
		duplicate.share(name, &variable)
	}
	return duplicate
}

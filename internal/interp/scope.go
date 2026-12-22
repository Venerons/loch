package interp

import "github.com/venerons/loch/internal/ast"

// variable is a storage location. Closures share the variables of the enclosing
// functions because they refer to the same scopes, and so to the same variables.
type variable struct {
	value Value
	// constant is true for declared functions and predeclared names, which
	// cannot be assigned to.
	constant bool
}

// scope holds the variables declared in a block. Names that are not found in a
// scope are looked up in its parent, which is the scope of the enclosing block.
type scope struct {
	parent    *scope
	variables map[string]*variable // nil until the first declaration

	// deferred contains the calls scheduled by the defer statements of the
	// block, in the order in which they were executed.
	deferred []func()

	// aliases contains the type aliases that have not been resolved yet.
	aliases map[string]*ast.TypeDecl

	// redeclarable is true for the module of the interactive session, where a
	// name can be declared again.
	redeclarable bool
}

func newScope(parent *scope) *scope {
	return &scope{parent: parent}
}

// lookup returns the variable with the given name, or nil if there is none.
func (s *scope) lookup(name string) *variable {
	for ; s != nil; s = s.parent {
		if v, ok := s.variables[name]; ok {
			return v
		}
	}
	return nil
}

// declares reports whether the name is declared in this scope, without
// considering the enclosing ones.
func (s *scope) declares(name string) bool {
	_, ok := s.variables[name]
	return ok
}

// declare creates a variable. The blank identifier is ignored.
func (s *scope) declare(name string, v variable) {
	if name == "_" {
		return
	}
	if s.variables == nil {
		s.variables = make(map[string]*variable)
	}
	s.variables[name] = &v
}

// copy returns a new scope with the same parent and a copy of the variables.
func (s *scope) copy() *scope {
	duplicate := newScope(s.parent)
	for name, v := range s.variables {
		duplicate.declare(name, *v)
	}
	return duplicate
}

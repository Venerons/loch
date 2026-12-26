package checker

import (
	"maps"
	"math"

	"github.com/venerons/loch/internal/ast"
	"github.com/venerons/loch/internal/token"
	"github.com/venerons/loch/internal/types"
)

type symbolKind int

const (
	variableSymbol symbolKind = iota
	constantSymbol            // a declared function or a predeclared value
	typeSymbol
	moduleSymbol
)

// symbol is what a name stands for.
type symbol struct {
	kind  symbolKind
	typ   *types.Type // of the value or, for a typeSymbol, the type itself
	order int         // when it was declared: see Checker.order

	// For variables: the function that declares it, which is nil for the top
	// level of a module, and where it is assigned.
	owner       *function
	assignments *assignments

	// alias is the declaration of a type alias, until typ is known.
	alias *ast.TypeDecl
	// generic is set for the types, aliases and functions with type parameters.
	// In this case, typ is written in terms of them.
	generic *types.Generic

	module *module // for a moduleSymbol
	path   string  // for a moduleSymbol, as written in the import

	// imported is true for the names imported with "import .", which cannot be
	// assigned to.
	imported bool

	// builtin is the name of a predeclared function whose result depends on the
	// types of its arguments: see Checker.callBuiltin.
	builtin string

	// native is set for the functions implemented in Go: see ast.Call.
	native *ast.NativeFunction
}

// scope holds the names declared in a block. Names that are not found in it are
// looked up in its parent, which is the scope of the enclosing block.
type scope struct {
	parent  *scope
	symbols map[string]*symbol // nil until the first declaration

	// function is set for the scope of the parameters of a function.
	function *function

	isModule bool // for the top level of a module
	// redeclarable is true for the module of the interactive session, where a
	// name can be declared again.
	redeclarable bool
}

// function is what must be known to check the body of a function.
type function struct {
	results []*types.Type
	// untyped is true if the function does not declare its results.
	untyped bool
	// yields contains the types of the values of each yield statement, if this is
	// an iterator function. In this case, results is empty.
	yields []*types.Type
	order  int // when it was created: see Checker.order
}

func newScope(parent *scope) *scope {
	return &scope{parent: parent}
}

func (s *scope) copy() *scope {
	duplicate := *s
	duplicate.symbols = maps.Clone(s.symbols)
	return &duplicate
}

// lookup returns the symbol with the given name, or nil if there is none.
//
// The body of a function is checked after the code that surrounds it, when the
// enclosing blocks also contain the names declared after the function. These
// must be ignored, except at the top level of the module: when the function is
// called, the module variables that follow it may well have been declared.
func (s *scope) lookup(name string) *symbol {
	limit := math.MaxInt
	for ; s != nil; s = s.parent {
		if sym, ok := s.symbols[name]; ok && (s.isModule || sym.order <= limit) {
			return sym
		}
		if s.function != nil {
			limit = s.function.order
		}
	}
	return nil
}

// currentFunction returns the innermost function that contains the scope, or nil
// if there is none.
func (s *scope) currentFunction() *function {
	for ; s != nil; s = s.parent {
		if s.function != nil {
			return s.function
		}
	}
	return nil
}

// declare adds a name to a scope. The blank identifier is ignored.
func (c *Checker) declare(pos token.Position, name string, sym *symbol, s *scope) {
	if name == "_" {
		return
	}
	if _, exists := s.symbols[name]; exists && !s.redeclarable {
		c.fail(pos, "%s is already declared in this block", name)
		return
	}
	if s.symbols == nil {
		s.symbols = make(map[string]*symbol)
	}
	c.order++
	sym.order = c.order
	s.symbols[name] = sym
}

func (c *Checker) declareVariable(name *ast.Ident, t *types.Type, s *scope) {
	known := c.assignments[name.Pos()] // from the first time: see checkModule
	if known == nil {
		known = &assignments{}
		c.assignments[name.Pos()] = known
	}
	sym := &symbol{kind: variableSymbol, typ: t, owner: s.currentFunction(), assignments: known}
	c.declare(name.Pos(), name.Name, sym, s)
}

// find returns the symbol with the given name, or nil after reporting that
// there is none.
func (c *Checker) find(pos token.Position, name string, s *scope) *symbol {
	if name == "_" {
		c.fail(pos, "_ cannot be used as a value")
		return nil
	}
	sym := s.lookup(name)
	if sym == nil {
		c.fail(pos, "undefined: %s", name)
	}
	return sym
}

// findExported returns a symbol of another module, or nil after reporting that
// it does not exist.
func (c *Checker) findExported(pos token.Position, imported *symbol, name string) *symbol {
	sym := imported.module.exports[name]
	if sym == nil {
		c.fail(pos, "undefined: %s is not exported by %s", name, imported.path)
	}
	return sym
}

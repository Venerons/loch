// Package resolver decides, before a module is executed, where each of its
// variables will be: see ast.Location. In this way, the interpreter does not
// have to look for the names in all the enclosing blocks each time.
//
// The variables of a function get consecutive indexes in the frame of its calls.
// When a block ends, its indexes are used again for the blocks that follow, so
// that a frame is as large as the variables that can exist at the same time.
//
// The program has already been verified by the package checker: here, all the
// names are known to be correct.
package resolver

import (
	"fmt"

	"github.com/venerons/loch/internal/ast"
	"github.com/venerons/loch/internal/types"
)

// Names gives an index to each of the names at the top level of a module, or to
// the predeclared ones.
type Names struct {
	indexes map[string]int
}

func NewNames() *Names {
	return &Names{indexes: make(map[string]int)}
}

// Add returns the index of a name, which gets a new one if it has none.
func (n *Names) Add(name string) int {
	index, ok := n.indexes[name]
	if !ok {
		index = len(n.indexes)
		n.indexes[name] = index
	}
	return index
}

// Index returns the index of a name, if it has one.
func (n *Names) Index(name string) (index int, ok bool) {
	index, ok = n.indexes[name]
	return index, ok
}

// Len returns the number of names, whose indexes are less than it.
func (n *Names) Len() int {
	return len(n.indexes)
}

// resolver contains the state of the analysis of a module.
type resolver struct {
	module      *Names
	predeclared *Names
	// pending contains the variables of the module whose declaration has not
	// been reached yet. Only the functions see them, since they can be called
	// after it.
	pending map[string]bool

	function *function // the one being examined
}

// function is what must be known about a function during its analysis. The top
// level of the module counts as a function too.
type function struct {
	enclosing *function // nil for the top level of the module
	literal   *ast.FunctionLit
	scope     *scope // the innermost block being examined
	next      int    // the first free index
	frame     ast.Frame

	// captured is the future FunctionLit.Captured, and captures contains the
	// location in this function of each of its elements.
	captured []*ast.Location
	captures map[*ast.Location]*ast.Location
}

// scope holds the variables declared in a block.
type scope struct {
	parent *scope // in the same function
	names  map[string]*ast.Location
}

// Resolve finds the locations of all the variables of a file, and records them
// in its syntax tree. The names of the module must already include the imported
// ones, and those of the previous entries in the interactive session; the ones
// that the file declares are added.
func Resolve(file *ast.File, module, predeclared *Names) {
	r := &resolver{module: module, predeclared: predeclared, pending: make(map[string]bool)}
	r.function = &function{}
	for _, statement := range file.Statements {
		switch n := statement.(type) {
		case *ast.FunctionDecl:
			n.Location = r.global(n.Name, n.Function.Static)
		case *ast.VarDecl:
			r.reserve(n)
		case *ast.VarGroup:
			for _, declaration := range n.Decls {
				r.reserve(declaration)
			}
		}
	}
	r.statements(file.Statements)
	file.Frame = r.function.frame
}

// reserve gives an index to the variables of a declaration at the top level.
func (r *resolver) reserve(n *ast.VarDecl) {
	for _, name := range n.Names {
		// In the interactive session, the variable may already exist.
		if _, exists := r.module.Index(name.Name); !exists && name.Name != "_" {
			r.pending[name.Name] = true
			r.module.Add(name.Name)
		}
	}
}

// global returns the location of a name declared at the top level.
func (r *resolver) global(name string, t *types.Type) *ast.Location {
	if name == "_" {
		return nil
	}
	return &ast.Location{Kind: ast.Global, Index: r.module.Add(name), Static: t}
}

// inBlock analyzes a part of the program that has its own variables.
func (r *resolver) inBlock(analyze func()) {
	f := r.function
	outer, next := f.scope, f.next
	f.scope = &scope{parent: outer}
	analyze()
	f.scope, f.next = outer, next
}

// allocate returns a free location in the frame of the current function.
func (r *resolver) allocate(t *types.Type) *ast.Location {
	f := r.function
	location := &ast.Location{Kind: ast.Local, Index: f.next, Static: t}
	f.next++
	f.frame.Size = max(f.frame.Size, f.next)
	return location
}

// declare returns the location of a new variable of the current block. It is nil
// for the blank identifier, and for an empty name.
func (r *resolver) declare(name string, t *types.Type) *ast.Location {
	s := r.function.scope
	switch {
	case name == "_" || name == "":
		return nil
	case s == nil:
		delete(r.pending, name)
		return r.global(name, t)
	}
	if s.names == nil {
		s.names = make(map[string]*ast.Location)
	}
	location := r.allocate(t)
	s.names[name] = location
	return location
}

// lookup returns the location of the variable that a name refers to, or nil if
// there is none: it may be the name of a type.
//
// The body of a function is examined where the function is created, so it does
// not see the variables that the enclosing blocks declare after it.
func (r *resolver) lookup(name string) *ast.Location {
	return r.lookupFrom(r.function, name)
}

func (r *resolver) lookupFrom(f *function, name string) *ast.Location {
	for s := f.scope; s != nil; s = s.parent {
		if location := s.names[name]; location != nil {
			return location
		}
	}
	if f.enclosing != nil {
		location := r.lookupFrom(f.enclosing, name)
		if location != nil && location.Kind != ast.Global && location.Kind != ast.Predeclared {
			return f.capture(location)
		}
		return location
	}

	atTopLevel := r.function == f
	if index, ok := r.module.Index(name); ok && !(atTopLevel && r.pending[name]) {
		return &ast.Location{Kind: ast.Global, Index: index}
	}
	if index, ok := r.predeclared.Index(name); ok {
		return &ast.Location{Kind: ast.Predeclared, Index: index}
	}
	return nil
}

// capture makes a variable of the enclosing function available to this one, and
// returns its location here. If the variable belongs to a function further out,
// the enclosing one has captured it in turn.
func (f *function) capture(variable *ast.Location) *ast.Location {
	if location := f.captures[variable]; location != nil {
		return location
	}
	if variable.Kind == ast.Local {
		variable.Kind = ast.Cell
		f.enclosing.frame.HasCells = true
	}
	location := &ast.Location{Kind: ast.Captured, Index: len(f.captured), Static: variable.Static}
	f.captured = append(f.captured, variable)
	if f.captures == nil {
		f.captures = make(map[*ast.Location]*ast.Location)
	}
	f.captures[variable] = location
	return location
}

// functionLiteral analyzes a function. The method is nil if it is not one.
func (r *resolver) functionLiteral(n *ast.FunctionLit, method *ast.MethodDecl) {
	if n.Body == nil {
		return
	}
	r.function = &function{enclosing: r.function, literal: n, scope: &scope{}}
	n.Parameters = nil
	addParameter := func(name string, t *types.Type) {
		location := r.declare(name, t)
		if location == nil {
			location = r.allocate(t) // there is an argument also without a name
		}
		n.Parameters = append(n.Parameters, location)
	}
	if method != nil {
		addParameter(method.Receiver.Name, method.Static)
	}
	for i, parameter := range n.Signature.Parameters {
		t := n.Static.Parameters[i]
		if parameter.Variadic {
			t = types.ArrayOf(t)
		}
		addParameter(parameter.Name, t)
	}
	// The parameters belong to the same block as the body.
	r.statements(n.Body.Statements)
	n.Frame, n.Captured = r.function.frame, r.function.captured
	r.function = r.function.enclosing
}

func (r *resolver) statements(list []ast.Stmt) {
	for _, statement := range list {
		r.statement(statement)
	}
}

// block analyzes a block with its own variables.
func (r *resolver) block(n *ast.Block) {
	r.inBlock(func() { r.statements(n.Statements) })
}

func (r *resolver) statement(statement ast.Stmt) {
	switch n := statement.(type) {
	case nil: // an optional part of a statement
	case *ast.VarDecl:
		r.variables(n)
	case *ast.VarGroup:
		for _, declaration := range n.Decls {
			r.variables(declaration)
		}
	case *ast.FunctionDecl:
		if n.Location == nil || n.Location.Kind != ast.Global { // see Resolve
			n.Location = r.declare(n.Name, n.Function.Static) // before the body, which can use it
		}
		r.functionLiteral(n.Function, nil)
	case *ast.MethodDecl:
		r.functionLiteral(n.Function, n)
	case *ast.TypeDecl:
	case *ast.ExprStmt:
		r.expression(n.Expr)
	case *ast.Assignment:
		r.expressions(n.Targets)
		r.expressions(n.Values)
	case *ast.Update:
		r.expression(n.Target)
		r.expression(n.Value)
	case *ast.Block:
		r.block(n)
	case *ast.If:
		r.inBlock(func() {
			r.statement(n.Init)
			r.expression(n.Condition)
			r.block(n.Then)
			r.statement(n.Else)
		})
	case *ast.Switch:
		r.inBlock(func() {
			r.statement(n.Init)
			r.expression(n.Value)
			for _, clause := range n.Cases {
				r.expressions(clause.Items)
				r.block(clause.Body)
			}
		})
	case *ast.TypeSwitch:
		r.inBlock(func() {
			r.statement(n.Init)
			r.expression(n.Value)
			for _, clause := range n.Cases {
				r.inBlock(func() {
					clause.Location = r.declare(n.Name, clause.Variable)
					r.block(clause.Body)
				})
			}
		})
	case *ast.Select:
		for _, clause := range n.Cases {
			r.expression(clause.Channel)
			r.expression(clause.Value)
			r.inBlock(func() {
				clause.Location = r.declare(clause.Name, clause.Variable)
				r.block(clause.Body)
			})
		}
	case *ast.For:
		r.inBlock(func() {
			r.statement(n.Init)
			r.expression(n.Condition)
			r.statement(n.Post)
			r.block(n.Body)
			n.Renewed = nil
			for _, location := range r.function.scope.names {
				if location.Kind == ast.Cell {
					n.Renewed = append(n.Renewed, location)
				}
			}
		})
	case *ast.ForIn:
		r.expression(n.Value)
		r.inBlock(func() {
			for i, name := range n.Names {
				name.Location = r.declare(name.Name, n.Static[i])
			}
			r.block(n.Body)
		})
	case *ast.Break, *ast.Continue:
	case *ast.Return:
		n.Count = len(r.function.literal.Static.Results)
		r.expressions(n.Values)
	case *ast.Yield:
		n.Count = len(r.function.literal.Iterator.Results)
		r.expressions(n.Values)
	case *ast.Throw:
		r.expression(n.Value)
	case *ast.Try:
		r.block(n.Body)
		for _, clause := range n.Catches {
			r.inBlock(func() {
				clause.Location = r.declare(clause.Name, clause.Static)
				r.block(clause.Body)
			})
		}
	case *ast.Defer:
		r.expression(n.Call)
	default:
		panic(fmt.Sprintf("unexpected statement %T", statement))
	}
}

// variables analyzes the declaration of some variables. They are declared at the
// end: in "var x = x", the second x is a different variable.
func (r *resolver) variables(n *ast.VarDecl) {
	r.expressions(n.Values)
	n.Exists = make([]bool, len(n.Names))
	for i, name := range n.Names {
		if n.Short {
			name.Location = r.inCurrentBlock(name.Name, n.Static[i])
			n.Exists[i] = name.Location != nil
		}
		if !n.Exists[i] {
			name.Location = r.declare(name.Name, n.Static[i])
		}
	}
}

// inCurrentBlock returns the location of a variable of the current block, or nil
// if it does not have one with this name.
func (r *resolver) inCurrentBlock(name string, t *types.Type) *ast.Location {
	if s := r.function.scope; s != nil {
		return s.names[name]
	}
	if _, exists := r.module.Index(name); exists && !r.pending[name] {
		return r.global(name, t)
	}
	return nil
}

func (r *resolver) expressions(list []ast.Expr) {
	for _, expr := range list {
		r.expression(expr)
	}
}

func (r *resolver) expression(expr ast.Expr) {
	switch n := expr.(type) {
	case nil: // an optional part of an expression or of a statement
	case *ast.Ident:
		if n.Name != "_" {
			n.Location = r.lookup(n.Name)
		}
	case *ast.IntLit, *ast.FloatLit, *ast.StringLit, *ast.TypeExpr:
	case *ast.Interpolation:
		r.expressions(n.Values)
	case *ast.ArrayLit:
		r.expressions(n.Elements)
	case *ast.MapLit:
		for _, entry := range n.Entries {
			r.expression(entry.Key)
			r.expression(entry.Value)
		}
	case *ast.FunctionLit:
		r.functionLiteral(n, nil)
	case *ast.StructLit:
		for _, field := range n.Fields {
			r.expression(field.Value)
		}
	case *ast.TypeAssertion:
		r.expression(n.Object)
	case *ast.TypeTest:
		r.expression(n.Value)
	case *ast.Unary:
		r.expression(n.Operand)
	case *ast.Binary:
		r.expression(n.Left)
		r.expression(n.Right)
	case *ast.IfExpr:
		r.inBlock(func() {
			r.statement(n.Init)
			r.expression(n.Condition)
			r.expression(n.Then)
			r.expression(n.Else)
		})
	case *ast.Selector:
		if n.Static == nil { // otherwise, the object is a type
			r.expression(n.Object)
		}
	case *ast.OptionalChain:
		r.expression(n.Object)
		r.inBlock(func() {
			// The value of the object is like a variable without a name. The
			// functions in the rest cannot refer to it, because it is only
			// used at the beginning of the rest.
			n.Present.Location = r.allocate(n.Present.Static)
			r.expression(n.Rest)
		})
	case *ast.Present:
	case *ast.Index:
		r.expression(n.Object)
		if n.Instance == nil { // otherwise, the keys are types
			r.expression(n.Key)
		}
	case *ast.Slice:
		r.expression(n.Object)
		r.expression(n.Low)
		r.expression(n.High)
	case *ast.Call:
		if n.Static == nil { // otherwise, the function is a type
			r.expression(n.Function)
			if selector, ok := n.Function.(*ast.Selector); ok {
				selector.Location = r.lookup(selector.Name)
			}
		}
		r.expressions(n.Arguments)
	case *ast.Spawn:
		r.expression(n.Call)
	case *ast.Range:
		r.expression(n.Low)
		r.expression(n.High)
	default:
		panic(fmt.Sprintf("unexpected expression %T", expr))
	}
}

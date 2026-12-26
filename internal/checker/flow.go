package checker

import (
	"maps"

	"github.com/venerons/loch/internal/ast"
	"github.com/venerons/loch/internal/token"
	"github.com/venerons/loch/internal/types"
)

// flow is what is known about the variables at a point of the program, whatever
// path the execution has taken to get there. Statements are examined in the
// order in which they are executed, and each of them updates it:
//
//   - where the execution can take several paths, as in an if statement, each
//     path starts with a copy of the flow;
//   - where the paths meet again, only what is true for all of them is kept:
//     see join.
//
// The maps are never modified, so that a flow can be copied by assigning it.
type flow struct {
	// unreachable is true after a statement such as return: the execution
	// never gets here.
	unreachable bool
	// narrowed contains the variables whose values have a type more precise than
	// the declared one, as a variable of type ?T that is not nil. In SPEC.md this
	// is called narrowing.
	narrowed map[*symbol]*types.Type
	// unassigned contains the variables that may not have a value yet.
	unassigned map[*symbol]bool
}

var unreachable = flow{unreachable: true}

// join returns what is known at a point that can be reached in two ways.
func join(a, b flow) flow {
	if a.unreachable {
		return b
	}
	if b.unreachable {
		return a
	}
	both := flow{narrowed: make(map[*symbol]*types.Type), unassigned: maps.Clone(a.unassigned)}
	for sym, t := range a.narrowed {
		if other := b.narrowed[sym]; other != nil {
			if t = joinTypes(sym.typ, t, other); t != nil {
				both.narrowed[sym] = t
			}
		}
	}
	for sym := range b.unassigned {
		both.unassigned = with(both.unassigned, sym, true)
	}
	return both
}

// with and without return a copy of a map with or without an element.
func with[V any](m map[*symbol]V, sym *symbol, value V) map[*symbol]V {
	m = maps.Clone(m)
	if m == nil {
		m = make(map[*symbol]V)
	}
	m[sym] = value
	return m
}

func without[V any](m map[*symbol]V, sym *symbol) map[*symbol]V {
	m = maps.Clone(m)
	delete(m, sym)
	return m
}

// typeOf returns the type that a variable has at this point.
func (f *flow) typeOf(sym *symbol) *types.Type {
	if t := f.narrowed[sym]; t != nil {
		return t
	}
	return sym.typ
}

// narrow records that a variable has a more precise type.
func (f *flow) narrow(sym *symbol, t *types.Type) {
	f.narrowed = with(f.narrowed, sym, t)
}

// widen forgets what is known about the type of a variable, because its value
// changes. If the new value cannot be nil, neither can the variable.
func (f *flow) widen(sym *symbol, mayBeNil bool) {
	f.narrowed = without(f.narrowed, sym)
	if sym.typ.Kind == types.Optional && !mayBeNil {
		f.narrow(sym, sym.typ.Element)
	}
}

// assignments tells where a variable is assigned, not counting the initial value
// given by its declaration.
type assignments struct {
	anywhere  bool
	elsewhere bool // in a function other than the one that declares it
}

// canBeNarrowed reports whether comparing a variable with nil says something
// about the code that follows, in the given scope, and so does testing its type.
// It does not if some other function could assign the variable between the
// comparison and its use.
func (sym *symbol) canBeNarrowed(s *scope) bool {
	if !sym.imported && sym.owner == s.currentFunction() {
		return !sym.assignments.elsewhere
	}
	return !sym.assignments.anywhere
}

// findVariable returns the variable denoted by an expression, or nil if the
// expression is something else.
func findVariable(expr ast.Expr, s *scope) *symbol {
	name, ok := expr.(*ast.Ident)
	if !ok {
		return nil
	}
	if sym := s.lookup(name.Name); sym != nil && sym.kind == variableSymbol {
		return sym
	}
	return nil
}

// assigned records that a variable has received a value of the given type.
func (c *Checker) assigned(target ast.Expr, value *types.Type, s *scope) {
	sym := findVariable(target, s)
	if sym == nil {
		return
	}
	c.flow.unassigned = without(c.flow.unassigned, sym)
	c.flow.widen(sym, canBeNil(value) || !sym.canBeNarrowed(s))
}

// updated records that an operation such as x += 1 has given to a variable a
// value of the given type.
func (c *Checker) updated(target ast.Expr, value *types.Type, s *scope) {
	sym := findVariable(target, s)
	if sym != nil && c.flow.narrowed[sym] != nil && !types.Identical(c.flow.narrowed[sym], value) {
		c.flow.widen(sym, false) // the result of an operation is never nil
	}
}

// useVariable returns the type that a variable has at this point.
func (c *Checker) useVariable(pos token.Position, sym *symbol, name string) *types.Type {
	if c.flow.unassigned[sym] && !c.flow.unreachable {
		c.fail(pos, "%s may not have a value: it must be assigned on every path that leads here", name)
		c.flow.unassigned = without(c.flow.unassigned, sym) // one error is enough
	}
	return c.flow.typeOf(sym)
}

// present returns the type of a value used where it cannot be nil: if it has
// type ?T, this is a mistake, and the result is T.
func (c *Checker) present(expr ast.Expr, t *types.Type, s *scope) *types.Type {
	return c.presentOr(expr, t, "??", s)
}

// presentInChain is like present, for a value followed by a selector, an index or a
// call: the program could also use "?.".
func (c *Checker) presentInChain(expr ast.Expr, t *types.Type, s *scope) *types.Type {
	return c.presentOr(expr, t, "?? or ?.", s)
}

func (c *Checker) presentOr(expr ast.Expr, t *types.Type, operators string, s *scope) *types.Type {
	if t.Kind != types.Optional {
		return t
	}
	text := source(expr)
	if text == "" {
		text = "the value"
	}
	advice := "put it in a variable and compare it with nil first"
	if sym := findVariable(expr, s); sym != nil {
		advice = "compare it with nil first"
		if !sym.canBeNarrowed(s) {
			advice = "since other functions can change it, copy it to a local variable and compare that with nil"
		}
	}
	c.fail(expr.Pos(), "%s may be nil: %s, or use %s", text, advice, operators)
	return t.Element
}

// isLogical reports whether branches can say something about an expression.
func isLogical(expr ast.Expr) bool {
	switch n := expr.(type) {
	case *ast.TypeTest:
		return true
	case *ast.Unary:
		return n.Operator == token.Not
	case *ast.Binary:
		switch n.Operator {
		case token.AndAnd, token.OrOr, token.Equal, token.NotEqual:
			return true
		}
	}
	return false
}

// branches checks an expression used as a condition. Besides its type, it
// returns what is known when the condition is true and when it is false.
func (c *Checker) branches(expr ast.Expr, s *scope) (t *types.Type, yes, no flow) {
	if !isLogical(expr) {
		t = c.expression(expr, s)
		return t, c.flow, c.flow
	}
	// The value of a condition is computed without changing any variable.
	before := c.flow
	defer func() { c.flow = before }()

	switch n := expr.(type) {
	case *ast.Unary:
		t, yes, no = c.branches(n.Operand, s)
		return c.unaryResult(n, t, s), no, yes
	case *ast.TypeTest:
		yes, no = c.typeTest(n, s)
		return types.BoolType, yes, no
	}
	n := expr.(*ast.Binary)
	switch n.Operator {
	case token.AndAnd:
		// The right operand is evaluated only if the left one is true.
		left, leftYes, leftNo := c.branches(n.Left, s)
		c.flow = leftYes
		right, rightYes, rightNo := c.branches(n.Right, s)
		c.logicalOperands(n, left, right, s)
		return types.BoolType, rightYes, join(leftNo, rightNo)
	case token.OrOr:
		left, leftYes, leftNo := c.branches(n.Left, s)
		c.flow = leftNo
		right, rightYes, rightNo := c.branches(n.Right, s)
		c.logicalOperands(n, left, right, s)
		return types.BoolType, join(leftYes, rightYes), rightNo
	}
	yes, no = c.equality(n, s)
	if n.Operator == token.NotEqual {
		yes, no = no, yes
	}
	return types.BoolType, yes, no
}

// equality checks the operands of == or !=, and returns what is known when they
// are equal and when they are not.
func (c *Checker) equality(n *ast.Binary, s *scope) (yes, no flow) {
	left, right := n.Left, n.Right
	x, y := c.expression(left, s), c.expression(right, s)
	variable := findVariable(left, s)
	if y.Kind != types.Nil {
		variable = nil
		if x.Kind == types.Nil {
			variable = findVariable(right, s)
		}
	}
	if variable == nil || variable.typ.Kind != types.Optional && c.flow.typeOf(variable).Kind != types.Optional {
		x, y = c.adapt(left, x, y), c.adapt(right, y, x)
		n.Operands = c.certain(operandsType(x, y))
		c.comparison(n.Pos(), x, y)
		return c.flow, c.flow
	}

	n.Operands = nil
	// Comparing with nil a variable that is already known not to be nil is
	// useless, but it is not a mistake.
	yes, no = c.flow, c.flow
	t := c.flow.typeOf(variable)
	if t.Kind != types.Optional {
		yes.widen(variable, true)
	}
	if variable.canBeNarrowed(s) {
		no.narrow(variable, base(t))
	}
	return yes, no
}

// jumpTarget is a statement that break and continue can refer to.
type jumpTarget struct {
	label  string
	isLoop bool
	// What is known when the statement is left with break, and when a new
	// iteration is started with continue.
	breaks, continues flow
}

// inTarget examines the content of a loop or switch statement, and returns what
// has been found out about the jumps that refer to it.
func (c *Checker) inTarget(label string, isLoop bool, content func()) *jumpTarget {
	target := &jumpTarget{label: label, isLoop: isLoop, breaks: unreachable, continues: unreachable}
	c.targets = append(c.targets, target)
	content()
	c.targets = c.targets[:len(c.targets)-1]
	return target
}

// jumpTarget returns the statement that a break or continue refers to. The
// parser has already verified that there is one.
func (c *Checker) jumpTarget(label string, isContinue bool) *jumpTarget {
	for i := len(c.targets) - 1; ; i-- {
		target := c.targets[i]
		if label == target.label && label != "" || label == "" && (target.isLoop || !isContinue) {
			return target
		}
	}
}

// forgetAssigned removes from the flow what is known about the variables
// assigned by some statements, because we are at a point that can be reached
// after the execution of any part of them: the beginning of an iteration of a
// loop, or a catch clause.
//
// Variables are recognized by name: if the statements declare another variable
// with the same name, we may forget more than necessary. The assignments made
// by function literals need not be considered: see canBeNarrowed.
func (c *Checker) forgetAssigned(s *scope, statements ...ast.Stmt) {
	forEachAssigned(statements, func(name *ast.Ident, update *ast.Update) {
		sym := findVariable(name, s)
		if sym == nil || c.flow.narrowed[sym] == nil {
			return
		}
		t := c.flow.narrowed[sym]
		if update == nil {
			c.flow.widen(sym, true)
		} else if !keepsType(t, update.Value) {
			c.flow.widen(sym, t.Kind == types.Optional) // the result of an operation is never nil
		}
	})
}

// forEachAssigned calls a function for each name assigned by some statements,
// or by the statements that they contain. If it is assigned by an update, such as
// x += 1, the function also receives it. Declarations are ignored.
func forEachAssigned(statements []ast.Stmt, action func(name *ast.Ident, update *ast.Update)) {
	for _, statement := range statements {
		visit := func(inner ...ast.Stmt) { forEachAssigned(inner, action) }
		switch n := statement.(type) {
		case *ast.Assignment:
			for _, target := range n.Targets {
				if name, ok := target.(*ast.Ident); ok {
					action(name, nil)
				}
			}
		case *ast.Update:
			if name, ok := n.Target.(*ast.Ident); ok {
				action(name, n)
			}
		case *ast.Block:
			visit(n.Statements...)
		case *ast.If:
			visit(n.Init, n.Then, n.Else)
		case *ast.Switch:
			visit(n.Init)
			for _, clause := range n.Cases {
				visit(clause.Body)
			}
		case *ast.TypeSwitch:
			visit(n.Init)
			for _, clause := range n.Cases {
				visit(clause.Body)
			}
		case *ast.Select:
			for _, clause := range n.Cases {
				visit(clause.Body)
			}
		case *ast.For:
			visit(n.Init, n.Post, n.Body)
		case *ast.ForIn:
			visit(n.Body)
		case *ast.Try:
			visit(n.Body)
			for _, clause := range n.Catches {
				visit(clause.Body)
			}
		}
	}
}

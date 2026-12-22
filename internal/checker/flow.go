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
	// present contains the variables of optional type that are not nil. In
	// SPEC.md this is called narrowing.
	present map[*symbol]bool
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
	both := flow{present: make(map[*symbol]bool), unassigned: maps.Clone(a.unassigned)}
	for sym := range a.present {
		if b.present[sym] {
			both.present[sym] = true
		}
	}
	for sym := range b.unassigned {
		both.unassigned = with(both.unassigned, sym)
	}
	return both
}

// with and without return a copy of a set with or without an element.
func with(set map[*symbol]bool, sym *symbol) map[*symbol]bool {
	set = maps.Clone(set)
	if set == nil {
		set = make(map[*symbol]bool)
	}
	set[sym] = true
	return set
}

func without(set map[*symbol]bool, sym *symbol) map[*symbol]bool {
	set = maps.Clone(set)
	delete(set, sym)
	return set
}

// assignments tells where a variable is assigned, not counting the initial value
// given by its declaration.
type assignments struct {
	anywhere  bool
	elsewhere bool // in a function other than the one that declares it
}

// canBeNarrowed reports whether comparing a variable with nil says something
// about the code that follows, in the given scope. It does not if some other
// function could assign the variable between the comparison and its use.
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
	c.flow.present = without(c.flow.present, sym)
	mayBeNil := value.Kind == types.Optional || value.Kind == types.Any || value.Kind == types.Nil
	if sym.typ.Kind == types.Optional && !mayBeNil && sym.canBeNarrowed(s) {
		c.flow.present = with(c.flow.present, sym)
	}
}

// useVariable returns the type that a variable has at this point.
func (c *Checker) useVariable(pos token.Position, sym *symbol, name string) *types.Type {
	if c.flow.unassigned[sym] && !c.flow.unreachable {
		c.fail(pos, "%s may not have a value: it must be assigned on every path that leads here", name)
		c.flow.unassigned = without(c.flow.unassigned, sym) // one error is enough
	}
	if c.flow.present[sym] {
		return base(sym.typ)
	}
	return sym.typ
}

// present returns the type of a value used where it cannot be nil: if it has
// type ?T, this is a mistake, and the result is T.
func (c *Checker) present(expr ast.Expr, t *types.Type, s *scope) *types.Type {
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
	c.fail(expr.Pos(), "%s may be nil: %s, or use ??", text, advice)
	return t.Element
}

// isLogical reports whether branches can say something about an expression.
func isLogical(expr ast.Expr) bool {
	switch n := expr.(type) {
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

	if n, ok := expr.(*ast.Unary); ok {
		t, yes, no = c.branches(n.Operand, s)
		return c.unaryResult(n, t, s), no, yes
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
	yes, no = c.equality(n.Pos(), n.Left, n.Right, s)
	if n.Operator == token.NotEqual {
		yes, no = no, yes
	}
	return types.BoolType, yes, no
}

// equality checks "left == right", and returns what is known when it is true and
// when it is false.
func (c *Checker) equality(pos token.Position, left, right ast.Expr, s *scope) (yes, no flow) {
	x, y := c.expression(left, s), c.expression(right, s)
	variable := findVariable(left, s)
	if y.Kind != types.Nil {
		variable = nil
		if x.Kind == types.Nil {
			variable = findVariable(right, s)
		}
	}
	if variable == nil || variable.typ.Kind != types.Optional {
		c.comparison(pos, c.adapt(left, x, y), c.adapt(right, y, x))
		return c.flow, c.flow
	}

	// Comparing with nil a variable that is already known not to be nil is
	// useless, but it is not a mistake.
	yes, no = c.flow, c.flow
	yes.present = without(yes.present, variable)
	if variable.canBeNarrowed(s) {
		no.present = with(no.present, variable)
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
	forEachAssigned(statements, func(name *ast.Ident) {
		if sym := findVariable(name, s); sym != nil {
			c.flow.present = without(c.flow.present, sym)
		}
	})
}

// forEachAssigned calls a function for each name assigned by some statements,
// or by the statements that they contain. Declarations are ignored, and so are
// the updates such as x += 1, whose result is never nil.
func forEachAssigned(statements []ast.Stmt, action func(*ast.Ident)) {
	for _, statement := range statements {
		visit := func(inner ...ast.Stmt) { forEachAssigned(inner, action) }
		switch n := statement.(type) {
		case *ast.Assignment:
			for _, target := range n.Targets {
				if name, ok := target.(*ast.Ident); ok {
					action(name)
				}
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

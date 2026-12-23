package checker

import (
	"slices"

	"github.com/venerons/loch/internal/ast"
	"github.com/venerons/loch/internal/types"
)

// branch is one of the values that an if expression can have. The flow contains
// what is known if the execution gets there.
type branch struct {
	value ast.Expr
	scope *scope
	flow  flow
}

// ifExpression returns the type of an if expression. If wanted is not nil, it is
// the type required by the context, which applies to each branch. A branch is
// checked with the given method: expect, or expressionFor if a value of another
// type is not a mistake, or not one to be reported here.
func (c *Checker) ifExpression(n *ast.IfExpr, wanted *types.Type,
	check func(ast.Expr, *types.Type, *scope) *types.Type, s *scope) *types.Type {

	// An expression does not change any variable: whatever is known now will
	// still be true at the end.
	before, mistakes := c.flow, len(c.errors)
	defer func() { c.flow = before }()
	branches := c.branchesOf(n, s)

	if wanted != nil {
		accepted, mayBeNil := true, false
		var list []*types.Type
		for _, b := range branches {
			c.flow = b.flow
			t := check(b.value, wanted, b.scope)
			list = append(list, t)
			accepted = accepted && types.Assignable(t, wanted)
			mayBeNil = mayBeNil || t.Kind == types.Nil || t.Kind == types.Optional || t.Kind == types.Any
		}
		switch {
		case !accepted && len(c.errors) > mistakes:
			return types.AnyType
		case !accepted:
			return c.inferResult(n, list)
		}
		recordResult(n, wanted)
		if !mayBeNil {
			return base(wanted)
		}
		return wanted
	}

	// The literals take the type of the other branches, if they can: in
	// "if a { list } else { [] }", the empty array has the type of the list. So
	// they are considered after the others, and the empty arrays, which say
	// nothing about their type, after all the rest.
	list := make([]*types.Type, len(branches))
	for priority := range 3 {
		known := commonType(list)
		for i, b := range branches {
			if literalPriority(b.value) == priority {
				c.flow = b.flow
				list[i] = c.expressionFor(b.value, known, b.scope)
			}
		}
	}
	return c.inferResult(n, list)
}

// branchesOf checks the conditions of an if expression, and returns its
// branches, including those of the if expressions that follow an else.
func (c *Checker) branchesOf(n *ast.IfExpr, s *scope) []branch {
	s = newScope(s) // for the variables declared by Init
	if n.Init != nil {
		c.statement(n.Init, s)
	}
	yes, no := c.condition(n.Condition, s)
	list := []branch{{n.Then, s, yes}}
	if next, ok := n.Else.(*ast.IfExpr); ok {
		c.flow = no
		return append(list, c.branchesOf(next, s)...)
	}
	return append(list, branch{n.Else, s, no})
}

// literalPriority tells when a branch must be checked: first (0) those whose
// type does not depend on the others.
func literalPriority(value ast.Expr) int {
	if array, ok := value.(*ast.ArrayLit); ok && len(array.Elements) == 0 {
		return 2
	}
	if dependsOnContext(value) {
		return 1
	}
	return 0
}

// inferResult returns the type of an if expression, given those of its branches.
func (c *Checker) inferResult(n *ast.IfExpr, list []*types.Type) *types.Type {
	t := commonType(list)
	if t == nil {
		x, y := differentTypes(list)
		c.fail(n.Pos(), "the branches have different types, %v and %v: "+
			"use the expression where a type is declared, such as that of a variable", x, y)
		t = types.AnyType
	}
	recordResult(n, t)
	return t
}

// recordResult records the type of an if expression in the tree.
func recordResult(n *ast.IfExpr, t *types.Type) {
	for ok := true; ok; n, ok = n.Else.(*ast.IfExpr) {
		n.Static = t
	}
}

// commonType returns the type in the list to which all the others can be
// assigned, or nil if there is none. If some of the values can be nil, it is
// optional. The types that are not known yet, which are nil, are ignored.
func commonType(list []*types.Type) *types.Type {
	mayBeNil := false
	var present []*types.Type // the types without nil
	for _, t := range list {
		switch {
		case t == nil:
		case t.Kind == types.Any:
			return t
		case t.Kind == types.Nil:
			mayBeNil = true
		default:
			mayBeNil = mayBeNil || t.Kind == types.Optional
			present = append(present, base(t))
		}
	}
	if len(present) == 0 && mayBeNil {
		return types.NilType
	}
	index := slices.IndexFunc(present, func(candidate *types.Type) bool {
		return !slices.ContainsFunc(present, func(t *types.Type) bool { return !types.Assignable(t, candidate) })
	})
	if index < 0 {
		return nil
	}
	if mayBeNil {
		return types.OptionalOf(present[index])
	}
	return present[index]
}

// differentTypes returns two types of a list that have no common type.
func differentTypes(list []*types.Type) (x, y *types.Type) {
	for i, x := range list {
		for _, y := range list[:i] {
			if commonType([]*types.Type{x, y}) == nil {
				return y, x
			}
		}
	}
	return list[0], list[1] // each pair has a common type, but not all of them
}

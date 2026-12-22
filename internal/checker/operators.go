package checker

import (
	"slices"

	"github.com/venerons/loch/internal/ast"
	"github.com/venerons/loch/internal/token"
	"github.com/venerons/loch/internal/types"
)

func (c *Checker) unary(n *ast.Unary, s *scope) *types.Type {
	return c.unaryResult(n, c.expression(n.Operand, s), s)
}

// unaryResult returns the type of a unary operation, given the one of its
// operand.
func (c *Checker) unaryResult(n *ast.Unary, t *types.Type, s *scope) *types.Type {
	t = c.present(n.Operand, t, s)
	var valid bool
	switch n.Operator {
	case token.Not:
		valid = t.Kind == types.Bool
	case token.Caret:
		valid = t.IsInteger()
	default:
		valid = t.IsNumeric()
	}
	if !valid && t.Kind != types.Any {
		c.fail(n.Pos(), "cannot apply %v to %v", n.Operator, t)
		return types.AnyType
	}
	return t
}

// binary checks the operators that isLogical does not include.
func (c *Checker) binary(n *ast.Binary, s *scope) *types.Type {
	left := c.expression(n.Left, s)
	switch n.Operator {
	case token.Coalesce:
		n.Static = c.coalesce(n, left, s)
		return n.Static
	}
	right := c.expression(n.Right, s)
	left, right = c.present(n.Left, left, s), c.present(n.Right, right, s)
	switch n.Operator {
	case token.Less, token.LessEqual, token.Greater, token.GreaterEqual:
		c.ordered(n.Pos(), n.Operator, left, right)
		return types.BoolType
	}
	return c.operation(n.Pos(), n.Operator, left, right)
}

// logicalOperands checks the types of the operands of && or ||.
func (c *Checker) logicalOperands(n *ast.Binary, left, right *types.Type, s *scope) {
	for _, t := range []*types.Type{c.present(n.Left, left, s), c.present(n.Right, right, s)} {
		if t.Kind != types.Bool && t.Kind != types.Any {
			c.fail(n.Pos(), "the operands of %v must be bool, not %v", n.Operator, t)
		}
	}
}

// coalesce returns the type of "left ?? right".
func (c *Checker) coalesce(n *ast.Binary, left *types.Type, s *scope) *types.Type {
	if left.Kind == types.Nil || left.Kind == types.Any {
		right := c.expression(n.Right, s)
		if left.Kind == types.Nil {
			return right
		}
		return types.AnyType
	}
	// If the right operand can also be nil, so can the result.
	required := base(left)
	right := c.expressionFor(n.Right, required, s)
	if types.Assignable(right, required) {
		return required
	}
	if !types.Assignable(right, types.OptionalOf(required)) {
		c.mismatch(n.Right.Pos(), describe(n.Right, right), right, required)
	}
	return types.OptionalOf(required)
}

// operation returns the type of the result of an arithmetic operator.
func (c *Checker) operation(pos token.Position, operator token.Kind, x, y *types.Type) *types.Type {
	if x.Kind != types.Nil && y.Kind != types.Nil && (x.Kind == types.Any || y.Kind == types.Any) {
		return types.AnyType
	}
	if t := types.Common(x, y); t != nil {
		switch operator {
		case token.Plus:
			return t
		case token.Minus, token.Star, token.Slash:
			if t.IsNumeric() {
				return t
			}
		default:
			if t.IsInteger() {
				return t
			}
		}
	}
	if operator == token.Plus {
		c.fail(pos, "cannot add %v and %v", x, y)
	} else {
		c.fail(pos, "cannot apply %v to %v and %v", operator, x, y)
	}
	return types.AnyType
}

// comparison checks the operands of == or !=.
func (c *Checker) comparison(pos token.Position, x, y *types.Type) {
	if x.Kind == types.Nil || y.Kind == types.Nil {
		other := x
		if x.Kind == types.Nil {
			other = y
		}
		if other.Kind != types.Nil && other.Kind != types.Any && other.Kind != types.Optional {
			c.fail(pos, "a value of type %v is never nil", other)
		}
		return
	}
	x, y = base(x), base(y)
	switch {
	case x.Kind == types.Function || y.Kind == types.Function:
		c.fail(pos, "functions cannot be compared")
	case !comparable(x, y):
		c.fail(pos, "cannot compare %v and %v", x, y)
	}
}

// comparable reports whether a value of type x can be equal to one of type y.
func comparable(x, y *types.Type) bool {
	switch {
	case x.Kind == types.Union:
		// One member is enough. It is compared with y, which can also be a
		// union: then, the arguments are exchanged by the next case.
		return slices.ContainsFunc(x.Members, func(member *types.Type) bool { return comparable(member, y) })
	case y.Kind == types.Union:
		return comparable(y, x)
	case x.Kind == types.Function || y.Kind == types.Function:
		return false
	case x.Kind == types.Interface && y.Kind == types.Interface:
		return true // the same value can implement both
	}
	return types.Common(x, y) != nil || types.Assignable(x, y) || types.Assignable(y, x)
}

// ordered checks the operands of <, <=, > or >=, and reports whether they are
// valid.
func (c *Checker) ordered(pos token.Position, operator token.Kind, x, y *types.Type) bool {
	switch {
	case x.Kind != types.Nil && y.Kind != types.Nil && (x.Kind == types.Any || y.Kind == types.Any):
	case types.Common(x, y) != nil:
	case x.Kind == types.Enum && x == y:
	default:
		c.fail(pos, "cannot compare %v and %v with %v", x, y, operator)
		return false
	}
	return true
}

package checker

import (
	"github.com/venerons/loch/internal/ast"
	"github.com/venerons/loch/internal/token"
	"github.com/venerons/loch/internal/types"
)

func (c *Checker) unary(n *ast.Unary, s *scope) *types.Type {
	t := loosen(c.expression(n.Operand, s))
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

func (c *Checker) binary(n *ast.Binary, s *scope) *types.Type {
	left := c.expression(n.Left, s)
	switch n.Operator {
	case token.Coalesce:
		return c.coalesce(n, left, s)
	case token.AndAnd, token.OrOr:
		for _, t := range []*types.Type{left, c.expression(n.Right, s)} {
			if t = loosen(t); t.Kind != types.Bool && t.Kind != types.Any {
				c.fail(n.Pos(), "the operands of %v must be bool, not %v", n.Operator, t)
			}
		}
		return types.BoolType
	case token.Equal, token.NotEqual, token.Less, token.LessEqual, token.Greater, token.GreaterEqual:
		c.comparison(n.Pos(), n.Operator, left, c.expression(n.Right, s))
		return types.BoolType
	}
	return c.operation(n.Pos(), n.Operator, left, c.expression(n.Right, s))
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
	base := loosen(left)
	right := c.expressionFor(n.Right, base, s)
	if types.Assignable(right, base) {
		return base
	}
	if !types.Assignable(right, types.OptionalOf(base)) {
		c.mismatch(n.Right.Pos(), describe(n.Right, right), right, base)
	}
	return types.OptionalOf(base)
}

// operation returns the type of the result of an arithmetic operator.
func (c *Checker) operation(pos token.Position, operator token.Kind, x, y *types.Type) *types.Type {
	x, y = loosen(x), loosen(y)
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

// comparison checks the operands of a comparison operator.
func (c *Checker) comparison(pos token.Position, operator token.Kind, x, y *types.Type) {
	if operator != token.Equal && operator != token.NotEqual {
		c.ordered(pos, operator, x, y)
		return
	}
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
	x, y = loosen(x), loosen(y)
	switch {
	case x.Kind == types.Function || y.Kind == types.Function:
		c.fail(pos, "functions cannot be compared")
	case x.Kind == types.Interface && y.Kind == types.Interface:
		// The same value can implement both.
	case types.Common(x, y) == nil && !types.Assignable(x, y) && !types.Assignable(y, x):
		c.fail(pos, "cannot compare %v and %v", x, y)
	}
}

// ordered checks the operands of <, <=, > or >=, and reports whether they are
// valid.
func (c *Checker) ordered(pos token.Position, operator token.Kind, x, y *types.Type) bool {
	x, y = loosen(x), loosen(y)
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

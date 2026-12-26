package checker

import (
	"fmt"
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
	n.Static = t
	var valid bool
	switch n.Operator {
	case token.Not:
		valid = t.Kind == types.Bool
	case token.Caret:
		valid = t.IsInteger()
	default:
		valid = t.IsNumeric()
	}
	if m := t.Metamethod("__neg"); m != nil && n.Operator == token.Minus {
		return m.Results[0]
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
	left = c.present(n.Left, left, s)
	right := c.rightOperand(n.Operator, left, n.Right, s)
	if m := swappedMetamethod(n.Operator, left, right); m != nil && dependsOnContext(n.Left) {
		left = c.expressionFor(n.Left, m.Parameters[0], s)
	}
	left, right = c.adapt(n.Left, left, right), c.adapt(n.Right, right, left)
	n.Operands = c.certain(operandsType(left, right))
	switch n.Operator {
	case token.Less, token.LessEqual, token.Greater, token.GreaterEqual:
		c.ordered(n.Pos(), n.Operator, left, right)
		return types.BoolType
	}
	return c.operation(n.Pos(), n.Operator, left, right)
}

// operandsType returns the type in which an operation between values of types x
// and y is performed, if they are predeclared types, and nil otherwise: see
// ast.Binary.
func operandsType(x, y *types.Type) *types.Type {
	switch {
	case x == y && (x == types.BoolType || x == types.StringType):
		return x
	case x.IsPredeclaredNumber() && y.IsPredeclaredNumber():
		return types.Common(x, y)
	}
	return nil
}

// adapt returns the type of an operand of type t. If it is a numeric literal, and
// the type of the other operand is a type parameter, the literal takes it: this
// is what allows x * 2, when x is a T.
func (c *Checker) adapt(expr ast.Expr, t, other *types.Type) *types.Type {
	if other.Kind == types.Parameter && isNumber(expr) {
		if adapted := literalType(expr, other); adapted != nil {
			return adapted
		}
	}
	return t
}

// logicalOperands checks the types of the operands of && or ||.
func (c *Checker) logicalOperands(n *ast.Binary, left, right *types.Type, s *scope) {
	n.Operands = c.certain(operandsType(left, right))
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
	if t := operatorResult(operator, x, y); t != nil {
		return t
	}
	reason := because(x, y)
	if name := types.OperatorMetamethod(operator); x.Metamethod(name) != nil {
		reason = fmt.Sprintf(": the metamethod %s of %v requires %v", name, x, x.Metamethod(name).Parameters[0])
	}
	if operator == token.Plus {
		c.fail(pos, "cannot add %v and %v%s", x, y, reason)
	} else {
		c.fail(pos, "cannot apply %v to %v and %v%s", operator, x, y, reason)
	}
	return types.AnyType
}

// because explains why an operation between two values of the same type parameter
// is not possible: its constraint does not allow it. It returns an empty string
// for the other types.
func because(x, y *types.Type) string {
	if x != y || x.Kind != types.Parameter {
		return ""
	}
	return fmt.Sprintf(": the constraint of %v is %v", x, x.Constraint)
}

// operatorResult returns the type of the result of an arithmetic operator, or nil
// if it cannot be applied to operands of the given types.
func operatorResult(operator token.Kind, x, y *types.Type) *types.Type {
	if t := arithmetic(operator, x, y); t != nil {
		return t
	}
	if m := x.Metamethod(types.OperatorMetamethod(operator)); m != nil {
		if y.Kind != types.Nil && types.Assignable(y, m.Parameters[0]) {
			return m.Results[0]
		}
		return nil
	}
	if m := swappedMetamethod(operator, x, y); m != nil && x.Kind != types.Nil && types.Assignable(x, m.Parameters[0]) {
		return m.Results[0]
	}
	return nil
}

// swappedMetamethod returns the metamethod of the right operand, if it can be
// used by "x operator y" with the operands swapped: this is what allows 2 * v.
//
// This is not possible if the type of the left operand does not tell exactly
// which values it has: one of them could have the metamethod, which would then
// be preferred.
func swappedMetamethod(operator token.Kind, x, y *types.Type) *types.Type {
	name := types.OperatorMetamethod(operator)
	if operator != token.Plus && operator != token.Star || x.Metamethod(name) != nil || hasDynamicType(x) {
		return nil
	}
	return y.Metamethod(name)
}

// rightOperand returns the type of the right operand of a binary operator. If the
// operator uses a metamethod of the left operand, a literal takes the type of its
// parameter.
func (c *Checker) rightOperand(operator token.Kind, left *types.Type, expr ast.Expr, s *scope) *types.Type {
	var wanted *types.Type
	if m := left.Metamethod(types.OperatorMetamethod(operator)); m != nil {
		wanted = m.Parameters[0]
	}
	return c.present(expr, c.expressionFor(expr, wanted, s), s)
}

// arithmetic is like operatorResult, without considering metamethods.
func arithmetic(operator token.Kind, x, y *types.Type) *types.Type {
	if x.Kind == types.Parameter && x == y {
		if supports(operator, x) {
			return x
		}
		return nil
	}
	t := types.Common(x, y)
	if t == nil {
		return nil
	}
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
	return nil
}

// comparison checks the operands of == or !=.
func (c *Checker) comparison(pos token.Position, x, y *types.Type) {
	if x.Kind == types.Nil || y.Kind == types.Nil {
		other := x
		if x.Kind == types.Nil {
			other = y
		}
		switch other.Kind {
		case types.Nil, types.Any, types.Optional:
		case types.Parameter:
			c.fail(pos, "a value of type %v cannot be compared with nil: use the type ?%v", other, other)
		default:
			c.fail(pos, "a value of type %v is never nil", other)
		}
		return
	}
	x, y = base(x), base(y)
	switch {
	case comparable(x, y):
	case x.Kind == types.Function || y.Kind == types.Function:
		c.fail(pos, "functions cannot be compared")
	default:
		c.fail(pos, "cannot compare %v and %v%s", x, y, because(x, y))
	}
}

// comparable reports whether a value of type x can be equal to one of type y.
func comparable(x, y *types.Type) bool {
	switch {
	case x == y && x.EqualityMetamethod() != "":
		return x.IsComparable()
	case x.Kind == types.Union:
		// One member is enough. It is compared with y, which can also be a
		// union: then, the arguments are exchanged by the next case.
		return slices.ContainsFunc(x.Members, func(member *types.Type) bool { return comparable(member, y) })
	case y.Kind == types.Union:
		return comparable(y, x)
	case x.Kind == types.Parameter && y.Kind != types.Any:
		if y == x {
			return x.IsComparable()
		}
		return x.Constraint.Kind == types.Union && comparable(x.Constraint, y)
	case y.Kind == types.Parameter:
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
	case x == y && x.IsOrdered():
	case x.Metamethod("__compare") != nil && y.Kind != types.Nil && types.Assignable(y, x.Metamethod("__compare").Parameters[0]):
	default:
		c.fail(pos, "cannot compare %v and %v with %v%s", x, y, operator, because(x, y))
		return false
	}
	return true
}

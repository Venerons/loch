package checker

import (
	"slices"

	"github.com/venerons/loch/internal/ast"
	"github.com/venerons/loch/internal/token"
	"github.com/venerons/loch/internal/types"
)

// literalMember returns the member of a union whose type is taken by a literal,
// when a value of the union type is required. If there is none, or if the
// expression is not a literal whose type depends on the context, it returns the
// union itself. If there are several, this is a mistake and ok is false.
func (c *Checker) literalMember(expr ast.Expr, union *types.Type, s *scope) (member *types.Type, ok bool) {
	var candidates []*types.Type
	// natural returns the type that the literal has without a context: if it is
	// one of the candidates, it is preferred to the others.
	natural := func() *types.Type { return nil }

	number := expr
	if n, isUnary := expr.(*ast.Unary); isUnary && n.Operator == token.Minus {
		number = n.Operand
	}
	switch n := number.(type) {
	case *ast.IntLit, *ast.FloatLit:
		t := types.IntType
		if _, isFloat := n.(*ast.FloatLit); isFloat {
			t = types.FloatType
		}
		// If a variable with the same value could be used here, the literal
		// behaves like it.
		if chosen := union.Choose(t); chosen != nil {
			return chosen, true
		}
		candidates = membersThat(union, func(m *types.Type) bool { return literalType(expr, m) != nil })
	case *ast.ArrayLit:
		candidates = membersThat(union, func(m *types.Type) bool { return m.Kind == types.Array })
		natural = func() *types.Type { return c.expression(n, s) }
	case *ast.MapLit:
		candidates = membersThat(union, func(m *types.Type) bool { return m.Kind == types.Map })
		natural = func() *types.Type { return types.ObjectType }
	case *ast.FunctionLit:
		candidates = membersThat(union, func(m *types.Type) bool {
			return m.Kind == types.Function && len(m.Parameters) == len(n.Signature.Parameters) &&
				m.Variadic == n.Signature.Variadic()
		})
		natural = func() *types.Type { return c.signature(n.Signature, nil, s) }
	}

	switch len(candidates) {
	case 0:
		return union, true
	case 1:
		return candidates[0], true
	}
	mistakes := len(c.errors)
	t := natural()
	if len(c.errors) > mistakes {
		return nil, false
	}
	for _, candidate := range candidates {
		if t != nil && types.Identical(candidate, t) {
			return candidate, true
		}
	}
	c.fail(expr.Pos(), "the literal can be %v or %v: convert it to one of them", candidates[0], candidates[1])
	return nil, false
}

func membersThat(union *types.Type, condition func(*types.Type) bool) []*types.Type {
	var list []*types.Type
	for _, member := range union.Members {
		if condition(member) {
			list = append(list, member)
		}
	}
	return list
}

// remaining tells which values of a type switch, or of a sequence of type tests,
// are not included in any of its cases: the members of a union, and nil.
type remaining struct {
	members []*types.Type
	null    bool
}

// exclude removes the values of type t, which is listed in a case.
func (r *remaining) exclude(t *types.Type) {
	if t.Kind == types.Nil || t.Kind == types.Optional || t.Kind == types.Any {
		r.null = false
	}
	r.members = slices.DeleteFunc(r.members, func(member *types.Type) bool { return includes(base(t), member) })
}

func (r *remaining) isEmpty() bool { return len(r.members) == 0 && !r.null }

// includes reports whether all the values of a member of a union are also values
// of type t. This is not the same as being assignable, because a type switch
// does not convert numbers.
func includes(t, member *types.Type) bool {
	switch t.Kind {
	case types.Any:
		return true
	case types.Nil:
		return false
	case types.Interface:
		return types.MissingMethod(member, t) == ""
	case types.Union:
		return slices.ContainsFunc(t.Members, func(other *types.Type) bool { return includes(other, member) })
	}
	return types.Identical(t, member)
}

// variantType returns the type of a value that has one of the given types or,
// if null is true, is nil.
func variantType(list []*types.Type, null bool) *types.Type {
	if slices.Contains(list, types.AnyType) { // because of a mistake
		return types.AnyType
	}
	t := types.UnionOf(list...)
	if null {
		t = types.OptionalOf(t)
	}
	return t
}

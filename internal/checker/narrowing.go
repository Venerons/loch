package checker

import (
	"maps"
	"slices"

	"github.com/venerons/loch/internal/ast"
	"github.com/venerons/loch/internal/types"
)

// typeTest checks "value is type", and returns what is known when it is true and
// when it is false: if the value is a variable, it has a more precise type.
func (c *Checker) typeTest(n *ast.TypeTest, s *scope) (yes, no flow) {
	current, t := c.expression(n.Value, s), c.resolve(n.Type, s)
	n.Static = t
	declared := current
	variable := findVariable(n.Value, s)
	if variable != nil {
		// In "if x is int { ... } else if x is string { ... }", the second test
		// can be useless, but it is not a mistake.
		declared = variable.typ
	}
	if !hasDynamicType(declared) && !hasDynamicType(current) {
		c.fail(n.Pos(), "is requires a value of type any, or of an interface or union type, not %v", current)
		return c.flow, c.flow
	}
	mistakes := len(c.errors)
	c.possibleType(n.Pos(), current, t)
	yes, no = c.flow, c.flow
	if variable == nil || !variable.canBeNarrowed(s) || len(c.errors) > mistakes {
		return yes, no
	}

	yes.narrow(variable, intersection(current, t))
	if base(current).Kind == types.Union {
		others := remaining{members: slices.Clone(base(current).Members), null: current.Kind == types.Optional}
		no.exclude(variable, others, t)
	} else if includes(base(t), base(current)) && base(current).Kind != types.Any {
		no.exclude(variable, remaining{[]*types.Type{base(current)}, current.Kind == types.Optional}, t)
	}
	return yes, no
}

// exclude records that a variable, which can have the given values, does not
// have type t. If no value remains, the execution never gets here: this is how
// a function can end after having considered all the members of a union.
func (f *flow) exclude(variable *symbol, values remaining, t *types.Type) {
	values.exclude(t)
	switch {
	case values.isEmpty():
		f.unreachable = true
	case len(values.members) > 0: // there is no type for nil alone
		f.narrow(variable, variantType(values.members, values.null))
	}
}

// intersection returns the type of the values that belong to both types. The
// first one is that of the value of a type test, and the second is the one that
// the test requires.
func intersection(value, t *types.Type) *types.Type {
	var list []*types.Type
	for _, one := range variants(value) {
		for _, other := range variants(t) {
			if canBe(one, other) {
				list = append(list, commonValues(one, other))
			}
		}
	}
	canBeNil := func(t *types.Type) bool { return t.Kind == types.Optional || t.Kind == types.Any }
	return variantType(list, canBeNil(value) && canBeNil(t))
}

// variants returns the members of a union, or the type itself for the others.
func variants(t *types.Type) []*types.Type {
	if t = base(t); t.Kind == types.Union {
		return t.Members
	}
	return []*types.Type{t}
}

// commonValues is intersection for two types that are neither unions nor
// optional, and have some values in common.
func commonValues(value, t *types.Type) *types.Type {
	switch {
	case t.Kind == types.Any:
		return value
	case t.Kind != types.Interface || value.Kind == types.Any || value.Kind == types.Parameter:
		return t
	case value.Kind != types.Interface || types.MissingMethod(value, t) == "":
		return value
	case types.MissingMethod(t, value) == "":
		return t
	}
	// The value implements both interfaces.
	methods := maps.Clone(value.Methods)
	maps.Copy(methods, t.Methods)
	return &types.Type{Kind: types.Interface, Methods: methods}
}

// joinTypes returns the type of a variable at a point that can be reached in two
// ways, given the more precise types that it has in each of them. It is nil if
// nothing more is known than its declared type.
func joinTypes(declared, a, b *types.Type) *types.Type {
	if types.Identical(a, b) {
		return a
	}
	canBeNil := a.Kind == types.Optional || b.Kind == types.Optional
	if base(declared).Kind == types.Union {
		t := variantType([]*types.Type{base(a), base(b)}, canBeNil)
		if types.Identical(t, declared) {
			return nil
		}
		return t
	}
	// Unions are never inferred for the variables of other types.
	if declared.Kind == types.Optional && !canBeNil {
		return declared.Element
	}
	return nil
}

// keepsType reports whether an update with the given value, such as x += 1,
// certainly gives to a variable of type t a value of the same type.
func keepsType(t *types.Type, value ast.Expr) bool {
	_, isInt := value.(*ast.IntLit)
	return t == types.StringType || isInt && t.IsPredeclaredNumber()
}

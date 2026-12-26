package interp

import (
	"slices"

	"github.com/venerons/loch/internal/token"
	"github.com/venerons/loch/internal/types"
)

// actual returns the type denoted by a type recorded by the checker, which can
// mention type parameters if the current function is generic: they stand for the
// type arguments of this call.
func (f *frame) actual(t *types.Type) *types.Type {
	if instance := f.function.instance; instance != nil {
		return instance.Actual(t)
	}
	return t
}

// instantiate gives to a generic function the type arguments found by the
// checker. They are explicit if the program has written them in brackets.
func (in *Interpreter) instantiate(pos token.Position, generic *Function, instance *types.Instance, explicit bool, f *frame) *Function {
	if current := f.function.instance; current != nil && instance != nil {
		instance = current.ActualInstance(instance)
	}
	if instance == nil || instance.Generic != generic.generic {
		instance = instantiateAgain(pos, generic.generic, instance, explicit)
	}
	function := *generic
	function.typ, function.instance = instance.Type, instance
	return &function
}

// instantiateAgain returns the instance to use when a function that has already
// been checked calls a generic one, and the interactive session has declared the
// latter again in the meantime. The old instance is nil if it was not generic.
//
// If the number of type parameters has not changed, neither do the arguments:
// probably, only the body of the function is different. Otherwise they are any,
// as in the dynamic code, unless the program has written them.
func instantiateAgain(pos token.Position, g *types.Generic, old *types.Instance, explicit bool) *types.Instance {
	arguments := slices.Repeat([]*types.Type{types.AnyType}, len(g.Parameters))
	if old != nil && len(old.Arguments) == len(g.Parameters) {
		arguments = old.Arguments
	} else if explicit {
		throw(pos, types.TypeError, "wrong number of type arguments for %s: %d instead of %d", g.Name, len(old.Arguments), len(g.Parameters))
	}
	instance := g.Instantiate(arguments)
	for i, parameter := range g.Parameters {
		if constraint := instance.Actual(parameter.Constraint); !arguments[i].Satisfies(constraint) {
			throw(pos, types.TypeError, "%v does not satisfy %v, the constraint of %s", arguments[i], constraint, parameter.Name)
		}
	}
	return instance
}

// hasType reports whether a value is of the given type, without converting it.
func hasType(v Value, t *types.Type) bool {
	switch {
	case t.Kind == types.Any:
		return true
	case v.isNil():
		return t.Kind == types.Nil || t.Kind == types.Optional
	case t.Kind == types.Optional:
		return hasType(v, t.Element)
	case t.Kind == types.Interface:
		return types.MissingMethod(v.typ, t) == ""
	case t.Kind == types.Union:
		return slices.ContainsFunc(t.Members, func(member *types.Type) bool { return hasType(v, member) })
	}
	return types.Identical(v.typ, t)
}

// conform returns a value as it must be stored where a type is required, such as
// in a variable: if necessary, it is converted to a wider numeric type. It
// returns false if the value cannot be used there.
//
// Nothing distinguishes the values that come from dynamic code, which the
// checker could not verify, from the others: they are all examined. In most
// cases, the first comparison is enough.
func conform(v Value, t *types.Type) (result Value, ok bool) {
	switch {
	case v.typ == t || t.Kind == types.Any:
		return v, true
	case v.isNil():
		return v, t.Kind == types.Optional || t.Kind == types.Nil
	case t.Kind == types.Optional:
		return conform(v, t.Element)
	case t.Kind == types.Union:
		switch chosen := t.Choose(v.typ); chosen {
		case nil:
			return v, false
		case v.typ:
			return v, true
		default:
			return convertNumber(v, chosen), true
		}
	case !types.Assignable(v.typ, t):
		return v, false
	case t.IsNumeric():
		return convertNumber(v, t), true
	}
	return v, true
}

// store returns the value to be stored where a type is required, or throws an
// error if it is not possible. The description tells where.
func store(pos token.Position, v Value, t *types.Type, where string) Value {
	result, ok := conform(v, t)
	if !ok {
		throwNotStorable(pos, v, t, where)
	}
	return result
}

func throwNotStorable(pos token.Position, v Value, t *types.Type, where string) {
	throw(pos, types.TypeError, "cannot use %s as %v in %s", v.typeName(), t, where)
}

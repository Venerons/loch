package interp

import (
	"slices"

	"github.com/venerons/loch/internal/token"
	"github.com/venerons/loch/internal/types"
)

// actual returns the type denoted by a type recorded by the checker, which can
// mention type parameters if the current function is generic: they stand for the
// type arguments of this call.
func (in *Interpreter) actual(t *types.Type) *types.Type {
	if instance := in.instance(); instance != nil {
		return instance.Actual(t)
	}
	return t
}

// instance returns the generic function being executed, or the type of the
// receiver of the current method, with its type arguments. It is nil if there
// are none.
func (in *Interpreter) instance() *types.Instance {
	if calls := in.current.calls; len(calls) > 0 {
		return calls[len(calls)-1].instance
	}
	return nil
}

// instantiate gives to a generic function the type arguments found by the
// checker.
func (in *Interpreter) instantiate(generic Value, instance *types.Instance) Value {
	if current := in.instance(); current != nil {
		instance = current.ActualInstance(instance)
	}
	function := *generic.asFunction()
	function.typ, function.instance = instance.Type, instance
	return functionValue(&function)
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
func store(pos token.Position, v Value, t *types.Type, format string, args ...any) Value {
	result, ok := conform(v, t)
	if !ok {
		throw(pos, types.TypeError, "cannot use %s as %v in "+format, append([]any{v.typeName(), t}, args...)...)
	}
	return result
}

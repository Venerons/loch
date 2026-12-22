package interp

import (
	"github.com/venerons/loch/internal/token"
	"github.com/venerons/loch/internal/types"
)

// callMetamethod calls a metamethod of a value (SPEC.md, "Metamethods") and
// returns its result, or nil if there is none. If the type of the value does not
// declare the metamethod, ok is false.
func (in *Interpreter) callMetamethod(pos token.Position, x Value, name string, arguments ...Value) (result Value, ok bool) {
	method := in.metamethod(x, name)
	if method == nil {
		return nilValue, false
	}
	checkArguments(pos, method, arguments)
	if results := in.invoke(pos, method, arguments); len(results) > 0 {
		return results[0], true
	}
	return nilValue, true
}

// metamethod returns a metamethod of a value, or nil if there is none.
func (in *Interpreter) metamethod(x Value, name string) *Function {
	if x.isNil() || x.typ.Metamethod(name) == nil { // the most common case
		return nil
	}
	method, ok := in.method(x, name)
	if !ok {
		return nil
	}
	return method.asFunction()
}

// method returns a method declared for the type of a value, not considering
// embedded fields.
func (in *Interpreter) method(x Value, name string) (Value, bool) {
	declared := x.typ
	if declared.Instance != nil {
		declared = declared.Instance.Generic.Type // the methods are in common
	}
	if method, ok := in.methods[declared][name]; ok {
		return bind(method, x), true
	}
	return nilValue, false
}

// operatorMetamethod computes "x operator y" with a metamethod of x or, if the
// order of the operands is not important, of y.
func (in *Interpreter) operatorMetamethod(pos token.Position, operator token.Kind, x, y Value) (result Value, ok bool) {
	name := types.OperatorMetamethod(operator)
	if name == "" || x.isNil() || y.isNil() {
		return nilValue, false
	}
	result, ok = in.callMetamethod(pos, x, name, y)
	if !ok && (operator == token.Plus || operator == token.Star) {
		result, ok = in.callMetamethod(pos, y, name, x)
	}
	return result, ok
}

// equalityMetamethod compares two values with a metamethod, if they are of the
// same type and it declares one.
func (in *Interpreter) equalityMetamethod(pos token.Position, x, y Value) (result, ok bool) {
	if x.isNil() || x.typ != y.typ {
		return false, false
	}
	switch name := x.typ.EqualityMetamethod(); name {
	case "":
		return false, false
	case "__eq":
		value, ok := in.callMetamethod(pos, x, name, y)
		return ok && value.asBool(), ok
	default:
		value, ok := in.callMetamethod(pos, x, name, y)
		return ok && value.asInt() == 0, ok
	}
}

// orderMetamethod is like equalityMetamethod, for the operators <, <=, > and >=.
func (in *Interpreter) orderMetamethod(pos token.Position, operator token.Kind, x, y Value) (result, ok bool) {
	if x.isNil() || x.typ != y.typ {
		return false, false
	}
	order, ok := in.callMetamethod(pos, x, "__compare", y)
	return ok && compare(operator, order.asInt(), 0), ok
}

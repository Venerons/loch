package interp

import (
	"math"

	"github.com/venerons/loch/internal/token"
	"github.com/venerons/loch/internal/types"
)

func (in *Interpreter) unaryOperation(pos token.Position, operator token.Kind, x Value) Value {
	switch {
	case operator == token.Not && x.kind() == types.Bool:
		return boolValue(!x.asBool())
	case operator == token.Plus && x.isNumber():
		return x
	case operator == token.Minus && x.kind() == types.Float:
		return Value{typ: x.typ, bits: math.Float64bits(-x.asFloat())}
	case operator == token.Minus && x.isInteger():
		return numberValue(x.typ, -x.asInt())
	case operator == token.Caret && x.isInteger():
		return numberValue(x.typ, ^x.asInt())
	}
	if x.isNil() {
		throw(pos, types.NilError, "cannot apply %v to nil", operator)
	}
	if operator == token.Minus {
		if result, ok := in.callMetamethod(pos, x, "__neg"); ok {
			return result
		}
	}
	throw(pos, types.TypeError, "cannot apply %v to %s", operator, x.typeName())
	return nilValue
}

// commonType returns the type in which an operation between two numbers or two
// strings is performed, or nil if there is none.
func commonType(x, y Value) *types.Type {
	if x.isNil() || y.isNil() {
		return nil
	}
	return types.Common(x.typ, y.typ)
}

// binaryOperation computes "x operator y", for all the operators that always
// evaluate both operands.
func (in *Interpreter) binaryOperation(pos token.Position, operator token.Kind, x, y Value) Value {
	switch operator {
	case token.Equal:
		return boolValue(in.equal(pos, x, y))
	case token.NotEqual:
		return boolValue(!in.equal(pos, x, y))
	case token.Less, token.LessEqual, token.Greater, token.GreaterEqual:
		return boolValue(in.ordered(pos, operator, x, y))
	}

	if result, ok := arithmetic(pos, operator, x, y); ok {
		return result
	}
	if result, ok := in.operatorMetamethod(pos, operator, x, y); ok {
		return result
	}
	throwNotApplicable(pos, operator, x, y)
	return nilValue
}

// arithmetic computes "x operator y" for numbers and strings. It returns false if
// the operator cannot be applied to them, or if they are something else.
func arithmetic(pos token.Position, operator token.Kind, x, y Value) (result Value, ok bool) {
	if t := commonType(x, y); t != nil {
		switch {
		case t.Kind == types.String && operator == token.Plus:
			return Value{typ: t, ref: x.asString() + y.asString()}, true
		case t.Kind == types.Float:
			if result, ok := floatOperation(operator, x.asFloat(), y.asFloat()); ok {
				return Value{typ: t, bits: math.Float64bits(result)}, true
			}
		case t.Kind != types.String:
			return numberValue(t, integerOperation(pos, operator, x.asInt(), y.asInt())), true
		}
	}
	return nilValue, false
}

func throwNotApplicable(pos token.Position, operator token.Kind, x, y Value) {
	errorType := types.TypeError
	if x.isNil() || y.isNil() {
		errorType = types.NilError
	}
	if operator == token.Plus {
		throw(pos, errorType, "cannot add %s and %s", x.typeName(), y.typeName())
	}
	throw(pos, errorType, "cannot apply %v to %s and %s", operator, x.typeName(), y.typeName())
}

// integerOperation computes an operation between integers. In Go, as in Loch,
// integers wrap around on overflow.
func integerOperation(pos token.Position, operator token.Kind, x, y int64) int64 {
	switch operator {
	case token.Plus:
		return x + y
	case token.Minus:
		return x - y
	case token.Star:
		return x * y
	case token.Slash, token.Percent:
		if y == 0 {
			throw(pos, types.DivisionError, "division by zero")
		}
		if operator == token.Slash {
			return x / y
		}
		return x % y
	case token.Amp:
		return x & y
	case token.Pipe:
		return x | y
	case token.Caret:
		return x ^ y
	}

	if y < 0 {
		throw(pos, types.TypeError, "the shift count %d is negative", y)
	}
	if operator == token.ShiftLeft {
		return x << y
	}
	return x >> y
}

// floatOperation computes an operation between floats. It returns false if the
// operator is only defined for integers.
func floatOperation(operator token.Kind, x, y float64) (result float64, ok bool) {
	switch operator {
	case token.Plus:
		return x + y, true
	case token.Minus:
		return x - y, true
	case token.Star:
		return x * y, true
	case token.Slash:
		return x / y, true
	}
	return 0, false
}

// equal implements the == operator (SPEC.md, "Comparison").
func (in *Interpreter) equal(pos token.Position, x, y Value) bool {
	if x.typ == y.typ { // the most common cases, which need no other examination
		switch x.typ {
		case types.IntType:
			return x.asInt() == y.asInt()
		case types.StringType:
			return x.asString() == y.asString()
		}
	}
	if result, ok := in.equalityMetamethod(pos, x, y); ok {
		return result
	}
	if x.kind() == types.Function && y.kind() == types.Function {
		throw(pos, types.TypeError, "functions cannot be compared")
	}
	if t := commonType(x, y); t != nil {
		switch t.Kind {
		case types.String:
			return x.asString() == y.asString()
		case types.Float:
			return x.asFloat() == y.asFloat()
		}
		return x.asInt() == y.asInt()
	}
	switch x.kind() {
	case types.Array, types.Map, types.Struct, types.Error, types.Task, types.Channel, types.Iterator, types.Mutex:
		// These values are compared by identity: ref is a pointer. The type
		// does not matter, since a struct can be seen as a value of several
		// types.
		return x.ref == y.ref
	}
	return x == y
}

// ordered implements the operators <, <=, > and >=.
func (in *Interpreter) ordered(pos token.Position, operator token.Kind, x, y Value) bool {
	if t := commonType(x, y); t != nil {
		switch t.Kind {
		case types.String:
			return compare(operator, x.asString(), y.asString())
		case types.Float:
			return compare(operator, x.asFloat(), y.asFloat())
		}
		return compare(operator, x.asInt(), y.asInt())
	}
	if x.kind() == types.Enum && x.typ == y.typ {
		return compare(operator, x.asInt(), y.asInt())
	}
	if result, ok := in.orderMetamethod(pos, operator, x, y); ok {
		return result
	}
	throw(pos, types.TypeError, "cannot compare %s and %s with %v", x.typeName(), y.typeName(), operator)
	return false
}

func compare[T int64 | float64 | string](operator token.Kind, x, y T) bool {
	switch operator {
	case token.Less:
		return x < y
	case token.LessEqual:
		return x <= y
	case token.Greater:
		return x > y
	default:
		return x >= y
	}
}

// inRange reports whether x is one of the integers from low to high.
func inRange(x Value, low, high int64) bool {
	switch {
	case x.isInteger():
		return low <= x.asInt() && x.asInt() <= high
	case x.kind() == types.Float:
		f := x.asFloat()
		return f == math.Trunc(f) && float64(low) <= f && f <= float64(high)
	}
	return false
}

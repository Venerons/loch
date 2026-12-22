package interp

import (
	"math"

	"github.com/venerons/loch/internal/token"
)

func unaryOperation(pos token.Position, operator token.Kind, x Value) Value {
	switch {
	case operator == token.Not && x.kind() == KindBool:
		return boolValue(!x.asBool())
	case operator == token.Plus && x.isNumber():
		return x
	case operator == token.Minus && x.kind() == KindFloat:
		return Value{typ: x.typ, bits: math.Float64bits(-x.asFloat())}
	case operator == token.Minus && x.isInteger():
		return numberValue(x.typ, -x.asInt())
	case operator == token.Caret && x.isInteger():
		return numberValue(x.typ, ^x.asInt())
	}
	if x.isNil() {
		throw(pos, nilError, "cannot apply %v to nil", operator)
	}
	throw(pos, typeError, "cannot apply %v to %s", operator, x.typeName())
	return nilValue
}

// commonType returns the type in which an operation between two numbers or two
// strings is performed.
//
// Predeclared numeric types are converted to the wider of the two. A declared
// type, such as "type Meters float", only mixes with itself and with values of
// predeclared types that fit in it: adding 1 to a Meters gives a Meters.
func commonType(x, y Value) (t *Type, ok bool) {
	if x.typ == y.typ {
		return x.typ, x.isNumber() || x.kind() == KindString
	}
	if x.kind() == KindString && y.kind() == KindString {
		switch {
		case x.typ == stringType:
			return y.typ, true
		case y.typ == stringType:
			return x.typ, true
		}
		return nil, false
	}
	if !x.isNumber() || !y.isNumber() {
		return nil, false
	}
	narrow, wide := x.typ, y.typ
	if numericRank(narrow.kind) > numericRank(wide.kind) || narrow.kind == wide.kind && isPredeclared(wide) {
		narrow, wide = wide, narrow
	}
	return wide, isPredeclared(narrow)
}

func isPredeclared(t *Type) bool {
	return t == intType || t == floatType || t == byteType
}

// binaryOperation computes "x operator y", for all the operators that always
// evaluate both operands.
func binaryOperation(pos token.Position, operator token.Kind, x, y Value) Value {
	switch operator {
	case token.Equal:
		return boolValue(equal(pos, x, y))
	case token.NotEqual:
		return boolValue(!equal(pos, x, y))
	case token.Less, token.LessEqual, token.Greater, token.GreaterEqual:
		return boolValue(ordered(pos, operator, x, y))
	}

	if t, ok := commonType(x, y); ok {
		switch {
		case t.kind == KindString && operator == token.Plus:
			return Value{typ: t, ref: x.asString() + y.asString()}
		case t.kind == KindFloat:
			if result, ok := floatOperation(operator, x.asFloat(), y.asFloat()); ok {
				return Value{typ: t, bits: math.Float64bits(result)}
			}
		case t.kind != KindString:
			return numberValue(t, integerOperation(pos, operator, x.asInt(), y.asInt()))
		}
	}

	errorType := typeError
	if x.isNil() || y.isNil() {
		errorType = nilError
	}
	if operator == token.Plus {
		throw(pos, errorType, "cannot add %s and %s", x.typeName(), y.typeName())
	}
	throw(pos, errorType, "cannot apply %v to %s and %s", operator, x.typeName(), y.typeName())
	return nilValue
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
			throw(pos, divisionError, "division by zero")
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
		throw(pos, typeError, "the shift count %d is negative", y)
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
func equal(pos token.Position, x, y Value) bool {
	if x.kind() == KindFunction && y.kind() == KindFunction {
		throw(pos, typeError, "functions cannot be compared")
	}
	if t, ok := commonType(x, y); ok {
		switch t.kind {
		case KindString:
			return x.asString() == y.asString()
		case KindFloat:
			return x.asFloat() == y.asFloat()
		}
		return x.asInt() == y.asInt()
	}
	switch x.kind() {
	case KindArray, KindMap, KindStruct, KindError:
		// These values are compared by identity: ref is a pointer. The type
		// does not matter, since a map can be seen as a value of several types.
		return x.ref == y.ref
	}
	return x == y
}

// ordered implements the operators <, <=, > and >=.
func ordered(pos token.Position, operator token.Kind, x, y Value) bool {
	if t, ok := commonType(x, y); ok {
		switch t.kind {
		case KindString:
			return compare(operator, x.asString(), y.asString())
		case KindFloat:
			return compare(operator, x.asFloat(), y.asFloat())
		}
		return compare(operator, x.asInt(), y.asInt())
	}
	if x.kind() == KindEnum && x.typ == y.typ {
		return compare(operator, x.asInt(), y.asInt())
	}
	throw(pos, typeError, "cannot compare %s and %s with %v", x.typeName(), y.typeName(), operator)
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
	case x.kind() == KindFloat:
		f := x.asFloat()
		return f == math.Trunc(f) && float64(low) <= f && f <= float64(high)
	}
	return false
}

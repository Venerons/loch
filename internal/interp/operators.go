package interp

import (
	"math"

	"github.com/venerons/loch/internal/token"
)

func unaryOperation(pos token.Position, operator token.Kind, x Value) Value {
	switch {
	case operator == token.Not && x.kind == KindBool:
		return boolValue(!x.asBool())
	case operator == token.Plus && x.isNumber():
		return x
	case operator == token.Minus && x.kind == KindFloat:
		return floatValue(-x.asFloat())
	case operator == token.Minus && x.isInteger():
		return integerValue(x.kind, -x.asInt())
	case operator == token.Caret && x.isInteger():
		return integerValue(x.kind, ^x.asInt())
	}
	if x.isNil() {
		throw(pos, nilError, "cannot apply %v to nil", operator)
	}
	throw(pos, typeError, "cannot apply %v to %s", operator, x.typeName())
	return nilValue
}

// integerValue creates an int or a byte. If the number is too large for a byte,
// only its lowest 8 bits are kept.
func integerValue(kind Kind, i int64) Value {
	if kind == KindByte {
		return byteValue(byte(i))
	}
	return intValue(i)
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

	switch {
	case x.isInteger() && y.isInteger():
		// The result is a byte only if both operands are.
		kind := KindInt
		if x.kind == KindByte && y.kind == KindByte {
			kind = KindByte
		}
		return integerValue(kind, integerOperation(pos, operator, x.asInt(), y.asInt()))
	case x.isNumber() && y.isNumber():
		if result, ok := floatOperation(operator, x.asFloat(), y.asFloat()); ok {
			return floatValue(result)
		}
	case operator == token.Plus && x.kind == KindString && y.kind == KindString:
		return stringValue(x.asString() + y.asString())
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
	switch {
	case x.kind == KindFunction && y.kind == KindFunction:
		throw(pos, typeError, "functions cannot be compared")
	case x.isInteger() && y.isInteger():
		return x.asInt() == y.asInt()
	case x.isNumber() && y.isNumber():
		return x.asFloat() == y.asFloat()
	}
	// Arrays and maps are compared by identity, since ref is a pointer.
	return x == y
}

// ordered implements the operators <, <=, > and >=.
func ordered(pos token.Position, operator token.Kind, x, y Value) bool {
	switch {
	case x.isInteger() && y.isInteger():
		return compare(operator, x.asInt(), y.asInt())
	case x.isNumber() && y.isNumber():
		return compare(operator, x.asFloat(), y.asFloat())
	case x.kind == KindString && y.kind == KindString:
		return compare(operator, x.asString(), y.asString())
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
	case x.kind == KindFloat:
		f := x.asFloat()
		return f == math.Trunc(f) && float64(low) <= f && f <= float64(high)
	}
	return false
}

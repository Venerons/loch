package interp

import (
	"cmp"
	"math"

	"github.com/venerons/loch/internal/token"
	"github.com/venerons/loch/internal/types"
)

// mathFunctions returns the functions of std/math. They are declared, and
// described, in the file math.loch of the package stdlib.
func (in *Interpreter) mathFunctions() map[string]nativeFunction {
	return map[string]nativeFunction{
		"floor": rounding(math.Floor),
		"ceil":  rounding(math.Ceil),
		"round": rounding(math.Round),

		"abs": func(pos token.Position, arguments []Value) []Value {
			x := arguments[0]
			switch {
			case x.kind() == types.Float: // the absolute value of -0 is 0
				x.bits = math.Float64bits(math.Abs(x.asFloat()))
			case signOf(pos, x) < 0:
				x = in.unaryOperation(pos, token.Minus, x)
			}
			return []Value{x}
		},
		"sign": func(pos token.Position, arguments []Value) []Value {
			return []Value{intValue(signOf(pos, arguments[0]))}
		},
		"clamp": func(pos token.Position, arguments []Value) []Value {
			x, low, high := arguments[0], arguments[1], arguments[2]
			switch {
			case in.ordered(pos, token.Greater, low, high):
				throw(pos, types.ArgumentError, "the lower limit %s is greater than the upper limit %s",
					in.toString(pos, low), in.toString(pos, high))
			case in.ordered(pos, token.Less, x, low):
				return []Value{low}
			case in.ordered(pos, token.Greater, x, high):
				return []Value{high}
			}
			return []Value{x}
		},

		"sqrt":  floatFunction(math.Sqrt),
		"cbrt":  floatFunction(math.Cbrt),
		"pow":   floatFunction2(math.Pow),
		"exp":   floatFunction(math.Exp),
		"log":   floatFunction(math.Log),
		"log2":  floatFunction(math.Log2),
		"log10": floatFunction(math.Log10),
		"hypot": floatFunction2(math.Hypot),

		"sin":   floatFunction(math.Sin),
		"cos":   floatFunction(math.Cos),
		"tan":   floatFunction(math.Tan),
		"asin":  floatFunction(math.Asin),
		"acos":  floatFunction(math.Acos),
		"atan":  floatFunction(math.Atan),
		"atan2": floatFunction2(math.Atan2),

		"is_nan": func(_ token.Position, arguments []Value) []Value {
			return []Value{boolValue(math.IsNaN(arguments[0].asFloat()))}
		},
		"is_inf": func(_ token.Position, arguments []Value) []Value {
			return []Value{boolValue(math.IsInf(arguments[0].asFloat(), 0))}
		},
	}
}

// signOf returns the sign of a number. A NaN is neither positive nor negative.
func signOf(pos token.Position, x Value) int64 {
	switch {
	case !x.isNumber(): // the program has passed a value of type any
		throw(pos, types.TypeError, "expected a number, not %s", x.typeName())
	case x.kind() != types.Float:
		return int64(cmp.Compare(x.asInt(), 0))
	case x.asFloat() > 0:
		return 1
	case x.asFloat() < 0:
		return -1
	}
	return 0
}

// floatFunction makes a function between floats available to Loch.
func floatFunction(f func(float64) float64) nativeFunction {
	return func(_ token.Position, arguments []Value) []Value {
		return []Value{floatValue(f(arguments[0].asFloat()))}
	}
}

func floatFunction2(f func(x, y float64) float64) nativeFunction {
	return func(_ token.Position, arguments []Value) []Value {
		return []Value{floatValue(f(arguments[0].asFloat(), arguments[1].asFloat()))}
	}
}

// rounding is like floatFunction, but the result is converted to an int.
func rounding(f func(float64) float64) nativeFunction {
	return func(pos token.Position, arguments []Value) []Value {
		return []Value{convert(pos, floatValue(f(arguments[0].asFloat())), types.IntType)}
	}
}

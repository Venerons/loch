package interp

import (
	"fmt"
	"math/big"
	"strconv"
	"strings"

	"github.com/venerons/loch/internal/token"
	"github.com/venerons/loch/internal/types"
)

// maxDecimals limits the decimal places of a number. The other digits of a float
// would almost always be zeros.
const maxDecimals = 1000

// formatFunctions returns the functions of std/fmt. They are declared, and
// described, in the file fmt.loch of the package stdlib.
func (in *Interpreter) formatFunctions() map[string]nativeFunction {
	return map[string]nativeFunction{
		"fixed":      decimalFunction(fixed),
		"scientific": decimalFunction(scientific),
		"grouped": func(_ token.Position, arguments []Value) []Value {
			digits, isNegative := strings.CutPrefix(strconv.FormatInt(arguments[0].asInt(), 10), "-")
			var groups []string
			for len(digits) > 3 {
				groups = append([]string{digits[len(digits)-3:]}, groups...)
				digits = digits[:len(digits)-3]
			}
			text := strings.Join(append([]string{digits}, groups...), arguments[1].asString())
			if isNegative {
				text = "-" + text
			}
			return []Value{stringValue(text)}
		},
		"to_base": func(pos token.Position, arguments []Value) []Value {
			base := checkBase(pos, arguments[1])
			return []Value{stringValue(strconv.FormatInt(arguments[0].asInt(), base))}
		},
		"from_base": func(pos token.Position, arguments []Value) []Value {
			text, base := arguments[0].asString(), checkBase(pos, arguments[1])
			n, err := strconv.ParseInt(text, base, 64)
			if err != nil {
				throw(pos, types.ConversionError, "cannot convert %q to int in base %d", text, base)
			}
			return []Value{intValue(n)}
		},
	}
}

func checkBase(pos token.Position, base Value) int {
	b := base.asInt()
	if b < 2 || b > 36 {
		throw(pos, types.ArgumentError, "the base must be from 2 to 36, not %d", b)
	}
	return int(b)
}

// decimalFunction makes a function that writes a number with some decimal places
// available to Loch.
//
// These functions use fractions of the package math/big, which represent any
// float exactly, because strconv.FormatFloat rounds halfway cases to the nearest
// even digit: 2.5 would become 2, while the function round of std/math returns 3.
func decimalFunction(f func(x *big.Rat, decimals int) string) nativeFunction {
	return func(pos token.Position, arguments []Value) []Value {
		x, decimals := arguments[0].asFloat(), arguments[1].asInt()
		if decimals < 0 || decimals > maxDecimals {
			throw(pos, types.ArgumentError, "the decimal places must be from 0 to %d, not %d", maxDecimals, decimals)
		}
		exact := new(big.Rat).SetFloat64(x)
		if exact == nil { // infinity or NaN
			return []Value{stringValue(types.FormatFloat(x))}
		}
		return []Value{stringValue(f(exact, int(decimals)))}
	}
}

func fixed(x *big.Rat, decimals int) string {
	text := x.FloatString(decimals) // it rounds halfway cases away from zero
	if !strings.ContainsAny(text, "123456789") {
		return strings.TrimPrefix(text, "-") // -0.00 would be confusing
	}
	return text
}

func scientific(x *big.Rat, decimals int) string {
	// The result is x / 10^exponent, which has one digit before the decimal
	// point, followed by the exponent. To find it, strconv writes all the digits
	// of x, at most 767 for a float, so that no rounding can change it.
	f, _ := x.Float64()
	_, digits, _ := strings.Cut(strconv.FormatFloat(f, 'e', 766, 64), "e")
	exponent, _ := strconv.Atoi(digits)

	text := fixed(scale(x, exponent), decimals)
	if strings.HasPrefix(strings.TrimPrefix(text, "-"), "10") { // 9.99 has become 10.0
		exponent++
		text = fixed(scale(x, exponent), decimals)
	}
	return fmt.Sprintf("%se%+03d", text, exponent)
}

// scale returns x / 10^n.
func scale(x *big.Rat, n int) *big.Rat {
	power, _ := new(big.Rat).SetString(fmt.Sprintf("1e%d", n))
	return new(big.Rat).Quo(x, power)
}

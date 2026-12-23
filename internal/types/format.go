package types

import (
	"math"
	"strconv"
)

// FormatFloat returns the text of a float, which is the same for the interpreter
// and for the messages of the checker. It has the smallest number of digits that
// identify the value, and an exponent only for very large and very small numbers.
func FormatFloat(x float64) string {
	switch {
	case math.IsNaN(x):
		return "nan"
	case math.IsInf(x, 1):
		return "inf"
	case math.IsInf(x, -1):
		return "-inf"
	}
	// A float has about 16 significant digits. From 1e16 on, the last ones before
	// the decimal point would often be zeros in the place of unknown digits, while
	// the exponent makes it clear that the number is approximate.
	if size := math.Abs(x); size == 0 || 1e-6 <= size && size < 1e16 {
		return strconv.FormatFloat(x, 'f', -1, 64)
	}
	return strconv.FormatFloat(x, 'e', -1, 64)
}

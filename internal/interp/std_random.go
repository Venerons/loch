package interp

import (
	"math/rand/v2"

	"github.com/venerons/loch/internal/token"
	"github.com/venerons/loch/internal/types"
)

// newRandom returns a generator of random numbers. Those with the same seed give
// the same numbers.
func newRandom(seed uint64) *rand.Rand {
	return rand.New(rand.NewPCG(seed, 0))
}

// randomFunctions returns the functions of std/random. They are declared, and
// described, in the file random.loch of the package stdlib.
func (in *Interpreter) randomFunctions() map[string]fixedFunction {
	return map[string]fixedFunction{
		"between": func(pos token.Position, first, last, _ Value) Value {
			low, high := first.asInt(), last.asInt()
			if low > high {
				throw(pos, types.ArgumentError, "the lower limit %d is greater than the upper limit %d", low, high)
			}
			// The difference can be too large for an int64, but not for a uint64.
			// The sum wraps around, and gives the right result.
			offset := in.random.Uint64()
			if difference := uint64(high) - uint64(low); difference+1 != 0 {
				offset = in.random.Uint64N(difference + 1)
			}
			return intValue(int64(uint64(low) + offset))
		},
		"fraction": func(token.Position, Value, Value, Value) Value {
			return floatValue(in.random.Float64())
		},
		"seed": func(_ token.Position, seed, _, _ Value) Value {
			in.random = newRandom(uint64(seed.asInt()))
			return nilValue
		},
	}
}

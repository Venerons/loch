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
func (in *Interpreter) randomFunctions() map[string]nativeFunction {
	return map[string]nativeFunction{
		"between": func(pos token.Position, arguments []Value) []Value {
			low, high := arguments[0].asInt(), arguments[1].asInt()
			if low > high {
				throw(pos, types.ArgumentError, "the lower limit %d is greater than the upper limit %d", low, high)
			}
			// The difference can be too large for an int64, but not for a uint64.
			// The sum wraps around, and gives the right result.
			offset := in.random.Uint64()
			if last := uint64(high) - uint64(low); last+1 != 0 {
				offset = in.random.Uint64N(last + 1)
			}
			return []Value{intValue(int64(uint64(low) + offset))}
		},
		"fraction": func(token.Position, []Value) []Value {
			return []Value{floatValue(in.random.Float64())}
		},
		"seed": func(_ token.Position, arguments []Value) []Value {
			in.random = newRandom(uint64(arguments[0].asInt()))
			return nil
		},
	}
}

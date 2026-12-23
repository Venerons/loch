package types

import (
	"math"
	"math/rand"
	"strconv"
	"testing"
)

func TestFormatFloat(t *testing.T) {
	tests := []struct {
		x    float64
		want string
	}{
		{0, "0"},
		{math.Copysign(0, -1), "-0"},
		{4, "4"},
		{-2.5, "-2.5"},
		{0.30000000000000004, "0.30000000000000004"},
		{1e6, "1000000"},
		{-1234567.5, "-1234567.5"},
		{9999999999999998, "9999999999999998"}, // the largest one before 1e16
		{1e16, "1e+16"},
		{-1e16, "-1e+16"},
		{math.MaxInt64, "9.223372036854776e+18"},
		{math.MaxFloat64, "1.7976931348623157e+308"},
		{0.000001, "0.000001"},
		{-0.0000015, "-0.0000015"},
		{math.Nextafter(0.000001, 0), "9.999999999999997e-07"},
		{math.SmallestNonzeroFloat64, "5e-324"},
		{math.Inf(1), "inf"},
		{math.Inf(-1), "-inf"},
		{math.NaN(), "nan"},
	}
	for _, test := range tests {
		if got := FormatFloat(test.x); got != test.want {
			t.Errorf("got %s, want %s", got, test.want)
		}
	}
}

// Whatever the format, the text must identify the value. Without an exponent, all
// the digits of a whole number must be exact.
func TestFormatFloatIsExact(t *testing.T) {
	for range 100_000 {
		x := math.Float64frombits(rand.Uint64())
		if math.IsNaN(x) || math.IsInf(x, 0) {
			continue
		}
		if got, err := strconv.ParseFloat(FormatFloat(x), 64); err != nil || got != x {
			t.Fatalf("%b becomes %s", x, FormatFloat(x))
		}
		whole := float64(rand.Int63n(1e16))
		if got, want := FormatFloat(whole), strconv.FormatInt(int64(whole), 10); whole < 1e16 && got != want {
			t.Fatalf("got %s, want %s", got, want)
		}
	}
}

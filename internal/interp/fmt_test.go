package interp

import (
	"math"
	"math/big"
	"math/rand/v2"
	"strconv"
	"testing"
)

// TestDecimals compares fixed and scientific with the package strconv of Go,
// which only differs in halfway cases.
func TestDecimals(t *testing.T) {
	random := rand.New(rand.NewPCG(1, 2)) // always the same sequence
	for range 20_000 {
		x := math.Float64frombits(random.Uint64()) // of any magnitude
		if random.IntN(2) == 0 {
			x = random.NormFloat64() * 1000
		}
		if math.IsNaN(x) || math.IsInf(x, 0) {
			continue
		}
		decimals := random.IntN(25)
		exact := new(big.Rat).SetFloat64(x)
		// In a halfway case, one more digit is enough to write the exact number.
		isHalfway := func(format byte) bool {
			number, _ := new(big.Rat).SetString(strconv.FormatFloat(x, format, decimals+1, 64))
			return number.Cmp(exact) == 0
		}
		if got, want := scientific(exact, decimals), strconv.FormatFloat(x, 'e', decimals, 64); got != want && !isHalfway('e') {
			t.Fatalf("scientific(%v, %d): got %s, want %s", x, decimals, got, want)
		}
		want := strconv.FormatFloat(x, 'f', decimals, 64)
		if value, _ := strconv.ParseFloat(want, 64); value == 0 {
			want = strconv.FormatFloat(0, 'f', decimals, 64) // without the sign
		}
		if got := fixed(exact, decimals); got != want && !isHalfway('f') {
			t.Fatalf("fixed(%v, %d): got %s, want %s", x, decimals, got, want)
		}
	}
}

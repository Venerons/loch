package interp

import (
	"errors"
	"flag"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/venerons/loch/internal/loader"
)

var (
	programs  = flag.Int("programs", 150, "how many programs TestGeneratedPrograms executes")
	firstSeed = flag.Uint64("seed", 1, "the seed of the first program of TestGeneratedPrograms")
)

// TestGeneratedPrograms executes random programs with the compiler of the package jit
// and without it: the output must be the same. It finds the mistakes in what nobody
// has thought of testing. After a change to the compiler, execute many more programs:
//
//	go test ./internal/interp -run Generated -programs 5000 -seed 1000
//
// The program that reveals a mistake remains in a file, also if the mistake stops the
// test, as a wrong address does.
func TestGeneratedPrograms(t *testing.T) {
	for i := range *programs {
		seed := *firstSeed + uint64(i)
		path := filepath.Join(os.TempDir(), fmt.Sprintf("loch-generated-%d.loch", seed))
		if err := os.WriteFile(path, []byte(generate(seed)), 0o644); err != nil {
			t.Fatal(err)
		}
		want := outputOf(t, path, "off")
		for _, jit := range []string{"all", "verify"} {
			if got := outputOf(t, path, jit); got != want {
				t.Fatalf("seed %d: the result with LOCH_JIT=%s is different: see %s\n%s", seed, jit, path, firstDifference(got, want))
			}
		}
		os.Remove(path)
	}
}

// outputOf executes a program, and returns its output and the error that ends it.
func outputOf(t *testing.T, path, jit string) string {
	program, err := loader.New().Load(path)
	if err != nil {
		t.Fatal(err)
	}
	if mistakes := check(program, false); len(mistakes) > 0 {
		t.Fatalf("the program is not valid: %v", mistakes[0])
	}
	var output strings.Builder
	in := New(&output)
	in.JIT = jit
	if err := in.Run(program); err != nil {
		output.WriteString(err.Error() + "\n")
		var exception *Exception
		if errors.As(err, &exception) {
			output.WriteString(exception.StackTrace())
		}
	}
	return output.String()
}

func firstDifference(got, want string) string {
	x, y := strings.Split(got, "\n"), strings.Split(want, "\n")
	for i := range min(len(x), len(y)) {
		if x[i] != y[i] {
			return "got  " + x[i] + "\nwant " + y[i]
		}
	}
	return "one is longer than the other"
}

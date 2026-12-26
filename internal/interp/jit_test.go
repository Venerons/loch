package interp_test

import (
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/venerons/loch/internal/checker"
	"github.com/venerons/loch/internal/interp"
	"github.com/venerons/loch/internal/loader"
)

// TestJITAndCollector executes generated code for a long time while the garbage
// collector works, which must stop all the goroutines for a moment each time.
func TestJITAndCollector(t *testing.T) {
	path := filepath.Join(t.TempDir(), "main.loch")
	source := `
fn fib(n int) int {
  if n < 2 { return n }
  return fib(n - 1) + fib(n - 2)
}
fn loop(n int) int {
  var total = 0
  for i in 0..<n { total = (total * 31 + i) % 1000003 }
  return total
}
fn mandelbrot(n int) int {
  var inside = 0
  for row in 0..<n {
    var b = 2.0 * row / n - 1
    for column in 0..<n {
      var a = 3.0 * column / n - 2
      var x, y, steps = 0.0, 0.0, 0
      for steps < 50 && x * x + y * y <= 4 {
        x, y = x * x - y * y + a, 2 * x * y + b
        steps++
      }
      if steps == 50 { inside++ }
    }
  }
  return inside
}
fn product(a, b [][]float, n int) float {
  var total = 0.0
  for row in a {
    for j in 0..<n {
      for k, x in row { total += x * b[k][j] }
    }
  }
  return total
}
fn matrix(n int) [][]float {
  var rows [][]float = []
  for i in 0..<n {
    var row []float = []
    for j in 0..<n { row.push((i + j) % 10) }
    rows.push(row)
  }
  return rows
}
println(loop(100000000), fib(40), mandelbrot(500))
println(product(matrix(300), matrix(300), 300))
`
	if err := os.WriteFile(path, []byte(source), 0o644); err != nil {
		t.Fatal(err)
	}
	program, err := loader.New().Load(path)
	if err != nil {
		t.Fatal(err)
	}
	if mistakes := checker.New().Check(program); len(mistakes) > 0 {
		t.Fatal(mistakes)
	}
	done := make(chan struct{})
	finished := make(chan struct{})
	collections, longest := 0, time.Duration(0)
	go func() {
		defer close(finished)
		for {
			select {
			case <-done:
				return
			default:
			}
			start := time.Now()
			runtime.GC()
			longest = max(longest, time.Since(start))
			collections++
		}
	}()
	var text strings.Builder
	start := time.Now()
	err = interp.New(&text).Run(program)
	elapsed := time.Since(start)
	close(done)
	<-finished
	if err != nil || text.String() != "863789 102334155 66358\n546750000\n" {
		t.Errorf("got %q and error %v", text.String(), err)
	}
	t.Logf("%v, %d collections, the longest took %v", elapsed, collections, longest)
}

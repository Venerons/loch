package interp

import (
	"errors"
	"strings"
	"testing"

	"github.com/venerons/loch/internal/loader"
	"github.com/venerons/loch/internal/parser"
)

// runWithError executes a program that must end with an exception.
func runWithError(t *testing.T, source string) *Exception {
	t.Helper()
	tree, err := parser.Parse("test.loch", source)
	if err != nil {
		t.Fatal(err)
	}
	err = New(&strings.Builder{}).Run(&loader.Module{File: tree})
	var thrown *Exception
	if !errors.As(err, &thrown) {
		t.Fatalf("got error %v, want an exception", err)
	}
	return thrown
}

func TestStackTrace(t *testing.T) {
	tests := []struct{ name, source, want string }{
		{"top level", "_ = 1 / 0", ""},
		{"calls", `fn divide(a, b) { return a / b }
var f = fn () { return divide(1, 0) }
f()`, `  at divide (test.loch:1:28)
  at fn (test.loch:2:30)
  at test.loch:3:2
`},
		// Throwing the error again does not change the trace, and neither do
		// the calls made in the meantime.
		{"thrown again", `fn g() { return nil.x }
fn f() { try { g() } catch e { defer println(e); throw e } }
f()`, `  at g (test.loch:1:21)
  at f (test.loch:2:17)
  at test.loch:3:2
`},
		{"through defer", `fn g() { throw_it() }
fn throw_it() { return [1][3] }
fn f() {
  defer println("x")
  g()
}
f()`, `  at throw_it (test.loch:2:27)
  at g (test.loch:1:18)
  at f (test.loch:5:4)
  at test.loch:7:2
`},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			if got := runWithError(t, test.source).StackTrace(); got != test.want {
				t.Errorf("got\n%s\nwant\n%s", got, test.want)
			}
		})
	}
}

func TestLongStackTrace(t *testing.T) {
	trace := runWithError(t, "fn f(n) { return f(n + 1) }\nf(0)").StackTrace()
	lines := strings.Split(strings.TrimSuffix(trace, "\n"), "\n")
	if want := firstTraceLines + 1 + lastTraceLines; len(lines) != want {
		t.Fatalf("got %d lines, want %d:\n%s", len(lines), want, trace)
	}
	if want := "  ... 9986 more calls"; lines[firstTraceLines] != want {
		t.Errorf("got %q, want %q", lines[firstTraceLines], want)
	}
	if want := "  at test.loch:2:2"; lines[len(lines)-1] != want {
		t.Errorf("got last line %q, want %q", lines[len(lines)-1], want)
	}
}

func TestStackTraceOfImportedModule(t *testing.T) {
	program, err := loader.New().Load("../../testdata/modules/lib/uses_fails.loch")
	if err != nil {
		t.Fatal(err)
	}
	var thrown *Exception
	if err = New(&strings.Builder{}).Run(program); !errors.As(err, &thrown) {
		t.Fatalf("got error %v, want an exception", err)
	}
	want := `  at check (../../testdata/modules/lib/fails.loch:2:13)
  at ../../testdata/modules/lib/fails.loch:4:6
  at ../../testdata/modules/lib/uses_fails.loch:2:8
`
	if got := thrown.StackTrace(); got != want {
		t.Errorf("got\n%s\nwant\n%s", got, want)
	}
}

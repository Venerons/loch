package interp

import (
	"strings"
	"testing"
	"time"

	"github.com/venerons/loch/internal/loader"
	"github.com/venerons/loch/internal/parser"
	"github.com/venerons/loch/internal/token"
)

// parseProgram returns a program made of a single module, already checked.
func parseProgram(t *testing.T, source string) *loader.Module {
	t.Helper()
	tree, err := parser.Parse("main.loch", source)
	if err != nil {
		t.Fatal(err)
	}
	program, err := loader.New().LoadImports(tree, "")
	if err != nil {
		t.Fatal(err)
	}
	for _, mistake := range check(program, false) {
		t.Fatal(mistake)
	}
	return program
}

// TestAwait verifies that the other tasks run while one waits for an external
// operation. To control when it ends, read_file is replaced by a function that
// waits for a signal, and remove_file by one that sends it.
func TestAwait(t *testing.T) {
	const start = `import . "std/os"
import "std/time"
var ch = channel[int]()
`
	tests := []struct{ name, source, output, err string }{
		{"other tasks run", `
var t = spawn fn () { println(read_file("")) }()
time.sleep(0)
println("waiting")
remove_file("")
t.wait()`, "waiting\ncontent\n", ""},
		{"the main program waits", `
spawn fn () { println("task"); remove_file("") }()
println(read_file(""))`, "task\ncontent\n", ""},
		// The program ends when the main program does, even if a task is waiting.
		{"abandoned", `
spawn read_file("")
time.sleep(0)
println("end")`, "end\n", ""},
		{"not a deadlock", `
spawn fn () { time.sleep(0.01); remove_file("") }()
spawn fn () { read_file(""); ch.send(1) }()
println(ch.receive())`, "1\n", ""},
		{"deadlock after an operation", `
spawn fn () { read_file(""); println("read") }()
remove_file("")
ch.receive()`, "read\n", "deadlock"},
		{"timeout", `
var t = spawn read_file("")
try { t.wait(0.01) } catch e { println(e) }
remove_file("")
println(t.wait())`, "TimeoutError: the task has not ended within 0.01 seconds\ncontent\n", ""},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			var output strings.Builder
			in := New(&output)
			signal := make(chan bool, 1)
			functions := in.libraryFunctions["std/os"]
			functions["read_file"] = func(pos token.Position, _ []Value) []Value {
				in.await(pos, func() { <-signal })
				return []Value{stringValue("content")}
			}
			functions["remove_file"] = func(token.Position, []Value) []Value {
				signal <- true
				return nil
			}
			err := in.Run(parseProgram(t, start+test.source))
			if got := output.String(); got != test.output {
				t.Errorf("got output %q, want %q", got, test.output)
			}
			if err == nil && test.err != "" || err != nil && (test.err == "" || !strings.Contains(err.Error(), test.err)) {
				t.Errorf("got error %v, want %q", err, test.err)
			}
		})
	}
}

// TestAbandonedOperation verifies that the main program is not woken up by an
// operation of a previous entry of an interactive session, which it was waiting
// for when the entry was terminated.
func TestAbandonedOperation(t *testing.T) {
	var output strings.Builder
	in := New(&output)
	signal := make(chan bool)
	in.libraryFunctions["std/os"]["read_file"] = func(pos token.Position, _ []Value) []Value {
		in.await(pos, func() { <-signal })
		return []Value{stringValue("content")}
	}
	err := in.RunEntry(parseProgram(t, `import . "std/os"
import "std/errors"
spawn fn () { throw errors.new("failed") }()
read_file("")`))
	if err == nil || !strings.Contains(err.Error(), "failed") {
		t.Fatalf("got error %v", err)
	}

	close(signal) // the operation is completed during the next entry
	begin := time.Now()
	if err := in.RunEntry(parseProgram(t, `import "std/time"
time.sleep(0.05)`)); err != nil {
		t.Fatal(err)
	}
	if elapsed := time.Since(begin); elapsed < 50*time.Millisecond {
		t.Errorf("sleep has ended after %v", elapsed)
	}
}

func TestExit(t *testing.T) {
	tests := []struct {
		name, source, output string
		status               int
	}{
		{"main program", `println("a"); exit(3); println("b")`, "a\n", 3},
		{"success", `exit(0); println("b")`, "", 0},
		{"no deferred calls", `
try {
  defer println("deferred")
  exit(4)
} catch { println("caught") }`, "", 4},
		{"function", `
fn f() { defer println("deferred"); exit(5) }
f()`, "", 5},
		{"task", `
var t = spawn fn () { exit(6) }()
t.wait()
println("b")`, "", 6},
		{"iterator", `
fn numbers() iter[int] { defer println("deferred"); yield 1; exit(7) }
for n in numbers() { println(n) }`, "1\n", 7},
		// Nobody has waited for the task, but this is not reported.
		{"failed task", `
import "std/time"
fn fail() int { return 1 / 0 }
var t = spawn fail()
time.sleep(0)
exit(8)`, "", 8},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			var output strings.Builder
			source := strings.Replace(test.source, "\nimport", "import", 1)
			err := New(&output).Run(parseProgram(t, `import . "std/os"`+"\n"+source))
			exit, ok := err.(*Exit)
			if !ok || exit.Status != test.status {
				t.Errorf("got error %v, want status %d", err, test.status)
			}
			if got := output.String(); got != test.output {
				t.Errorf("got output %q, want %q", got, test.output)
			}
		})
	}
}

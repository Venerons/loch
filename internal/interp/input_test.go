package interp

import (
	"io"
	"strings"
	"testing"
	"testing/iotest"
)

func TestInput(t *testing.T) {
	tests := []struct{ name, input, source, output string }{
		{"line endings", "a\r\nb\rc\n\nd", `
for line in io.input_lines() { println("${[line]}") }`, "[\"a\"]\n[\"b\\rc\"]\n[\"\"]\n[\"d\"]\n"},
		{"rest without the last newline", "a\nb\r\nc", `
io.read_line()
println([io.read_all()], io.read_line())`, "[\"b\\r\\nc\"] nil\n"},
		{"long line", strings.Repeat("x", 200_000) + "\ny", `
println((io.read_line() ?? "").length, io.read_line())`, "200000 y\n"},
	}
	for _, test := range tests {
		// The result must not depend on how the input is divided into blocks.
		readers := map[string]io.Reader{
			"whole":     strings.NewReader(test.input),
			"in halves": iotest.HalfReader(strings.NewReader(test.input)),
			"in bytes":  iotest.OneByteReader(strings.NewReader(test.input)),
		}
		for how, reader := range readers {
			t.Run(test.name+", "+how, func(t *testing.T) {
				var output strings.Builder
				in := New(&output)
				in.Input = NewInput(reader)
				if err := in.Run(parseProgram(t, `import "std/io"`+test.source)); err != nil {
					t.Fatal(err)
				}
				if got := output.String(); got != test.output {
					t.Errorf("got %q, want %q", got, test.output)
				}
			})
		}
	}
}

func TestInputError(t *testing.T) {
	var output strings.Builder
	in := New(&output)
	in.Input = NewInput(iotest.ErrReader(io.ErrClosedPipe))
	err := in.Run(parseProgram(t, `import "std/io"
import "std/errors"
try { io.read_line() } catch e errors.IOError { println(e) }`))
	want := "IOError: cannot read the input: io: read/write on closed pipe\n"
	if err != nil || output.String() != want {
		t.Errorf("got %q and error %v, want %q", output.String(), err, want)
	}
}

// TestWaitForInput uses an input that is only available when the test writes it,
// like that of a terminal.
func TestWaitForInput(t *testing.T) {
	var output strings.Builder
	in := New(&output)
	reader, writer := io.Pipe()
	in.Input = NewInput(reader)

	// The entry ends while the main program is waiting for a line.
	err := in.RunEntry(parseProgram(t, `import "std/io"
import "std/errors"
spawn fn () { throw errors.new("failed") }()
io.read_line()`))
	if err == nil || !strings.Contains(err.Error(), "failed") {
		t.Fatalf("got error %v", err)
	}

	// The line is not lost: whoever reads the next one receives it.
	go io.WriteString(writer, "first\nsecond\n")
	if line, err := in.Input.ReadLine(); line != "first\n" || err != nil {
		t.Errorf("got %q and error %v, want the first line", line, err)
	}

	// The value of the first expression is printed, as in every entry.
	// A task that is still waiting for a line does not take one that the session
	// has read as an entry.
	err = in.RunEntry(parseProgram(t, `import "std/io"
import "std/time"
io.read_line()
spawn fn () { println("task: ${io.read_line()}") }()
time.sleep(0)`))
	if err != nil {
		t.Fatal(err)
	}
	go io.WriteString(writer, "third\n")
	if line, _ := in.Input.ReadLine(); line != "third\n" {
		t.Errorf("got %q, want the third line", line)
	}
	go io.WriteString(writer, "fourth\n")
	err = in.RunEntry(parseProgram(t, `import "std/time"
time.sleep(0.05)`))
	if err != nil {
		t.Fatal(err)
	}
	if got, want := output.String(), "\"second\"\ntask: fourth\n"; got != want {
		t.Errorf("got %q, want %q", got, want)
	}
}

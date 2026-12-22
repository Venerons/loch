package main

import (
	"strings"
	"testing"
)

func TestInteract(t *testing.T) {
	// Each line of input is followed by the output that it must produce. The
	// input is not part of the output, since it is the terminal that shows it.
	tests := []struct{ name, input, want string }{
		{"empty", "", "> \n"},
		{"values", "var xs = [1, 2]\nxs.length\n\"a\"\nnil\nprintln(1)\n", "> > 2\n> \"a\"\n> nil\n> 1\n> \n"},
		{"several lines", "fn f(x) {\n  return x * 2\n}\nf(4)\n", "> ... ... > 8\n> \n"},
		{"several results", "fn f() (int, int) { return 1, 2 }\nf()\n", "> > 1\n2\n> \n"},
		{"redeclaration", "var x = 1\nvar x = \"b\"\nx\n", "> > > \"b\"\n> \n"},
		{"syntax error", "1 +* 2\n3\n", "> check error: expected an expression, found *\n> 3\n> \n"},
		{"undefined", "x\n1\n", "> check error: undefined: x\n> 1\n> \n"},
		{"exception", "fn f() { return 1 / 0 }\nf()\n2\n",
			"> > DivisionError: division by zero\n  at f (input:1:19)\n  at input:1:2\n> 2\n> \n"},
		{"no newline at the end", "1 + 1", "> 2\n\n"},
		{"incomplete at the end", "fn f() {", "> \ncheck error: expected }, found end of file\n"},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			var output strings.Builder
			interact(strings.NewReader(test.input), &output)
			if output.String() != test.want {
				t.Errorf("got  %q\nwant %q", output.String(), test.want)
			}
		})
	}
}

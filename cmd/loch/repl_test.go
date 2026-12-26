package main

import (
	"os"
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
		{"import", "import \"./lib\"\nlib.next()\nlib.next()\nimport \"./none\"\nlib.count\n",
			"> > 1\n> 2\n> check error: the file none.loch does not exist\n> 2\n> \n"},
		{"check errors", "var xs = [1, 2]\nxs.push(\"four\")\nxs.length + \"a\" + b\nxs\n",
			"> > check error: cannot use \"four\" (string) as int\n" +
				"> check error: cannot add int and string\ncheck error: undefined: b\n> [1, 2]\n> \n"},
		// An entry with mistakes leaves no trace.
		{"rejected entry", "type A int\nfn (a A) m() { }; var x = 1 + \"a\"\nx\nA(1).m()\n",
			"> > check error: cannot add int and string\n> check error: undefined: x\n" +
				"> check error: A has no member m\n> \n"},
		// Tasks proceed while an entry waits, and an error in one of them does not
		// end the session.
		{"tasks", "import \"std/time\"\nfn f(n) { println(\"task\"); return 1 / n }\nspawn f(0)\n1\ntime.sleep(0)\nvar t = spawn f(0)\nvar u = spawn f(1)\nu.wait()\n",
			"> > > > 1\n> task\nDivisionError: division by zero\n  at f (input:1:37)\n  spawned at input:1:8\n" +
				"> > > task\ntask\n1\n> \nDivisionError: division by zero\n  at f (input:1:37)\n  spawned at input:1:16\n"},
		{"deadlock", "var ts = [nil]\nfn f() { return ts[0].wait() }\nts[0] = spawn f()\nts[0].wait()\n1\n",
			"> > > > deadlock: no task can proceed\nthe main program is blocked:\n  at input:1:11\n" +
				"a task is blocked:\n  at f (input:1:27)\n  spawned at input:1:16\n> 1\n> \n"},
		// The operation of an entry ended by a deadlock is withdrawn.
		{"deadlock on a channel", "var ch = channel[int]()\nch.send(1)\nselect { case ch.receive(): println(\"received\"); default: println(\"empty\") }\n",
			"> > deadlock: no task can proceed\nthe main program is blocked:\n  at input:1:8\n> empty\n> \n"},
		// The entries that follow are not executed.
		{"exit", "import \"std/os\"\n1\nos.exit(0)\n2\n", "> > 1\n> "},
		// The entries and the program read the same input.
		{"input", "import \"std/io\"\nvar name = io.read_line()\nAda\nname\nfor line in io.input_lines() { println(line); break }\na\n1\nio.read_line()\n",
			"> > > \"Ada\"\n> a\n> 1\n> nil\n> \n"},
		// The last declaration counts, whether it is an import or not.
		{"imported names", "import . \"std/arrays\"\nfn count(x int) int { return x }\ncount(5)\nimport . \"std/arrays\"\ncount([1], fn (x) bool { return true })\n",
			"> > > 5\n> > 1\n> \n"},
		// The functions see the current variable with a name, also after it has been
		// declared again. If a declaration fails, it can be repeated.
		{"variables of the session", "import \"std/errors\"\nfn bad() int { throw errors.new(\"no\") }\nvar x = bad()\nx\n" +
			"fn read() any { return x }\nread()\nvar x = 3\nread()\n" +
			"var x = \"c\"\nread()\nvar fs = []\nfor i := 0; i < 2; i++ { fs.push(fn () any { x += \"${i}\"; return x }) }\n" +
			"fs[1]()\nx\nfs[0]()\nx\n",
			"> > > Error: no\n  at bad (input:1:16)\n  at input:1:12\n> check error: x is used before its declaration is executed\n> > check error: x is used before its declaration is executed\n> > 3\n> > \"c\"\n> > > \"c1\"\n> \"c1\"\n> \"c10\"\n> \"c10\"\n> \n"},
		// The same goes for the variables that hide predeclared names.
		{"hidden names", "fn bad() int { return 1 / 0 }\nvar len, max = bad(), 2\nmax(1, 2)\nfn bad() int { return 5 }\n" +
			"var max = bad()\nmax\nif true { var n = max; max++; println(n, max) }\nfn f() any { return min(1, 2) }\n" +
			"f()\nvar min = fn (a, b int) int { return a * 100 + b }\nf()\n{ var a = 1; defer fn () { println(\"deferred\", a) }(); a++ }\n" +
			"nil?.x\n",
			"> > DivisionError: division by zero\n  at bad (input:1:25)\n  at input:1:19\n> check error: cannot call int\n> > > 5\n> 5 6\n> > 1\n> > 102\n> deferred 2\n> nil\n> \n"},
		{"hidden library names", "import . \"std/strings\"\nfn f() any { return upper(\"a\") + \"a\".upper() }\nf()\n" +
			"fn upper(s string) string { return \"mine \" }\nf()\n",
			"> > > \"AA\"\n> > \"mine mine \"\n> \n"},
		{"short declarations", "max, a := 1, 2\nmax, b := 3, 4\nmax + a + b\nmin(a, b)\n", "> > > 9\n> 2\n> \n"},
		{"rejected import", "import \"./wrong\"\nimport \"./wrong\"\n",
			"> check error: undefined: x\n> check error: undefined: x\n> \n"},
		{"types of the session", "type A struct { x int }\nfn (a A) double() int { return a.x * 2 }\nvar a = A{x: 2}\na.double()\na.y\n",
			"> > > > 4\n> check error: A has no member y\n> \n"},
	}

	t.Chdir(t.TempDir())
	library := "export var count = 0\nexport fn next() { count++; return count }"
	if err := os.WriteFile("lib.loch", []byte(library), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile("wrong.loch", []byte("println(x)"), 0o644); err != nil {
		t.Fatal(err)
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

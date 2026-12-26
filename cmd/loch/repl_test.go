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
		// Functions continue to use a name that has been declared again with another
		// type: they work if they can, and otherwise throw a TypeError.
		{"other types of operands", "var x = 1\nfn f() { return x + 1 }\nfn g() { x++; return x < 5 }\nfn h() int { return x }\n" +
			"f()\nvar x = 1.5\nf()\ng()\nh()\nvar x = \"a\"\nf()\ng()\n",
			"> > > > > 2\n> > 2.5\n> true\n" +
				"> TypeError: cannot use float as int in the result of the function\n  at h (input:1:21)\n  at input:1:2\n" +
				"> > TypeError: cannot add string and int\n  at f (input:1:19)\n  at input:1:2\n" +
				"> TypeError: cannot add string and int\n  at g (input:1:11)\n  at input:1:2\n> \n"},
		{"other types of collections", "var xs = [1, 2]\nfn f() { return xs[0] }\nfn g() { return xs.get(1) }\nfn h() { xs.push(3) }\nfn n() { return xs.length }\n" +
			"f()\ng()\nvar xs = {}\nn()\nf()\nvar xs = 7\nf()\ng()\nh()\nn()\n",
			"> > > > > > 1\n> 2\n> > 0\n" +
				"> TypeError: cannot use int as string in a key of the map\n  at f (input:1:19)\n  at input:1:2\n" +
				"> > TypeError: cannot index int\n  at f (input:1:19)\n  at input:1:2\n" +
				"> TypeError: int has no member get\n  at g (input:1:20)\n  at input:1:2\n" +
				"> TypeError: int has no member push\n  at h (input:1:13)\n  at input:1:2\n" +
				"> TypeError: int has no member length\n  at n (input:1:20)\n  at input:1:2\n> \n"},
		{"other types of fields", "type P struct { a int }\nvar p = P{a: 1}\nfn f() { return p.a }\nfn g() { p.a = 2 }\n" +
			"type P struct { b, a string }\nvar p = P{b: \"b\", a: \"a\"}\nf()\ng()\n",
			"> > > > > > > \"a\"\n> TypeError: cannot use int as string in field a\n  at g (input:1:12)\n  at input:1:2\n> \n"},
		{"other types of functions", "fn g() int { return 1 }\nfn id[T any](x T) T { return x }\nfn f() { return g() + 1 }\nfn h() { return id[int](1) }\n" +
			"fn g() string { return \"a\" }\nf()\nvar id = 5\nh()\n",
			"> > > > > > TypeError: cannot add string and int\n  at f (input:1:21)\n  at input:1:2\n" +
				"> > TypeError: int does not accept type arguments\n  at h (input:1:19)\n  at input:1:2\n> \n"},
		{"generic functions", "fn g[T any](x T) []T { return [x] }\nfn f(x int) []int { return g(x) }\nfn h() { return g[string](\"a\") }\nfn u(x) { return x.g() }\n" +
			"fn g[T any](x T) []T { return [x, x] }\nf(1)\ntypeof(h())\nu(2)\n" +
			"fn g[T number](x T) []T { return [x * 2] }\nf(1)\nh()\n" +
			"fn g[T, U any](x T) []T { return [] }\ntypeof(u(1))\nh()\n" +
			"fn g(x int) []int { return [x] }\nf(1)\nh()\n",
			"> > > > > > [1, 1]\n> \"[]string\"\n> [2, 2]\n" +
				"> > [2]\n> TypeError: string does not satisfy number, the constraint of T\n  at h (input:1:18)\n  at input:1:2\n" +
				"> > \"[]any\"\n> TypeError: wrong number of type arguments for g: 1 instead of 2\n  at h (input:1:18)\n  at input:1:2\n" +
				"> > [1]\n> TypeError: fn(int) []int does not accept type arguments\n  at h (input:1:18)\n  at input:1:2\n> \n"},
		{"functions that become generic", "import . \"std/arrays\"\nfn g(x int) int { return x }\nfn f() { return g(1) }\nfn h() { return [1].has(1) }\n" +
			"fn g[T any](x T) []T { return [x] }\nfn has[T any](xs []T, x T) string { return typeof(xs) }\nf()\nh()\n",
			"> > > > > > > [1]\n> \"[]int\"\n> \n"},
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

package main

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/venerons/loch/internal/checker"
	"github.com/venerons/loch/internal/interp"
	"github.com/venerons/loch/internal/loader"
)

// runExample executes one of the programs in the directory examples, and returns
// all its output and its exit status. The programs must be valid in strict mode.
func runExample(t testing.TB, path string, arguments ...string) (output string, status int) {
	t.Helper()
	return runExampleWithInput(t, path, "", arguments...)
}

// runExampleWithInput is like runExample, but it also provides the standard input.
func runExampleWithInput(t testing.TB, path, input string, arguments ...string) (output string, status int) {
	t.Helper()
	program, err := loader.New().Load(filepath.Join("..", "..", "examples", path))
	if err != nil {
		t.Fatal(err)
	}
	c := checker.New()
	c.Strict = true
	for _, mistake := range c.Check(program) {
		t.Error(mistake)
	}
	if t.Failed() {
		t.FailNow()
	}
	var text strings.Builder
	in := interp.New(&text)
	in.Arguments = arguments
	in.Input = interp.NewInput(strings.NewReader(input))
	err = in.Run(program)
	var exit *interp.Exit
	if err != nil && !errors.As(err, &exit) {
		t.Fatalf("%v: %v\n%s", arguments, err, text.String())
	}
	if exit != nil {
		status = exit.Status
	}
	return text.String(), status
}

func TestTodo(t *testing.T) {
	file := filepath.Join(t.TempDir(), "list.json")
	t.Setenv("TODO_FILE", file)
	usage := func(command, reason string) string { return command + ": " + reason + "\n\n" }

	// Each step continues from the list left by the previous ones. For the
	// mistakes, the output must only begin with the given text.
	steps := []struct {
		arguments string
		status    int
		output    string
	}{
		{"list", 0, "0 to do\n"},
		{"add buy the milk --due 2020-01-31", 0, "added 1: buy the milk\n"},
		{"add read", 0, "added 2: read\n"},
		{"add --due 2020-01-05 call Ada", 0, "added 3: call Ada\n"},
		{"add --due 9999-12-31 sleep", 0, "added 4: sleep\n"},
		{"done 1", 0, "done: buy the milk\n"},
		{"list", 0, "  3 [ ] call Ada  2020-01-05 (late)\n  4 [ ] sleep     9999-12-31\n  2 [ ] read\n3 to do\n"},
		{"remove 2", 0, "removed: read\n"},
		{"remove 4", 0, "removed: sleep\n"},
		{"list --all", 0, "  3 [ ] call Ada      2020-01-05 (late)\n  1 [x] buy the milk  2020-01-31\n1 to do\n"},
		{"new -d 2027-01-31 dance", 0, "added 4: dance\n"},
		{"rm 4", 0, "removed: dance\n"},
		{"done 2", 1, "todo done: there is no item 2\n"},
		{"", 2, usage("todo", "no command given")},
		{"sing", 2, usage("todo", "unknown command sing")},
		{"add", 2, usage("todo add", "the argument TITLE is missing")},
		{"add x --due 2027-02-30", 2, usage("todo add", "--due: cannot convert \"2027-02-30\" to a date: this day does not exist")},
		{"list --full", 2, usage("todo list", "unknown option --full")},
		{"done milk", 2, usage("todo done", "NUMBER: cannot convert \"milk\" to int")},
		{"done 1 --due 2027-01-31", 2, usage("todo done", "unknown option --due")},
	}
	for _, step := range steps {
		output, status := runExample(t, "todo/main.loch", strings.Fields(step.arguments)...)
		same := output == step.output || step.status != 0 && strings.HasPrefix(output, step.output)
		if status != step.status || !same {
			t.Errorf("todo %s: got status %d and output\n%s\nwant status %d and output\n%s",
				step.arguments, status, output, step.status, step.output)
		}
	}

	for _, content := range []string{"[1", "{}", "[1]", `[{"id": 1}]`} {
		if err := os.WriteFile(file, []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
		output, status := runExample(t, "todo/main.loch", "list")
		if status != 1 || !strings.Contains(output, "is not a valid list") {
			t.Errorf("file %s: got status %d and output\n%s", content, status, output)
		}
	}
}

// writeFiles creates files with the given contents, by path.
func writeFiles(t *testing.T, directory string, files map[string]string) {
	t.Helper()
	for path, content := range files {
		path = filepath.Join(directory, path)
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
	}
}

func TestSite(t *testing.T) {
	source := t.TempDir()
	output := filepath.Join(source, "public") // it must not become part of the site
	writeFiles(t, source, map[string]string{
		"template.html":   "<{{title}}|{{ date }}|{{root}}>\n{{content}}\n",
		"about.md":        "About *me*",
		"posts/old.md":    "---\ntitle: Old & new\ndate: 2027-01-01\n---\n# Hello\n",
		"posts/recent.md": "---\ntitle: Recent\ndate: 2027-02-01\n---\nSee [this](old.md).\n",
		"images/logo.bin": "\xff\x00",
		".hidden/x.md":    "---",
	})
	want := map[string]string{
		"about.html":        "<about||>\n<p>About <em>me</em></p>\n",
		"posts/old.html":    "<Old &amp; new|2027-01-01|../>\n<h1>Hello</h1>\n",
		"posts/recent.html": "<Recent|2027-02-01|../>\n<p>See <a href=\"old.html\">this</a>.</p>\n",
		"images/logo.bin":   "\xff\x00",
		"index.html": "<Index||>\n<ul>\n<li><a href=\"posts/recent.html\">Recent</a> (2027-02-01)</li>\n" +
			"<li><a href=\"posts/old.html\">Old &amp; new</a> (2027-01-01)</li>\n<li><a href=\"about.html\">about</a></li>\n</ul>\n",
	}
	for range 2 { // the second time, the output already exists
		text, status := runExample(t, "site/main.loch", source, output)
		if text != "4 pages, 1 other files\n" || status != 0 {
			t.Fatalf("got status %d and output\n%s", status, text)
		}
		found := 0
		filepath.WalkDir(output, func(path string, entry os.DirEntry, err error) error {
			if err == nil && !entry.IsDir() {
				found++
			}
			return err
		})
		if found != len(want) {
			t.Errorf("the site has %d files instead of %d", found, len(want))
		}
		for path, content := range want {
			got, err := os.ReadFile(filepath.Join(output, path))
			if err != nil || string(got) != content {
				t.Errorf("%s: got %q and error %v, want %q", path, got, err, content)
			}
		}
	}

	// All the wrong pages are reported, and the others are created.
	writeFiles(t, source, map[string]string{"bad.md": "---\ntitle\n---\n", "date.md": "---\ntitle: x\ndate: 2027-02-30\n---\n", "worse.md": "---\ntitle: x\n"})
	text, status := runExample(t, "site/main.loch", source, output)
	if status != 1 || text != "site: bad.md:2: expected \"name: value\"\n"+
		"site: date.md:3: cannot convert \"2027-02-30\" to a date: this day does not exist\n"+
		"site: worse.md:1: the properties are not terminated by ---\n4 pages, 1 other files\n" {
		t.Errorf("got status %d and output\n%s", status, text)
	}
	writeFiles(t, source, map[string]string{"template.html": "{{author}}"})
	text, status = runExample(t, "site/main.loch", source, output)
	if status != 1 || !strings.Contains(text, "template.html: unknown name {{author}}") {
		t.Errorf("got status %d and output\n%s", status, text)
	}
	if text, status := runExample(t, "site/main.loch", filepath.Join(source, "none"), output); status != 1 || !strings.Contains(text, "no such file") {
		t.Errorf("got status %d and output\n%s", status, text)
	}
	if output, status := runExample(t, "site/main.loch"); status != 2 || !strings.HasPrefix(output, "site: the argument SOURCE is missing\n\n") {
		t.Errorf("without arguments: got status %d and output\n%s", status, output)
	}
}

func TestMarkdown(t *testing.T) {
	tests := []struct{ name, markdown, html string }{
		{"empty", "\n\n", ""},
		{"headings", "# A `b`\n###### c\n####### d\n#e", "<h1>A <code>b</code></h1>\n<h6>c</h6>\n<p>####### d\n#e</p>"},
		{"paragraphs", "a\n  b\n\n\nc", "<p>a\nb</p>\n<p>c</p>"},
		{"marks", "**a *b* c** `<*x*>` & \"d\"", "<p><strong>a <em>b</em> c</strong> <code>&lt;*x*&gt;</code> &amp; &quot;d&quot;</p>"},
		{"not marks", "2 * 3 * 4, a*, **b, `c, ``", "<p>2 * 3 * 4, a*, **b, `c, ``</p>"},
		{"links", "[a *b*](x.md) [c](http://d/e.md) [f] (g) ![h](i.png)!",
			`<p><a href="x.html">a <em>b</em></a> <a href="http://d/e.md">c</a> [f] (g) <img src="i.png" alt="h">!</p>`},
		{"lists", "- a\n* b\n1. c\n12. d", "<ul>\n<li>a</li>\n<li>b</li>\n</ul>\n<ol>\n<li>c</li>\n<li>d</li>\n</ol>"},
		{"quotes", "> a\n>\n> - b\n>> c", "<blockquote>\n<p>a</p>\n<ul>\n<li>b</li>\n</ul>\n<blockquote>\n<p>c</p>\n</blockquote>\n</blockquote>"},
		{"code", "```\n# a\n\n<b>\n```\nc\n```\nd", "<pre><code># a\n\n&lt;b&gt;</code></pre>\n<p>c</p>\n<pre><code>d</code></pre>"},
		{"rules", "a\n* * *\n***\n--\n---", "<p>a</p>\n<hr>\n<hr>\n<p>--</p>\n<hr>"},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			source, output := t.TempDir(), t.TempDir()
			writeFiles(t, source, map[string]string{"template.html": "{{content}}", "index.md": test.markdown})
			runExample(t, "site/main.loch", source, output)
			got, err := os.ReadFile(filepath.Join(output, "index.html"))
			if err != nil || string(got) != test.html {
				t.Errorf("got  %q (error: %v)\nwant %q", got, err, test.html)
			}
		})
	}
}

func TestTiny(t *testing.T) {
	examples := []struct{ file, output string }{
		{"tour.tiny", "hello, 42\n2432902008176640000\n2\n2 3 5 7 11 13 17 19 23 29 \n26\nnil\nfn factorial\n"},
		{"fibonacci.tiny", "6765\n"},
	}
	for _, example := range examples {
		output, status := runExample(t, "tiny/main.loch", filepath.Join("..", "..", "examples", "tiny", example.file))
		if output != example.output || status != 0 {
			t.Errorf("%s: got status %d and output\n%s", example.file, status, output)
		}
	}

	file := filepath.Join(t.TempDir(), "test.tiny")
	run := func(source string) (output string, status int) {
		writeFiles(t, filepath.Dir(file), map[string]string{"test.tiny": source})
		return runExample(t, "tiny/main.loch", file)
	}
	programs := []struct{ source, output string }{
		{"", ""},
		{"print(1 + 2 * 3 - -4 % 3 - 2 - 1); print((1 + 2) * 3);", "5\n9\n"},
		{"print(1 < 2 == true && !false || 1 / 0);", "true\n"},
		{"print(false && 1 / 0); print(1 == \"1\"); print(nil == nil); print(print == print);", "false\nfalse\ntrue\ntrue\n"},
		{`print("a\n\"\\" + nil + true + 1); print(length("è😀"));`, "a\n\"\\niltrue1\n2\n"},
		{"let x = 1; if true { let x = 2; print(x); } print(x); if false { } else if true { x = 3; } print(x);", "2\n1\n3\n"},
		{"fn add(a) { return fn (b) { return a + b; }; } print(add(1)(2)); print(add(1)); print(fn () { }());", "3\nfn a function\nnil\n"},
		{"fn even(n) { if n == 0 { return true; } return odd(n - 1); } fn odd(n) { if n == 0 { return false; } return even(n - 1); } print(even(10));", "true\n"},
		{"fn first() { let n = 0; while true { n = n + 1; if n * n > 50 { return n; } } } print(first()); return; print(1);", "8\n"},
		{"let print = 1; // a comment\nlet length = print; ", ""},
	}
	for _, program := range programs {
		if output, status := run(program.source); output != program.output || status != 0 {
			t.Errorf("%s: got status %d and output\n%s", program.source, status, output)
		}
	}

	mistakes := []struct{ source, message string }{
		{"let x = 1;\n  x = y;", ":2:7: undefined: y"},
		{"y = 1;", ":1:1: undefined: y"},
		{"let x = 1; let x = 2;", ":1:12: x is already declared"},
		{"print(\"a\" - 1);", ":1:11: cannot apply - to \"a\" and 1"},
		{"print(-nil);", ":1:7: cannot apply - to nil"},
		{"print(1 / 0);", ":1:9: division by zero"},
		{"while 1 { }", ":1:7: expected true or false, found 1"},
		{"print(1, 2);", ":1:6: expected 1 arguments, found 2"},
		{"fn f(a) { } f();", ":1:14: expected 1 arguments, found 0"},
		{"3();", ":1:2: cannot call 3"},
		{"fn f() { return 1 + f(); } f();", ":1:22: too many nested calls"},
		{"1 = 2;", ":1:1: only variables can be assigned"},
		{"let if = 1;", ":1:5: expected a name, found if"},
		{"print(1)", ":1:9: expected ;, found the end of the program"},
		{"print(;", ":1:7: expected an expression, found ;"},
		{"if true { print(1);", ":1:20: expected an expression, found the end of the program"},
		{"let s = \"abc\n\";", ":1:9: the string is not closed"},
		{`let s = "\q";`, ":1:11: unknown escape sequence"},
		{"let n = 9223372036854775808;", ":1:9: the number 9223372036854775808 is too large"},
		{"let a = 1 # 2;", ":1:11: unexpected character #"},
	}
	for _, mistake := range mistakes {
		want := file + mistake.message + "\n"
		if output, status := run(mistake.source); output != want || status != 1 {
			t.Errorf("%s: got status %d and output %q, want %q", mistake.source, status, output, want)
		}
	}
	if output, status := run(strings.Repeat("(", 5000)); status != 1 || output != "tiny: the program contains too many nested expressions or blocks\n" {
		t.Errorf("nested expressions: got status %d and output\n%s", status, output)
	}
	if output, status := runExample(t, "tiny/main.loch"); status != 2 || !strings.HasPrefix(output, "tiny: the argument PROGRAM is missing\n\n") {
		t.Errorf("without arguments: got status %d and output\n%s", status, output)
	}
}

func TestMaze(t *testing.T) {
	directory := t.TempDir()
	tests := []struct {
		maze   string
		status int
		output string
	}{
		{"SE", 0, "SE\n1 step, cost 1\n"},
		{"S.\n.E\n", 0, "S*\n.E\n2 steps, cost 2\n"},
		// The shortest path is not always the best one.
		{"S9E\n...", 0, "S9E\n***\n4 steps, cost 4\n"},
		{"S2E\n...", 0, "S*E\n...\n2 steps, cost 3\n"},
		// The rows can have different lengths.
		{"S\n1.\n#5E", 0, "S\n**\n#*E\n4 steps, cost 8\n"},
		{"S.\n\n.E", 1, "maze solve: there is no path from S to E\n"},
		{"S#E", 1, "maze solve: there is no path from S to E\n"},
		{"S..", 1, "maze solve: the maze has no E\n"},
		{"", 1, "maze solve: the maze has no S\n"},
		{"SE\n.S", 1, "maze solve: line 2, column 2: the maze has more than one S\n"},
		{"SE\n.0", 1, "maze solve: line 2, column 2: unexpected character \"0\"\n"},
		{"S E", 1, "maze solve: line 1, column 2: unexpected character \" \"\n"},
	}
	for _, test := range tests {
		writeFiles(t, directory, map[string]string{"maze.txt": test.maze})
		output, status := runExample(t, "maze/main.loch", "solve", filepath.Join(directory, "maze.txt"))
		if status != test.status || output != test.output {
			t.Errorf("maze %q: got status %d and output\n%s\nwant status %d and output\n%s",
				test.maze, status, output, test.status, test.output)
		}
	}

	files := []struct{ name, last string }{
		{"small.txt", "12 steps, cost 12"},
		{"swamp.txt", "16 steps, cost 16"},
	}
	for _, file := range files {
		output, status := runExample(t, "maze/main.loch", "solve", filepath.Join("..", "..", "examples", "maze", file.name))
		if status != 0 || !strings.HasSuffix(output, "\n"+file.last+"\n") {
			t.Errorf("%s: got status %d and output\n%s", file.name, status, output)
		}
	}
	if output, status := runExample(t, "maze/main.loch", "solve", filepath.Join(directory, "none.txt")); status != 1 || !strings.HasPrefix(output, "maze solve: ") {
		t.Errorf("missing file: got status %d and output\n%s", status, output)
	}

	// A new maze can always be solved, and depends only on the seed.
	generate := func(size, seed string) string {
		arguments := append([]string{"generate", "--seed", seed}, strings.Fields(size)...)
		output, status := runExample(t, "maze/main.loch", arguments...)
		if status != 0 {
			t.Fatalf("size %s, seed %s: got status %d and output\n%s", size, seed, status, output)
		}
		return output
	}
	for _, size := range []string{"2 2", "2 9", "20 10"} {
		for _, seed := range []string{"1", "2", "-3"} {
			maze := generate(size, seed)
			writeFiles(t, directory, map[string]string{"maze.txt": maze})
			if output, status := runExample(t, "maze/main.loch", "solve", filepath.Join(directory, "maze.txt")); status != 0 {
				t.Errorf("size %s, seed %s: got status %d and output\n%s\nfor the maze\n%s", size, seed, status, output, maze)
			}
		}
	}
	if generate("20 10", "1") != generate("20 10", "1") || generate("20 10", "1") == generate("20 10", "2") {
		t.Error("the new maze does not depend only on the seed")
	}

	mistakes := []struct{ arguments, output string }{
		{"", "maze: no command given"},
		{"solve", "maze solve: the argument FILE is missing"},
		{"generate 20", "maze generate: the argument ROWS is missing"},
		{"generate 1 5", "maze generate: a maze must have from 2 to 100 columns and rows"},
		{"generate 5 101", "maze generate: a maze must have from 2 to 100 columns and rows"},
		{"generate 5 5 --seed one", "maze generate: --seed: cannot convert \"one\" to int"},
	}
	for _, mistake := range mistakes {
		output, status := runExample(t, "maze/main.loch", strings.Fields(mistake.arguments)...)
		if status != 2 || !strings.HasPrefix(output, mistake.output+"\n\n") {
			t.Errorf("maze %s: got status %d and output\n%s", mistake.arguments, status, output)
		}
	}
}

// TestBenchmarks verifies that the program that measures the speed of the
// interpreter works. It does not consider the times.
func TestBenchmarks(t *testing.T) {
	const path = "../benchmarks/main.loch"
	names := func(output string) string {
		var names []string
		for _, line := range strings.Split(strings.TrimSpace(output), "\n") {
			names = append(names, strings.Fields(line)[0])
		}
		return strings.Join(names, " ")
	}
	if output, status := runExample(t, path, "--short"); status != 0 || names(output) != "fib loop range floats arrays structs updates text closures methods sorting library" {
		t.Errorf("got status %d and output\n%s", status, output)
	}
	if output, status := runExample(t, path, "loop", "--short", "fib"); status != 0 || names(output) != "fib loop" {
		t.Errorf("got status %d and output\n%s", status, output)
	}
	if output, status := runExample(t, path, "fibs"); status != 2 || output != "unknown benchmark fibs\n" {
		t.Errorf("got status %d and output\n%s", status, output)
	}
}

// BenchmarkInterpreter executes the program that measures the speed of the
// interpreter. It is used to create the file default.pgo, from which "go build"
// learns what is worth optimizing: see CLAUDE.md.
func BenchmarkInterpreter(b *testing.B) {
	for b.Loop() {
		runExample(b, "../benchmarks/main.loch")
	}
}

const testIssues = `[
	{"number": 1, "title": "Crash on empty files", "state": "open", "labels": [{"name": "bug"}, {"name": "parser"}],
		"assignee": {"login": "grace"}, "milestone": {"title": "1.0", "due_on": "2027-01-31T08:00:00Z"},
		"created_at": "2026-11-02T10:00:00Z", "closed_at": null, "comments": 3},
	{"number": 2, "title": "Add a logo", "state": "open", "labels": [], "assignee": null, "milestone": null,
		"created_at": "2026-12-01T09:00:00Z", "closed_at": null},
	{"number": 3, "title": "Fix a typo", "state": "closed", "labels": [], "assignee": {"login": "alan"},
		"milestone": {"title": "someday", "due_on": null},
		"created_at": "2026-12-03T00:00:00Z", "closed_at": "2026-12-04T00:00:00Z"},
	{"number": 4, "title": "Slow", "state": "closed", "labels": [], "milestone": {"title": "0.9", "due_on": "2026-12-01T08:00:00Z"},
		"created_at": "2026-12-03T00:00:00Z", "closed_at": "2026-12-05T00:00:00Z"},
	{"number": 5, "title": "Perché?", "state": "open", "labels": [{"name": "question"}], "assignee": {"login": "ada"},
		"milestone": {"title": "0.10", "due_on": "2026-12-23T08:00:00Z"}, "created_at": "2026-12-03T00:00:00Z"},
	{"number": 6, "title": "Slow again", "state": "open", "labels": [], "assignee": {"login": "grace"},
		"milestone": {"title": "1.0", "due_on": "2027-01-31T08:00:00Z"}, "created_at": "2026-12-03T00:00:00Z"},
	{"number": 7, "title": "A pull request", "state": "open", "labels": [], "created_at": "2026-12-03T00:00:00Z",
		"pull_request": {"merged_at": null}}
]`

func TestIssues(t *testing.T) {
	const want = `4 open, 2 closed (closed in 1.5 days on average)

Milestones
  0.9        0 open  due 2026-12-01
  0.10       1 open  due 2026-12-23 (late by 1 day)
  1.0        2 open  due 2027-01-31 (in 38 days)
  someday    0 open

Assigned to
  ada     #5 Perché? [question]
  grace   #1 Crash on empty files [bug, parser]
          #6 Slow again
  nobody  #2 Add a logo
`
	directory := t.TempDir()
	writeFiles(t, directory, map[string]string{"issues.json": testIssues})
	path := filepath.Join(directory, "issues.json")
	if output, status := runExample(t, "issues/main.loch", path, "--today", "2026-12-24"); status != 0 || output != want {
		t.Errorf("got status %d and output\n%s\nwant\n%s", status, output, want)
	}
	if output, status := runExampleWithInput(t, "issues/main.loch", testIssues, "--today", "2026-12-24"); status != 0 || output != want {
		t.Errorf("standard input: got status %d and output\n%s\nwant\n%s", status, output, want)
	}
	// Without the option, the program uses the current date.
	if output, status := runExample(t, "issues/main.loch", path); status != 0 || !strings.HasPrefix(output, "4 open, 2 closed") {
		t.Errorf("got status %d and output\n%s", status, output)
	}
	if output, _ := runExampleWithInput(t, "issues/main.loch", testIssues, "--today", "2027-01-31"); !strings.Contains(output, "due 2027-01-31 (today)\n") {
		t.Errorf("got output\n%s", output)
	}
	if output, status := runExampleWithInput(t, "issues/main.loch", "[]"); status != 0 || output != "0 open, 0 closed\n" {
		t.Errorf("no issues: got status %d and output\n%s", status, output)
	}

	mistakes := []struct {
		arguments string
		input     string
		status    int
		output    string // or its beginning
	}{
		{"--today 2027-02-30", "", 2, "issues: --today: cannot convert \"2027-02-30\" to a date: this day does not exist\n\n"},
		{"a.json b.json", "", 2, "issues: unexpected argument b.json\n\n"},
		{filepath.Join(directory, "none.json"), "", 1, "issues: "},
		{"", "", 1, "issues: the input is not a valid list of issues: "},
		{"", `{"message": "Not Found"}`, 1, "issues: the input is not a valid list of issues: "},
		{"", `[{"number": 1}]`, 1, "issues: the input is not a valid list of issues: [0]: cannot convert the object to Issue: there is no entry title"},
		{"", strings.Replace(testIssues, `"name": "parser"`, `"name": 1`, 1), 1, "issues: the input is not a valid list of issues: [0].labels[1].name: cannot convert int to string"},
		// The dates are checked before the program writes anything.
		{"", strings.Replace(testIssues, "2026-12-05T00:00:00Z", "yesterday", 1), 1, "issues: the input is not a valid list of issues: cannot convert \"yesterday\""},
	}
	for _, test := range mistakes {
		output, status := runExampleWithInput(t, "issues/main.loch", test.input, strings.Fields(test.arguments)...)
		if status != test.status || !strings.HasPrefix(output, test.output) {
			t.Errorf("issues %s: got status %d and output\n%s\nwant status %d and output\n%s",
				test.arguments, status, output, test.status, test.output)
		}
	}
}

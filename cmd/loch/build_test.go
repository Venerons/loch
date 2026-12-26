package main

import (
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// TestMain lets the executable of the tests take the place of loch: with the
// variable LOCH_TEST_MAIN it executes main instead of the tests. This way
// "loch build" can be tested with real executables.
func TestMain(m *testing.M) {
	if os.Getenv("LOCH_TEST_MAIN") != "" {
		main()
		return
	}
	os.Exit(m.Run())
}

// runCommand executes a file as if it were loch, in the given directory, and
// returns all its output and its exit status.
func runCommand(t *testing.T, directory, file, input string, arguments ...string) (output string, status int) {
	t.Helper()
	command := exec.Command(file, arguments...)
	command.Dir = directory
	command.Env = append(os.Environ(), "LOCH_TEST_MAIN=1")
	command.Stdin = strings.NewReader(input)
	text, err := command.CombinedOutput()
	var exit *exec.ExitError
	if err != nil && !errors.As(err, &exit) {
		t.Fatal(err)
	}
	return string(text), command.ProcessState.ExitCode()
}

func TestBuild(t *testing.T) {
	loch, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	sources, elsewhere := t.TempDir(), t.TempDir()
	writeFiles(t, sources, map[string]string{
		"app/main.loch": `import "std/io"
import "std/os"
import "../common/text"

var args = os.args()
if args.length > 0 && args[0] == "fail" {
  text.fail()
}
if args.length > 0 && args[0] == "exit" {
  os.exit(7)
}
println(text.shout(tostring(args)))
println(io.read_line())
println(os.read_file("data.txt"))
`,
		"common/text.loch": `import "std/strings"

export fn shout(s string) string {
  return strings.upper(s)
}

export fn fail() {
  println(1 / 0)
}
`,
		"wrong.loch":   "var x int = \"a\"\n",
		"dynamic.loch": "fn f(x) {\n  return x\n}\n",
	})
	writeFiles(t, elsewhere, map[string]string{"data.txt": "from the file system"})

	app := filepath.Join(elsewhere, "app.exe") // the extension is only necessary on Windows
	if output, status := runCommand(t, sources, loch, "", "build", "--strict", "-o", app, "app/main.loch"); status != 0 || output != "" {
		t.Fatalf("got status %d and output\n%s", status, output)
	}
	// The program must not need its source code any more.
	if err := os.RemoveAll(filepath.Join(sources, "app")); err != nil {
		t.Fatal(err)
	}

	tests := []struct {
		name      string
		arguments []string
		status    int
		output    []string // parts of the output
	}{
		// The arguments are never commands or options of loch.
		{"arguments", []string{"version", "--strict"}, 0,
			[]string{`["VERSION", "--STRICT"]` + "\nhello\nfrom the file system\n"}},
		{"no arguments", nil, 0, []string{"[]\nhello\n"}},
		{"exit status", []string{"exit"}, 7, nil},
		{"exception", []string{"fail"}, 1, []string{
			filepath.Join("common", "text.loch") + ":8:", "DivisionError", filepath.Join("app", "main.loch") + ":7:"}},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			output, status := runCommand(t, elsewhere, app, "hello\n", test.arguments...)
			if status != test.status {
				t.Errorf("got status %d, want %d", status, test.status)
			}
			for _, part := range test.output {
				if !strings.Contains(output, part) {
					t.Errorf("the output does not contain %q:\n%s", part, output)
				}
			}
		})
	}

	mistakes := []struct {
		arguments []string
		output    string
	}{
		{[]string{"build"}, "no file given"},
		{[]string{"build", "wrong.loch", "-o", "app"}, "only one file can be given, after the options"},
		{[]string{"build", "wrong.loch"}, "wrong.loch:1:13: cannot use"},
		{[]string{"build", "--strict", "dynamic.loch"}, "dynamic.loch:1:6: "},
		{[]string{"build", "-o", "wrong.loch", "dynamic.loch"}, "wrong.loch already exists"},
		{[]string{"build", "missing.loch"}, "missing.loch"},
	}
	for _, test := range mistakes {
		output, status := runCommand(t, sources, loch, "", test.arguments...)
		if status != 2 || !strings.Contains(output, test.output) {
			t.Errorf("%v: got status %d and output\n%s", test.arguments, status, output)
		}
	}
	for _, name := range []string{"wrong", "dynamic", "missing"} {
		if _, err := os.Stat(filepath.Join(sources, defaultOutput(name))); err == nil {
			t.Errorf("%s has been created in spite of the mistakes", defaultOutput(name))
		}
	}

	// Without the option -o, the name is that of the program.
	if output, status := runCommand(t, sources, loch, "", "build", "dynamic.loch"); status != 0 {
		t.Errorf("got status %d and output\n%s", status, output)
	}
	if output, status := runCommand(t, sources, filepath.Join(sources, defaultOutput("dynamic.loch")), ""); status != 0 || output != "" {
		t.Errorf("got status %d and output\n%s", status, output)
	}
}

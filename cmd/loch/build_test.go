package main

import (
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"runtime/debug"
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
		{[]string{"build"}, "no file or directory given"},
		{[]string{"build", "wrong.loch", "-o", "app"}, "only one file or directory can be given, after the options"},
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
		if _, err := os.Stat(filepath.Join(sources, defaultOutput(name, runtime.GOOS))); err == nil {
			t.Errorf("%s has been created in spite of the mistakes", defaultOutput(name, runtime.GOOS))
		}
	}

	// Without the option -o, the name is that of the program.
	if output, status := runCommand(t, sources, loch, "", "build", "dynamic.loch"); status != 0 {
		t.Errorf("got status %d and output\n%s", status, output)
	}
	if output, status := runCommand(t, sources, filepath.Join(sources, defaultOutput("dynamic.loch", runtime.GOOS)), ""); status != 0 || output != "" {
		t.Errorf("got status %d and output\n%s", status, output)
	}
}

func TestBuildDirectory(t *testing.T) {
	loch, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	sources, elsewhere := t.TempDir(), t.TempDir()
	writeFiles(t, sources, map[string]string{
		"app/main.loch": `import "std/os"

println(os.read_resource("data/greeting.txt"))
println(os.read_resource(os.args()[0]))
`,
		"app/data/greeting.txt": "hello",
		"app/.env":              "secret",
		"empty/notes.txt":       "",
	})
	// The program must not read these files instead of its own.
	writeFiles(t, elsewhere, map[string]string{"data/greeting.txt": "wrong", "other.txt": "wrong"})

	verify := func(directory, file string, arguments []string, wantStatus int, want string) {
		t.Helper()
		output, status := runCommand(t, directory, file, "", arguments...)
		if status != wantStatus || !strings.Contains(output, want) {
			t.Errorf("%v: got status %d and output\n%s\nwant status %d and %q", arguments, status, output, wantStatus, want)
		}
	}
	mainFile := filepath.Join(sources, "app", "main.loch")
	verify(elsewhere, loch, []string{"run", mainFile, "data/greeting.txt"}, 0, "hello\nhello\n")

	// This is also the name that the executable would have by default, except on Windows.
	verify(sources, loch, []string{"build", "-o", "app", "app"}, 2, "app is a directory: choose another name with the option -o")
	verify(sources, loch, []string{"build", "-o", "x", "empty"}, 2, filepath.Join("empty", "main.loch"))
	list := filepath.Join("app", "data", "greeting.txt") + "\n" + filepath.Join("app", "main.loch") + "\n"
	app := filepath.Join(elsewhere, "app.exe")
	if output, status := runCommand(t, sources, loch, "", "build", "-o", app, "app"); status != 0 || output != list {
		t.Errorf("got status %d and output\n%s\nwant\n%s", status, output, list)
	}
	verify(elsewhere, app, []string{"data/greeting.txt"}, 0, "hello\nhello\n")
	verify(elsewhere, app, []string{"other.txt"}, 1, "NotFoundError: cannot read the resource \"other.txt\": no such file or directory")

	// In the directory itself, more than once: the executable does not include
	// its previous version.
	for range 2 {
		verify(filepath.Join(sources, "app"), loch, []string{"build", "."}, 0, "data")
	}
	built := filepath.Join(sources, "app", defaultOutput(filepath.Join(sources, "app"), runtime.GOOS))
	verify(elsewhere, built, []string{"main.loch"}, 0, "hello\nimport")
	first, err := os.Stat(app)
	if err != nil {
		t.Fatal(err)
	}
	if second, err := os.Stat(built); err != nil || second.Size() != first.Size() {
		t.Errorf("the executable has a different size: %v, error %v", second, err)
	}

	// With only the file, the resources are not included.
	verify(sources, loch, []string{"build", "-o", app, mainFile}, 0, "")
	verify(elsewhere, app, []string{"main.loch"}, 1, "cannot read the resource \"data/greeting.txt\"")
}

func TestRuntime(t *testing.T) {
	loch, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	directory := t.TempDir()
	writeFiles(t, directory, map[string]string{"main.loch": "println(\"hello\")\n"})

	// The same executable can also be given explicitly.
	if output, status := runCommand(t, directory, loch, "", "build", "--runtime", loch, "-o", "app.exe", "main.loch"); status != 0 {
		t.Fatalf("got status %d and output\n%s", status, output)
	}
	app := filepath.Join(directory, "app.exe")
	if output, status := runCommand(t, directory, app, ""); status != 0 || output != "hello\n" {
		t.Errorf("got status %d and output\n%s", status, output)
	}

	mistakes := []struct{ file, output string }{
		{"missing", "open missing: "},
		{"main.loch", "main.loch is not an executable of Loch"},
		{app, "already contains a program"},
	}
	if tool, err := exec.LookPath("go"); err == nil { // it is written in Go too
		mistakes = append(mistakes, struct{ file, output string }{tool, "is not an executable of Loch"})
	}
	for _, test := range mistakes {
		output, status := runCommand(t, directory, loch, "", "build", "--runtime", test.file, "-o", "other", "main.loch")
		if status != 2 || !strings.Contains(output, test.output) {
			t.Errorf("%s: got status %d and output\n%s", test.file, status, output)
		}
		if _, err := os.Stat(filepath.Join(directory, "other")); err == nil {
			t.Fatalf("%s: the executable has been created", test.file)
		}
	}
}

func TestCheckRuntime(t *testing.T) {
	information := func(path, version, system string) *debug.BuildInfo {
		return &debug.BuildInfo{
			Path:     path,
			Main:     debug.Module{Version: version},
			Settings: []debug.BuildSetting{{Key: "GOARCH", Value: "amd64"}, {Key: "GOOS", Value: system}},
		}
	}
	own := information("loch", "v0.8.0", "darwin")
	tests := []struct {
		name   string
		info   *debug.BuildInfo
		system string
		err    string
	}{
		{"another system", information("loch", "v0.8.0", "windows"), "windows", ""},
		{"another version", information("loch", "v0.7.0", "linux"), "", "is loch v0.7.0, but this is loch v0.8.0"},
		{"unknown version", information("loch", "", "linux"), "", "is loch (devel), but"},
		{"another program", information("other", "v0.8.0", "linux"), "", "is not an executable of Loch"},
		{"no information", nil, "", "is not an executable of Loch"},
	}
	for _, test := range tests {
		system, err := checkRuntime(test.info, own)
		message := ""
		if err != nil {
			message = err.Error()
		}
		if system != test.system || !strings.HasPrefix(message, test.err) || test.err == "" && err != nil {
			t.Errorf("%s: got system %q, error %v", test.name, system, err)
		}
	}
}

func TestDefaultOutput(t *testing.T) {
	tests := []struct{ source, system, want string }{
		{"main.loch", "linux", "main"},
		{filepath.Join("examples", "todo.loch"), "windows", "todo.exe"},
		{filepath.Join("examples", "site") + string(filepath.Separator), "darwin", "site"},
		{filepath.Join("examples", "site", ".."), "windows", "examples.exe"},
	}
	for _, test := range tests {
		if got := defaultOutput(test.source, test.system); got != test.want {
			t.Errorf("defaultOutput(%q, %q) = %q, want %q", test.source, test.system, got, test.want)
		}
	}
}

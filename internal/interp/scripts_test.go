package interp

import (
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	"github.com/venerons/loch/internal/checker"
	"github.com/venerons/loch/internal/loader"
	"github.com/venerons/loch/internal/token"
)

// expectations is what a script declares about its own execution, with the
// comments described in CLAUDE.md, "Testing".
type expectations struct {
	input  string
	output []string
	// errors contains any number of check errors, or one run-time error.
	errors []scriptError
}

type scriptError struct {
	kind string // "check" or "runtime"
	text string
	line int
}

var expectComment = regexp.MustCompile(`// expect( runtime error| check error)?: ?(.*)$`)

func readExpectations(source string) expectations {
	var e expectations
	for i, line := range strings.Split(source, "\n") {
		if _, text, ok := strings.Cut(line, "// input:"); ok {
			e.input += strings.TrimPrefix(text, " ") + "\n"
			continue
		}
		match := expectComment.FindStringSubmatch(line)
		switch {
		case match == nil:
		case match[1] == "":
			e.output = append(e.output, match[2])
		default:
			e.errors = append(e.errors, scriptError{strings.Fields(match[1])[0], match[2], i + 1})
		}
	}
	return e
}

// TestScripts runs all the scripts in testdata, except those in directories
// named lib, which contain the modules imported by the others. Those in the
// directory strict are checked in strict mode.
func TestScripts(t *testing.T) { testScripts(t) }

// TestCompiledScripts runs them again after compiling to machine code all that is
// possible, even if it is not worth it.
func TestCompiledScripts(t *testing.T) { testCompiledScripts(t, "all") }

// TestReferences also verifies that the generated code knows its references.
func TestReferences(t *testing.T) { testCompiledScripts(t, "verify") }

func testCompiledScripts(t *testing.T, mode string) {
	defer func(mode string) { jitMode = mode }(jitMode)
	jitMode = mode
	testScripts(t)
}

func testScripts(t *testing.T) {
	root := filepath.Join("..", "..", "testdata")
	err := filepath.WalkDir(root, func(path string, entry fs.DirEntry, err error) error {
		if err == nil && entry.IsDir() && entry.Name() == "lib" {
			return filepath.SkipDir
		}
		if err != nil || filepath.Ext(path) != ".loch" {
			return err
		}
		name, _ := filepath.Rel(root, path)
		t.Run(name, func(t *testing.T) { testScript(t, path) })
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
}

func testScript(t *testing.T, path string) {
	source, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	want := readExpectations(string(source))

	var output strings.Builder
	var errors []scriptError
	report := func(kind string, err error) {
		errors = append(errors, scriptError{kind, err.Error(), lineOf(err.Error())})
	}
	if program, err := loader.New().Load(path); err != nil {
		report("check", err)
	} else if mistakes := check(program, filepath.Base(filepath.Dir(path)) == "strict"); len(mistakes) > 0 {
		for _, mistake := range mistakes {
			report("check", mistake)
		}
	} else {
		in := New(&output)
		in.Arguments = []string{t.TempDir()} // for the scripts that create files
		in.Input = NewInput(strings.NewReader(want.input))
		if err := in.Run(program); err != nil {
			report("runtime", err)
		}
	}

	var got []string
	if output.Len() > 0 {
		got = strings.Split(strings.TrimSuffix(output.String(), "\n"), "\n")
	}
	for i := range max(len(got), len(want.output)) {
		switch {
		case i >= len(got):
			t.Errorf("missing output line: %q", want.output[i])
		case i >= len(want.output):
			t.Errorf("unexpected output line: %q", got[i])
		case strings.TrimRight(got[i], " ") != strings.TrimRight(want.output[i], " "):
			t.Errorf("output line %d:\ngot  %q\nwant %q", i+1, got[i], want.output[i])
		}
	}

	for i := range max(len(errors), len(want.errors)) {
		var g, w scriptError
		if i < len(errors) {
			g = errors[i]
		}
		if i < len(want.errors) {
			w = want.errors[i]
		}
		if g.kind != w.kind || g.line != w.line || !strings.Contains(g.text, w.text) {
			t.Errorf("got %s error on line %d: %q\nwant %s error on line %d: %q",
				g.kind, g.line, g.text, w.kind, w.line, w.text)
		}
	}
}

func check(program *loader.Module, strict bool) []*token.Error {
	c := checker.New()
	c.Strict = strict
	return c.Check(program)
}

// lineOf extracts the line from an error message "file:line:column: ...".
func lineOf(message string) int {
	line := 0
	_, rest, _ := strings.Cut(message, ".loch:")
	for _, digit := range rest {
		if digit < '0' || digit > '9' {
			break
		}
		line = line*10 + int(digit-'0')
	}
	return line
}

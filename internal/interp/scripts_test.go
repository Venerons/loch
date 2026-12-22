package interp

import (
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	"github.com/venerons/loch/internal/loader"
	"github.com/venerons/loch/internal/token"
)

// expectations is what a script declares about its own execution, with the
// comments described in CLAUDE.md, "Testing".
type expectations struct {
	output    []string
	errorKind string // "", "check" or "runtime"
	errorText string
	errorLine int
}

var expectComment = regexp.MustCompile(`// expect( runtime error| check error)?: ?(.*)$`)

func readExpectations(source string) expectations {
	var e expectations
	for i, line := range strings.Split(source, "\n") {
		match := expectComment.FindStringSubmatch(line)
		switch {
		case match == nil:
		case match[1] == "":
			e.output = append(e.output, match[2])
		default:
			e.errorKind = strings.Fields(match[1])[0]
			e.errorText = match[2]
			e.errorLine = i + 1
		}
	}
	return e
}

// TestScripts runs all the scripts in testdata, except those in directories
// named lib, which contain the modules imported by the others.
func TestScripts(t *testing.T) {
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
	errorKind, errorText, errorLine := "", "", 0
	if program, err := loader.New().Load(path); err != nil {
		errorKind, errorText = "check", err.Error()
		errorLine = lineOf(errorText)
	} else if err := New(&output).Run(program); err != nil {
		errorKind, errorText = "runtime", err.Error()
		if _, isMistake := err.(*token.Error); isMistake {
			errorKind = "check" // for now, some mistakes are found during the execution
		}
		errorLine = lineOf(errorText)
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

	if errorKind != want.errorKind || errorLine != want.errorLine || !strings.Contains(errorText, want.errorText) {
		t.Errorf("got %s error on line %d: %q\nwant %s error on line %d: %q",
			errorKind, errorLine, errorText, want.errorKind, want.errorLine, want.errorText)
	}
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

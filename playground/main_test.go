package main

import (
	"bytes"
	"strings"
	"testing"
	"testing/fstest"

	"github.com/venerons/loch/internal/checker"
	"github.com/venerons/loch/internal/format"
	"github.com/venerons/loch/internal/interp"
	"github.com/venerons/loch/internal/loader"
)

// The examples must be in the canonical format, and work.
func TestExamples(t *testing.T) {
	examples, err := readExamples()
	if err != nil || len(examples) == 0 {
		t.Fatalf("%d examples: %v", len(examples), err)
	}
	for _, e := range examples {
		t.Run(e.Title, func(t *testing.T) {
			t.Parallel()
			testProgram(t, e.Code, true, e.Title == "Errors")
		})
	}
}

// So must the programs of the lessons, and the solutions of the exercises.
func TestLessons(t *testing.T) {
	lessons, err := readLessons()
	if err != nil || len(lessons) == 0 {
		t.Fatalf("%d lessons: %v", len(lessons), err)
	}
	// These lessons are about programs without types.
	dynamic := map[string]bool{"dynamic": true, "declared": true, "strict": true, "add-types": true}
	// These end with an error, which the reader must correct.
	failing := map[string]bool{"add-types": true, "stack-trace": true, "invalid-data": true, "deadlock": true}
	identifiers := map[string]bool{}
	for _, l := range lessons {
		if identifiers[l.ID] {
			t.Errorf("there are two lessons called %s", l.ID)
		}
		identifiers[l.ID] = true
		if isExercise := strings.HasPrefix(l.Title, "Exercise"); isExercise != (l.Solution != "") {
			t.Errorf("%s: only the exercises have a solution, and all of them", l.ID)
		}
		t.Run(l.ID, func(t *testing.T) {
			t.Parallel()
			testProgram(t, l.Code, !dynamic[l.ID], failing[l.ID])
			if l.Solution != "" {
				testProgram(t, l.Solution, true, false)
			}
		})
	}
}

// testProgram verifies that a program is in the canonical format and has no mistakes,
// and executes it.
func testProgram(t *testing.T, code string, strict, wantError bool) {
	t.Helper()
	if formatted, err := format.Source("main.loch", code); err != nil || formatted != code {
		t.Errorf("not in the canonical format (%v): use loch fmt", err)
	}
	files := fstest.MapFS{"main.loch": {Data: []byte(code)}}
	program, err := loader.NewEmbedded(files).Load("main.loch")
	if err != nil {
		t.Fatal(err)
	}
	c := checker.New()
	c.Strict = strict
	for _, mistake := range c.Check(program) {
		t.Error(mistake)
	}
	if t.Failed() {
		return
	}
	var output bytes.Buffer
	in := interp.New(&output)
	in.Input = interp.NewInput(strings.NewReader("50\nabc\n"))
	if err := in.Run(program); (err != nil) != wantError {
		t.Errorf("error: %v", err)
	}
	if output.Len() == 0 && !wantError {
		t.Error("no output")
	}
}

func TestToHTML(t *testing.T) {
	text := "Two\nlines, **bold** and `a < **b**`.\n\n- one\n- [two](https://go.dev)\n\nEnd"
	want := "<p>Two\nlines, <strong>bold</strong> and <code>a &lt; **b**</code>.</p>" +
		`<ul><li>one</li><li><a href="https://go.dev">two</a></li></ul><p>End</p>`
	if got := toHTML(text); got != want {
		t.Errorf("got  %s\nwant %s", got, want)
	}
}

// All the parts must be in the pages, and none can end the element that contains it.
func TestAssemble(t *testing.T) {
	pages, err := assemble([]byte("the interpreter"), "the support of Go </script>")
	if err != nil {
		t.Fatal(err)
	}
	for name, page := range pages {
		if strings.Contains(page, "{{") {
			t.Errorf("%s: a part is missing", name)
		}
		if got, want := strings.Count(page, "</script>"), strings.Count(page, "<script"); got != want {
			t.Errorf("%s: %d elements script are closed %d times", name, want, got)
		}
	}
}

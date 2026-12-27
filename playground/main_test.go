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
			if formatted, err := format.Source("main.loch", e.Code); err != nil || formatted != e.Code {
				t.Errorf("not in the canonical format (%v): use loch fmt", err)
			}
			files := fstest.MapFS{"main.loch": {Data: []byte(e.Code)}}
			program, err := loader.NewEmbedded(files).Load("main.loch")
			if err != nil {
				t.Fatal(err)
			}
			c := checker.New()
			c.Strict = true
			for _, mistake := range c.Check(program) {
				t.Error(mistake)
			}
			if t.Failed() {
				return
			}
			var output bytes.Buffer
			in := interp.New(&output)
			in.Input = interp.NewInput(strings.NewReader("50\nabc\n"))
			err = in.Run(program)
			if wantError := e.Title == "Errors"; (err != nil) != wantError {
				t.Errorf("error: %v", err)
			}
			if output.Len() == 0 {
				t.Error("no output")
			}
		})
	}
}

// All the parts must be in the page, and none can end the element that contains it.
func TestAssemble(t *testing.T) {
	page, err := assemble([]byte("the interpreter"), "the support of Go </script>")
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(page, "{{") {
		t.Error("a part is missing")
	}
	if got, want := strings.Count(page, "</script>"), strings.Count(page, "<script"); got != want {
		t.Errorf("%d elements script are closed %d times", want, got)
	}
}

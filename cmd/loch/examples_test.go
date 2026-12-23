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
func runExample(t *testing.T, path string, arguments ...string) (output string, status int) {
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
	usage := func(reason string) string { return "todo: " + reason + "\n\nUsage:\n" }

	// Each step continues from the list left by the previous ones. For the
	// mistakes, the output must only begin with the given text.
	steps := []struct {
		arguments string
		status    int
		output    string
	}{
		{"list", 0, "0 to do\n"},
		{"add buy the milk --due 2027-01-31", 0, "added 1: buy the milk\n"},
		{"add read", 0, "added 2: read\n"},
		{"add --due 2027-01-05 call Ada", 0, "added 3: call Ada\n"},
		{"done 1", 0, "done: buy the milk\n"},
		{"list", 0, "  3 [ ] call Ada  2027-01-05\n  2 [ ] read\n2 to do\n"},
		{"remove 2", 0, "removed: read\n"},
		{"list --all", 0, "  3 [ ] call Ada      2027-01-05\n  1 [x] buy the milk  2027-01-31\n1 to do\n"},
		{"done 2", 1, "todo: there is no item 2\n"},
		{"done 99999999999999999999", 1, "todo: cannot convert"},
		{"", 2, usage("no command given")},
		{"sing", 2, usage("unknown command sing")},
		{"add", 2, usage("add requires a title")},
		{"add x --due 2027-1-31", 2, usage("--due requires a date, such as 2027-01-31")},
		{"add x --due", 2, usage("--due requires a date, such as 2027-01-31")},
		{"list --full", 2, usage("unknown option --full")},
		{"done milk", 2, usage("done requires the number of an item")},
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

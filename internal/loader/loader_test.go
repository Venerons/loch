package loader

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"testing/fstest"
)

// writeFiles creates files in a temporary directory, which becomes the current
// one, so that the names in error messages are short.
func writeFiles(t *testing.T, files map[string]string) {
	t.Helper()
	t.Chdir(t.TempDir())
	for name, source := range files {
		if err := os.MkdirAll(filepath.Dir(name), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(name, []byte(source), 0o644); err != nil {
			t.Fatal(err)
		}
	}
}

func TestLoad(t *testing.T) {
	writeFiles(t, map[string]string{
		"main.loch":       "import \"std/errors\"\nimport \"std/math\"\nimport \"./lib/a\"\nimport \"./lib/b\"",
		"lib/a.loch":      "import \"../lib/b\"\nimport \"./deep/c\"",
		"lib/b.loch":      "import \"std/math\"",
		"lib/deep/c.loch": "import \"../b\"",
	})
	main, err := New().Load("main.loch")
	if err != nil {
		t.Fatal(err)
	}
	if len(main.Imports) != 3 {
		t.Errorf("got %d imports, want 3: std/errors has no source code", len(main.Imports))
	}
	a, b := main.Imports["./lib/a"], main.Imports["./lib/b"]
	if library := main.Imports["std/math"]; library == nil || b.Imports["std/math"] != library {
		t.Error("std/math has not been loaded exactly once")
	}
	if a.Imports["../lib/b"] != b || a.Imports["./deep/c"].Imports["../b"] != b {
		t.Error("the same file has been loaded several times")
	}
	if want := filepath.Join("lib", "deep", "c.loch"); a.Imports["./deep/c"].File.Name != want {
		t.Errorf("got name %s, want %s", a.Imports["./deep/c"].File.Name, want)
	}
}

func TestErrors(t *testing.T) {
	tests := []struct {
		name  string
		files map[string]string
		want  string
	}{
		{"missing", map[string]string{"main.loch": "\nimport \"./a\""},
			"main.loch:2:8: the file a.loch does not exist"},
		{"syntax error", map[string]string{"main.loch": `import "./a"`, "a.loch": "var = 1"},
			"a.loch:1:5: expected identifier, found ="},
		{"cycle", map[string]string{
			"main.loch": `import "./a"`, "a.loch": `import "./b"`, "b.loch": `import "./a"`},
			"b.loch:1:8: import cycle: a.loch -> b.loch -> a.loch"},
		{"self", map[string]string{"main.loch": `import "./main"`},
			"main.loch:1:8: import cycle: main.loch -> main.loch"},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			writeFiles(t, test.files)
			loader := New()
			_, err := loader.Load("main.loch")
			if err == nil || !strings.Contains(err.Error(), test.want) {
				t.Fatalf("got error %v, want %q", err, test.want)
			}
			// The loader can still be used, as the interactive session does.
			if len(loader.loading) != 0 {
				t.Errorf("some files are still marked as being loaded: %v", loader.loading)
			}
		})
	}
}

func TestLoadEmbedded(t *testing.T) {
	// These files must be ignored.
	writeFiles(t, map[string]string{"main.loch": "var = 1", "missing.loch": ""})
	main, err := NewEmbedded(fstest.MapFS{
		// Above the root there is the root itself.
		"app/main.loch": {Data: []byte("import \"../lib/a\"\nimport b \"../../lib/a\"")},
		"lib/a.loch":    {},
	}).Load(filepath.Join("app", "main.loch"))
	if err != nil {
		t.Fatal(err)
	}
	if a := main.Imports["../lib/a"]; a == nil || main.Imports["../../lib/a"] != a {
		t.Error("the same file has been loaded several times")
	}

	_, err = NewEmbedded(fstest.MapFS{"main.loch": {Data: []byte(`import "./missing"`)}}).Load("main.loch")
	if err == nil || !strings.Contains(err.Error(), "the file missing.loch does not exist") {
		t.Errorf("got error %v", err)
	}
}

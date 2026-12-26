package bundle

import (
	"bytes"
	"io/fs"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"

	"github.com/venerons/loch/internal/loader"
)

// writeFiles creates files in a temporary directory, which becomes the current
// one. It also creates the file "interpreter", which takes the place of the
// executable of Loch.
func writeFiles(t *testing.T, files map[string]string) {
	t.Helper()
	t.Chdir(t.TempDir())
	files["interpreter"] = "machine code"
	for name, content := range files {
		if err := os.MkdirAll(filepath.Dir(name), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(name, []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
	}
}

func load(t *testing.T, name string) *loader.Module {
	t.Helper()
	main, err := loader.New().Load(name)
	if err != nil {
		t.Fatal(err)
	}
	return main
}

// fileNames returns the paths of all the files, sorted.
func fileNames(t *testing.T, files fs.FS) []string {
	t.Helper()
	var names []string
	err := fs.WalkDir(files, ".", func(name string, entry fs.DirEntry, err error) error {
		if err == nil && !entry.IsDir() {
			names = append(names, name)
		}
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	slices.Sort(names)
	return names
}

func TestCreate(t *testing.T) {
	tests := []struct {
		name  string
		main  string
		files map[string]string
		want  []string // the names in the archive, beginning with the main module
	}{
		{"one file", "main.loch", map[string]string{"main.loch": `import "std/math"`}, []string{"main.loch"}},
		{"directories", "app/main.loch", map[string]string{
			"app/main.loch":  "import \"./lib/a\"\nimport \"./b\"",
			"app/lib/a.loch": `import "../b"`,
			"app/b.loch":     "",
			"app/other.loch": "this file is not imported",
		}, []string{"main.loch", "b.loch", "lib/a.loch"}},
		{"parent directory", "app/main.loch", map[string]string{
			"app/main.loch":  `import "../common/a"`,
			"common/a.loch":  `import "./b"`,
			"common/b.loch":  "",
			"secret/c.loch":  "",
			"app/notes.text": "",
		}, []string{"app/main.loch", "common/a.loch", "common/b.loch"}},
		// The import crosses a directory that contains no modules.
		{"out and in again", "deep/app/main.loch", map[string]string{
			"deep/app/main.loch": "import \"../../deep/app/a\"\nimport b \"./a\"",
			"deep/app/a.loch":    "",
		}, []string{"deep/app/main.loch", "deep/app/a.loch"}},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			writeFiles(t, test.files)
			if err := Create("output", "interpreter", load(t, test.main), nil); err != nil {
				t.Fatal(err)
			}
			content, err := os.ReadFile("output")
			if err != nil {
				t.Fatal(err)
			}
			if !bytes.HasPrefix(content, []byte("machine code")) {
				t.Error("the output does not begin with the interpreter")
			}
			if info, err := os.Stat("output"); err != nil {
				t.Error(err)
			} else if runtime.GOOS != "windows" && info.Mode().Perm() != 0o755 {
				t.Errorf("got permissions %v", info.Mode())
			}

			program, err := Open("output")
			if err != nil || program == nil {
				t.Fatalf("got program %v, error %v", program, err)
			}
			if program.Main != test.want[0] {
				t.Errorf("got main module %s, want %s", program.Main, test.want[0])
			}
			defer program.Close()
			names := fileNames(t, program.Files)
			slices.Sort(test.want)
			if !slices.Equal(names, test.want) {
				t.Errorf("got files %q, want %q", names, test.want)
			}
			// All the imports must be found among the files.
			if _, err := loader.NewEmbedded(program.Files).Load(program.Main); err != nil {
				t.Error(err)
			}
		})
	}
}

func TestExistingOutput(t *testing.T) {
	writeFiles(t, map[string]string{"main.loch": "", "notes": "important", "directory/x": ""})
	main := load(t, "main.loch")
	for _, output := range []string{"main.loch", "notes", "interpreter"} {
		err := Create(output, "interpreter", main, nil)
		if err == nil || !strings.Contains(err.Error(), "was not created by loch build") {
			t.Errorf("%s: got error %v", output, err)
		}
	}
	if err := Create("directory", "interpreter", main, nil); err == nil || !strings.Contains(err.Error(), "directory is a directory") {
		t.Errorf("directory: got error %v", err)
	}
	if content, _ := os.ReadFile("notes"); string(content) != "important" {
		t.Errorf("the file notes now contains %q", content)
	}

	var contents [2][]byte
	for i := range contents {
		if err := Create("output", "interpreter", main, nil); err != nil {
			t.Fatal(err)
		}
		contents[i], _ = os.ReadFile("output")
	}
	if !bytes.Equal(contents[0], contents[1]) {
		t.Error("the same program gives two different files")
	}
}

// If something goes wrong, no temporary files must remain.
func TestFailedCreate(t *testing.T) {
	writeFiles(t, map[string]string{"main.loch": ""})
	if err := Create("output", "missing", load(t, "main.loch"), nil); err == nil {
		t.Error("no error without the interpreter")
	}
	entries, err := os.ReadDir(".")
	if err != nil {
		t.Fatal(err)
	}
	if len(entries) != 2 {
		t.Errorf("got files %v", entries)
	}
}

func TestOpenWithoutProgram(t *testing.T) {
	writeFiles(t, map[string]string{})
	if program, err := Open("interpreter"); program != nil || err != nil {
		t.Errorf("got program %v, error %v", program, err)
	}
	if _, err := Open("missing"); err == nil {
		t.Error("no error for a missing file")
	}
}

func TestResources(t *testing.T) {
	writeFiles(t, map[string]string{
		"app/main.loch":         "import \"./page\"\nimport \"../common/a\"",
		"app/page.loch":         "",
		"app/templates/x.html":  "template",
		"app/image.png":         "\xff\x00",
		"app/.env":              "secret",
		"app/.git/config":       "",
		"app/templates/.hidden": "",
		"common/a.loch":         "",
		"common/notes.txt":      "",
	})
	main := load(t, "app/main.loch")
	want := []string{"image.png", "main.loch", "page.loch", "templates/x.html"}
	// The second time, the directory also contains the first executable.
	for range 2 {
		resources, err := Resources("app")
		if err != nil {
			t.Fatal(err)
		}
		if !slices.Equal(resources, want) {
			t.Errorf("got resources %q, want %q", resources, want)
		}
		if err := Create("app/output", "interpreter", main, resources); err != nil {
			t.Fatal(err)
		}
	}

	program, err := Open("app/output")
	if err != nil || program == nil {
		t.Fatalf("got program %v, error %v", program, err)
	}
	defer program.Close()
	files := []string{"app/image.png", "app/main.loch", "app/page.loch", "app/templates/x.html", "common/a.loch"}
	if names := fileNames(t, program.Files); program.Main != "app/main.loch" || !slices.Equal(names, files) {
		t.Errorf("got main module %s and files %q, want %q", program.Main, names, files)
	}
	if len(program.archive.File) != len(files) {
		t.Errorf("the archive has %d files instead of %d", len(program.archive.File), len(files))
	}
	if names := fileNames(t, program.Resources); !slices.Equal(names, want) {
		t.Errorf("got resources %q, want %q", names, want)
	}
	if content, err := fs.ReadFile(program.Resources, "image.png"); err != nil || string(content) != "\xff\x00" {
		t.Errorf("got content %q, error %v", content, err)
	}

	if _, err := Resources("missing"); err == nil {
		t.Error("no error for a missing directory")
	}
	if err := Create("output", "interpreter", main, []string{"missing"}); err == nil {
		t.Error("no error for a missing resource")
	}
}

// Command playground creates two web pages: the playground, where Loch programs can be
// written and executed without installing anything, and a tour of the language.
//
//	go run ./playground [-o dist/site]
//
// Each page is a single file, which contains the command loch compiled to WebAssembly.
// It needs no server: it can be opened from the disk, or published as it is. The files
// the pages are made of are in the directory web, the examples of the playground in the
// directory examples, and the lessons in the directory tour.
package main

import (
	"bytes"
	"compress/gzip"
	"embed"
	"encoding/base64"
	"encoding/json"
	"flag"
	"fmt"
	"io/fs"
	"maps"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"

	"github.com/venerons/loch/internal/token"
)

//go:embed web examples tour
var files embed.FS

type example struct {
	Title string `json:"title"`
	Code  string `json:"code"`
}

func main() {
	output := flag.String("o", "dist/site", "the directory where the pages are created")
	flag.Parse()
	if err := create(*output); err != nil {
		fmt.Fprintln(os.Stderr, "playground:", err)
		os.Exit(1)
	}
}

func create(output string) error {
	interpreter, err := compile()
	if err != nil {
		return err
	}
	// The part of WebAssembly programs that is written in JavaScript comes with Go,
	// and must be of the same version.
	root, err := exec.Command("go", "env", "GOROOT").Output()
	if err != nil {
		return err
	}
	support, err := os.ReadFile(filepath.Join(strings.TrimSpace(string(root)), "lib", "wasm", "wasm_exec.js"))
	if err != nil {
		return err
	}
	pages, err := assemble(interpreter, string(support))
	if err != nil {
		return err
	}
	for name, page := range pages {
		file := filepath.Join(output, filepath.FromSlash(name))
		if err := os.MkdirAll(filepath.Dir(file), 0o755); err != nil {
			return err
		}
		if err := os.WriteFile(file, []byte(page), 0o644); err != nil {
			return err
		}
		fmt.Printf("%s: %.1f MB\n", file, float64(len(page))/1e6)
	}
	return nil
}

// compile returns the command loch, compiled to WebAssembly.
func compile() ([]byte, error) {
	directory, err := os.MkdirTemp("", "loch-playground")
	if err != nil {
		return nil, err
	}
	defer os.RemoveAll(directory)
	file := filepath.Join(directory, "loch.wasm")
	// The options -s and -w leave out what only a debugger needs.
	command := exec.Command("go", "build", "-trimpath", "-ldflags=-s -w", "-o", file, "github.com/venerons/loch/cmd/loch")
	command.Env = append(os.Environ(), "GOOS=js", "GOARCH=wasm")
	command.Stderr = os.Stderr
	if err := command.Run(); err != nil {
		return nil, fmt.Errorf("cannot compile the interpreter: %w", err)
	}
	return os.ReadFile(file)
}

// assemble returns the pages by path, given the interpreter and the support code of Go.
func assemble(interpreter []byte, support string) (map[string]string, error) {
	var packed bytes.Buffer
	w, _ := gzip.NewWriterLevel(&packed, gzip.BestCompression)
	w.Write(interpreter)
	if err := w.Close(); err != nil {
		return nil, err
	}
	examples, err := readExamples()
	if err != nil {
		return nil, err
	}
	lessons, err := readLessons()
	if err != nil {
		return nil, err
	}

	read := func(name string) string {
		content, readError := files.ReadFile("web/" + name)
		if readError != nil {
			err = readError
		}
		return string(content)
	}
	// The page called name is made of the files name.html and name.js, and of what
	// the pages have in common.
	page := func(name string, data map[string]any) string {
		data["keywords"] = slices.Sorted(maps.Keys(token.Keywords))
		encoded, encodingError := json.Marshal(data) // it writes < as \u003c
		if encodingError != nil {
			err = encodingError
		}
		return strings.NewReplacer(
			"{{style.css}}", read("style.css"),
			"{{worker}}", script(read("worker.js")+support),
			"{{interpreter}}", base64.StdEncoding.EncodeToString(packed.Bytes()),
			"{{data}}", string(encoded),
			"{{app.js}}", script(read("app.js")),
			"{{page.js}}", script(read(name+".js")),
		).Replace(read(name + ".html"))
	}
	pages := map[string]string{
		"index.html":      page("playground", map[string]any{"examples": examples}),
		"tour/index.html": page("tour", map[string]any{"lessons": lessons}),
	}
	return pages, err
}

// script prepares some code for an element script, which would end at the first
// closing tag, wherever it is.
func script(code string) string { return strings.ReplaceAll(code, "</script", `<\/script`) }

// readExamples returns the examples in the order of their files, whose names are like
// 2-maze.loch.
func readExamples() ([]example, error) {
	paths, err := fs.Glob(files, "examples/*.loch")
	if err != nil {
		return nil, err
	}
	var list []example
	for _, path := range paths {
		code, err := files.ReadFile(path)
		if err != nil {
			return nil, err
		}
		_, name, _ := strings.Cut(strings.TrimSuffix(filepath.Base(path), ".loch"), "-")
		list = append(list, example{strings.ToUpper(name[:1]) + name[1:], string(code)})
	}
	return list, nil
}

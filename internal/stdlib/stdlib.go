// Package stdlib contains the modules of the standard library, as Loch source
// files included in the executable.
//
// The files declare the functions of the modules, but most of them have no body:
// it is written in Go, in the files std_*.go of the package interp. In this way
// the checker treats these functions like all the others, also when they are
// generic, and the files are the documentation of the library.
//
// The modules std/errors and std/sync are not here: they mostly contain types
// that the interpreter itself uses, and are defined in the packages types,
// checker and interp.
package stdlib

import (
	"embed"
	"io/fs"
	"strings"
)

//go:embed *.loch
var files embed.FS

// Source returns the source code of a module, given the path used to import it,
// such as "std/math". If there is no such module, ok is false.
func Source(path string) (source string, ok bool) {
	content, err := files.ReadFile(strings.TrimPrefix(path, "std/") + ".loch")
	return string(content), err == nil
}

// Paths returns the paths of all the modules, in alphabetical order.
func Paths() []string {
	names, err := fs.Glob(files, "*.loch")
	if err != nil {
		panic(err) // the pattern is wrong
	}
	for i, name := range names {
		names[i] = "std/" + strings.TrimSuffix(name, ".loch")
	}
	return names
}

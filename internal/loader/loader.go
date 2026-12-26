// Package loader reads the files that make up a Loch program: the main module
// and all the modules it imports, directly or not.
//
// All the files are read before the execution begins, so that a program with a
// syntax error in one of its modules, or with a missing module, is not executed
// at all.
package loader

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"slices"
	"strings"

	"github.com/venerons/loch/internal/ast"
	"github.com/venerons/loch/internal/parser"
	"github.com/venerons/loch/internal/stdlib"
	"github.com/venerons/loch/internal/token"
)

// Module is a module of the program.
type Module struct {
	File *ast.File
	// Path and Source are the absolute path of the file and its content. They are
	// empty for the modules of the standard library.
	Path   string
	Source string
	// Imports contains the imported modules, by the path written in the import.
	// It does not include std/errors and std/sync, which have no source code,
	// nor the modules of the standard library that do not exist.
	Imports map[string]*Module
}

// Loader loads modules. A file imported several times is loaded only once.
type Loader struct {
	// absolute turns the name of a file into the path that identifies it, and
	// read returns the content of the file with that path.
	absolute func(name string) (string, error)
	read     func(path string) ([]byte, error)

	modules map[string]*Module // by absolute path, or by path in the standard library
	// loading contains the files being loaded, each imported by the previous
	// one. A file that is imported while it is in the list is part of a cycle.
	loading []file
}

type file struct {
	name string // as shown to the user
	path string // absolute, to recognize the same file under different names
}

// New returns a loader that reads the files of the file system.
func New() *Loader {
	return &Loader{absolute: filepath.Abs, read: os.ReadFile, modules: make(map[string]*Module)}
}

// NewEmbedded returns a loader that reads the given files, and never those of
// the file system. The keys are paths relative to a common directory, with
// slashes on every operating system.
func NewEmbedded(files map[string]string) *Loader {
	l := New()
	// The common directory plays the role of the root of a file system. The
	// current directory has no effect on the paths.
	l.absolute = func(name string) (string, error) {
		return path.Join("/", filepath.ToSlash(name)), nil
	}
	l.read = func(name string) ([]byte, error) {
		source, ok := files[strings.TrimPrefix(name, "/")]
		if !ok {
			return nil, &fs.PathError{Op: "open", Path: name, Err: fs.ErrNotExist}
		}
		return []byte(source), nil
	}
	return l
}

// Load loads the main module of a program. The error is a *token.Error if the
// problem is in the source code.
func (l *Loader) Load(name string) (*Module, error) {
	path, err := l.absolute(name)
	if err != nil {
		return nil, err
	}
	return l.load(file{name, path})
}

func (l *Loader) load(f file) (*Module, error) {
	if module, ok := l.modules[f.path]; ok {
		return module, nil
	}
	source, err := l.read(f.path)
	if err != nil {
		return nil, err
	}
	tree, err := parser.Parse(f.name, string(source))
	if err != nil {
		return nil, err
	}

	l.loading = append(l.loading, f)
	defer func() { l.loading = l.loading[:len(l.loading)-1] }()
	module, err := l.LoadImports(tree, filepath.Dir(f.name))
	if err != nil {
		return nil, err
	}
	module.Path, module.Source = f.path, string(source)
	l.modules[f.path] = module
	return module, nil
}

// LoadImports loads the modules imported by a file that has already been
// parsed. Their paths are relative to the given directory.
func (l *Loader) LoadImports(tree *ast.File, directory string) (*Module, error) {
	module := &Module{File: tree, Imports: make(map[string]*Module)}
	for _, spec := range tree.Imports {
		if spec.IsStandard() {
			if library, err := l.loadLibrary(spec.Path); err != nil {
				return nil, err
			} else if library != nil {
				module.Imports[spec.Path] = library
			}
			continue
		}
		name := filepath.Join(directory, filepath.FromSlash(spec.Path)+".loch")
		path, err := l.absolute(name)
		if err != nil {
			return nil, err
		}
		if cycle := l.cycle(file{name, path}); cycle != "" {
			return nil, importError(spec, "import cycle: %s", cycle)
		}

		imported, err := l.load(file{name, path})
		var sourceError *token.Error
		switch {
		case err == nil:
			module.Imports[spec.Path] = imported
		case errors.As(err, &sourceError):
			return nil, err // it already has a position, in the imported file
		case errors.Is(err, fs.ErrNotExist):
			return nil, importError(spec, "the file %s does not exist", name)
		default:
			return nil, importError(spec, "cannot read the module: %v", err)
		}
	}
	return module, nil
}

// loadLibrary loads a module of the standard library. The result is nil if it
// has no source code. The path takes the place of the name of the file.
func (l *Loader) loadLibrary(path string) (*Module, error) {
	if module, ok := l.modules[path]; ok {
		return module, nil
	}
	source, ok := stdlib.Source(path)
	if !ok {
		return nil, nil
	}
	tree, err := parser.ParseLibrary(path, source)
	if err != nil {
		return nil, err
	}
	module, err := l.LoadImports(tree, "")
	if err != nil {
		return nil, err
	}
	l.modules[path] = module
	return module, nil
}

func importError(spec *ast.Import, format string, args ...any) error {
	return &token.Error{Pos: spec.Pos(), Message: fmt.Sprintf(format, args...)}
}

// cycle describes the cycle created by importing a file, as in "a.loch ->
// b.loch -> a.loch". It is empty if there is none.
func (l *Loader) cycle(f file) string {
	start := slices.IndexFunc(l.loading, func(other file) bool { return other.path == f.path })
	if start < 0 {
		return ""
	}
	var names []string
	for _, other := range l.loading[start:] {
		names = append(names, other.name)
	}
	return strings.Join(append(names, f.name), " -> ")
}

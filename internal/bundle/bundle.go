// Package bundle puts a Loch program and the interpreter in a single executable
// file, for "loch build".
//
// The program is not compiled. The file is a copy of the interpreter, followed
// by a zip archive with the source code of the modules. Operating systems ignore
// what follows the end of an executable, while the index of a zip archive is at
// its end, so that the archive can be found whatever precedes it. When the
// interpreter starts, it looks for an archive at the end of its own file.
//
// The first file of the archive is the main module.
package bundle

import (
	"archive/zip"
	"errors"
	"fmt"
	"io"
	"os"
	"path"
	"path/filepath"
	"strings"

	"github.com/venerons/loch/internal/loader"
)

// signature is the comment of the archives created by this package. It
// distinguishes them from any other archive at the end of an executable.
const signature = "loch program"

// Program is the source code of a program.
type Program struct {
	Main string // the name of the main module
	// Files contains the source code of the modules, by name. The names are
	// relative to a directory common to all of them, with slashes.
	Files map[string]string
}

// Create creates an executable file that contains a program, from the executable
// file of the interpreter. If the output already exists, it is replaced only if
// it was created by this function too: a wrong name must not destroy anything.
func Create(output, interpreter string, main *loader.Module) (err error) {
	if _, err := os.Lstat(output); err == nil {
		if program, _ := Open(output); program == nil {
			return fmt.Errorf("%s already exists, and it was not created by loch build", output)
		}
	}

	// The file gets its name only when it is complete. Besides, macOS refuses to
	// execute a file that is overwritten after an execution, since it remembers
	// its signature: a new file is necessary.
	file, err := os.CreateTemp(filepath.Dir(output), ".loch-build-*")
	if err != nil {
		return err
	}
	defer func() {
		if err != nil {
			file.Close() // it may be already closed, which does no harm
			os.Remove(file.Name())
		}
	}()
	if err := write(file, interpreter, main); err != nil {
		return err
	}
	if err := file.Close(); err != nil {
		return err
	}
	if err := os.Chmod(file.Name(), 0o755); err != nil {
		return err
	}
	return os.Rename(file.Name(), output)
}

// write writes the interpreter and the archive.
func write(output io.Writer, interpreter string, main *loader.Module) error {
	executable, err := os.Open(interpreter)
	if err != nil {
		return err
	}
	defer executable.Close()
	size, err := io.Copy(output, executable)
	if err != nil {
		return err
	}

	archive := zip.NewWriter(output)
	archive.SetOffset(size)
	if err := archive.SetComment(signature); err != nil {
		return err
	}
	modules := collect(main)
	root := commonDirectory(modules)
	for _, module := range modules {
		name, err := filepath.Rel(root, module.Path)
		if err != nil {
			return err
		}
		entry, err := archive.Create(filepath.ToSlash(name))
		if err != nil {
			return err
		}
		if _, err := io.WriteString(entry, module.Source); err != nil {
			return err
		}
	}
	return archive.Close()
}

// collect returns the modules of a program, without those of the standard
// library, which are in the interpreter. The main module is the first, and the
// order is always the same, so that the same program gives the same file.
func collect(main *loader.Module) []*loader.Module {
	var modules []*loader.Module
	visited := make(map[*loader.Module]bool)
	var visit func(module *loader.Module)
	visit = func(module *loader.Module) {
		if visited[module] {
			return
		}
		visited[module] = true
		modules = append(modules, module)
		for _, spec := range module.File.Imports {
			if !spec.IsStandard() {
				visit(module.Imports[spec.Path])
			}
		}
	}
	visit(main)
	return modules
}

// commonDirectory returns the deepest directory that contains all the modules and
// all the directories crossed by their imports. The latter matter too: if the
// module app/main.loch imports "../app/store", the archive must contain the
// directory app, although all the modules are in it.
func commonDirectory(modules []*loader.Module) string {
	common := filepath.Dir(modules[0].Path)
	for _, module := range modules {
		for _, spec := range module.File.Imports {
			if spec.IsStandard() {
				continue
			}
			// The highest directory crossed by the import, which contains the
			// imported module.
			highest := filepath.Dir(module.Path)
			for part := range strings.SplitSeq(path.Clean(spec.Path), "/") {
				if part != ".." {
					break
				}
				highest = filepath.Dir(highest)
			}
			for !contains(common, highest) {
				common = filepath.Dir(common)
			}
		}
	}
	return common
}

// contains reports whether the other directory is inside the first one, or is the
// same. Both paths are absolute.
func contains(directory, other string) bool {
	relative, err := filepath.Rel(directory, other)
	return err == nil && filepath.IsLocal(relative)
}

// Open returns the program contained in an executable file, or nil if there is
// none.
func Open(executable string) (*Program, error) {
	archive, err := zip.OpenReader(executable)
	if errors.Is(err, zip.ErrFormat) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	defer archive.Close()
	if archive.Comment != signature || len(archive.File) == 0 {
		return nil, nil
	}

	program := &Program{Main: archive.File[0].Name, Files: make(map[string]string)}
	for _, file := range archive.File {
		content, err := file.Open()
		if err != nil {
			return nil, err
		}
		source, err := io.ReadAll(content)
		content.Close()
		if err != nil {
			return nil, fmt.Errorf("%s: %w", file.Name, err)
		}
		program.Files[file.Name] = string(source)
	}
	return program, nil
}

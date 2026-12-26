// Package bundle puts a Loch program and the interpreter in a single executable
// file, for "loch build".
//
// The program is not compiled. The file is a copy of the interpreter, followed
// by a zip archive with the source code of the modules and the resources, which
// are the other files that the program needs. Operating systems ignore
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
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"strings"

	"github.com/venerons/loch/internal/loader"
)

// signature is the comment of the archives created by this package. It
// distinguishes them from any other archive at the end of an executable.
const signature = "loch program"

// Program is a program contained in an executable file. The files are read from
// it only when they are needed.
type Program struct {
	Main      string // the path of the main module in Files
	Files     fs.FS  // the modules, and the resources
	Resources fs.FS  // the files in the directory of the main module
	archive   *zip.ReadCloser
}

// Close closes the executable file. The other files cannot be read any more.
func (p *Program) Close() error { return p.archive.Close() }

// Resources returns the paths of the files that a directory and its
// subdirectories contain, relative to it and with slashes, in alphabetical
// order. It excludes the hidden files and directories, and the executables
// created by this package: otherwise, a program built in its own directory would
// contain its previous version. Links to directories are not followed.
func Resources(directory string) ([]string, error) {
	var paths []string
	files := os.DirFS(directory)
	err := fs.WalkDir(files, ".", func(name string, entry fs.DirEntry, err error) error {
		switch {
		case err != nil:
			return err
		case name != "." && strings.HasPrefix(entry.Name(), "."):
			if entry.IsDir() {
				return fs.SkipDir
			}
			return nil
		case entry.IsDir():
			return nil
		}
		info, err := fs.Stat(files, name) // unlike entry, it describes the target of a link
		if err != nil {
			return err
		}
		if info.Mode().IsRegular() && !IsProgram(filepath.Join(directory, filepath.FromSlash(name))) {
			paths = append(paths, name)
		}
		return nil
	})
	return paths, err
}

// IsProgram reports whether a file was created by this package.
func IsProgram(file string) bool {
	program, err := Open(file)
	if err != nil || program == nil {
		return false
	}
	program.Close()
	return true
}

// Create creates an executable file that contains a program, from the executable
// file of the interpreter. The paths of the resources are relative to the
// directory of the main module, like those returned by Resources. If the output
// already exists, it is replaced only if it was created by this function too: a
// wrong name must not destroy anything.
func Create(output, interpreter string, main *loader.Module, resources []string) (err error) {
	if info, err := os.Lstat(output); err == nil {
		if info.IsDir() {
			return fmt.Errorf("%s is a directory: choose another name with the option -o", output)
		}
		if !IsProgram(output) {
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
	if err := write(file, interpreter, main, resources); err != nil {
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
func write(output io.Writer, interpreter string, main *loader.Module, resources []string) error {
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
	added := make(map[string]bool) // by path: a resource can also be a module
	add := func(path string, content io.Reader) error {
		name, err := filepath.Rel(root, path)
		if err != nil {
			return err
		}
		added[path] = true
		entry, err := archive.Create(filepath.ToSlash(name))
		if err != nil {
			return err
		}
		_, err = io.Copy(entry, content)
		return err
	}
	for _, module := range modules {
		if err := add(module.Path, strings.NewReader(module.Source)); err != nil {
			return err
		}
	}
	for _, name := range resources {
		path := filepath.Join(filepath.Dir(main.Path), filepath.FromSlash(name))
		if added[path] {
			continue
		}
		file, err := os.Open(path)
		if err != nil {
			return err
		}
		err = add(path, file)
		file.Close()
		if err != nil {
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
// none. The program must be closed when it is not needed any more.
func Open(executable string) (*Program, error) {
	archive, err := zip.OpenReader(executable)
	if errors.Is(err, zip.ErrFormat) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	if archive.Comment != signature || len(archive.File) == 0 {
		archive.Close()
		return nil, nil
	}
	main := archive.File[0].Name
	resources, err := fs.Sub(archive, path.Dir(main))
	if err != nil {
		archive.Close()
		return nil, err
	}
	return &Program{main, archive, resources, archive}, nil
}

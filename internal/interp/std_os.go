package interp

import (
	"bufio"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"strconv"
	"strings"

	"github.com/venerons/loch/internal/token"
	"github.com/venerons/loch/internal/types"
)

// Exit is the error that ends a program that calls os.exit.
type Exit struct {
	Status int
}

func (e *Exit) Error() string { return fmt.Sprintf("exit status %d", e.Status) }

// osFunctions returns the functions of std/os, except those that only examine a
// path, which are in pathFunctions. They are all declared, and described, in the
// file os.loch of the package stdlib.
func (in *Interpreter) osFunctions() map[string]nativeFunction {
	return map[string]nativeFunction{
		"args": func(token.Position, []Value) []Value {
			return []Value{stringArray(in.Arguments)}
		},
		"exit": func(pos token.Position, arguments []Value) []Value {
			status := arguments[0].asInt()
			// Operating systems only keep the lowest 8 bits: with 256, the
			// program would seem to have been successful.
			if status < 0 || status > 255 {
				throw(pos, types.ArgumentError, "the exit status must be from 0 to 255, not %d", status)
			}
			panic(termination{&Exit{int(status)}})
		},
		"env": func(_ token.Position, arguments []Value) []Value {
			value, found := os.LookupEnv(arguments[0].asString())
			if !found {
				return []Value{nilValue}
			}
			return []Value{stringValue(value)}
		},

		"read_file": func(pos token.Position, arguments []Value) []Value {
			path := arguments[0].asString()
			var content []byte
			in.access(pos, quoted("read", path), func() (err error) {
				content, err = os.ReadFile(path)
				return readingError(err, func() (fs.FileInfo, error) { return os.Stat(path) })
			})
			return []Value{stringValue(string(content))}
		},
		"read_resource": func(pos token.Position, arguments []Value) []Value {
			given := arguments[0].asString()
			name := path.Clean(given)
			// What "loch build" would not include is rejected in any case, so that
			// the mistake is found before the executable is created.
			if !fs.ValidPath(name) || isHidden(name) {
				throw(pos, types.ArgumentError,
					"%q cannot be a resource: the path must be relative to the directory of the program, and inside it, without hidden names", given)
			}
			var content []byte
			in.access(pos, quoted("read the resource", given), func() (err error) {
				content, err = fs.ReadFile(in.Resources, name)
				return readingError(err, func() (fs.FileInfo, error) { return fs.Stat(in.Resources, name) })
			})
			return []Value{stringValue(string(content))}
		},
		"write_file":  in.writeFunction(os.O_TRUNC),
		"append_file": in.writeFunction(os.O_APPEND),
		"file_lines": in.iteratorFunction("file_lines", func(pos token.Position, arguments []Value, yield func(Value) bool) {
			in.readLines(pos, arguments[0].asString(), yield)
		}),
		"remove_file": func(pos token.Position, arguments []Value) []Value {
			path := arguments[0].asString()
			in.access(pos, quoted("remove", path), func() error {
				// Remove also deletes directories, if they are empty.
				if info, err := os.Lstat(path); err == nil && info.IsDir() {
					return errIsDirectory
				}
				return os.Remove(path)
			})
			return nil
		},

		"exists": func(pos token.Position, arguments []Value) []Value {
			return []Value{boolValue(in.fileInfo(pos, arguments[0].asString()) != nil)}
		},
		"is_dir": func(pos token.Position, arguments []Value) []Value {
			info := in.fileInfo(pos, arguments[0].asString())
			return []Value{boolValue(info != nil && info.IsDir())}
		},
		"rename": func(pos token.Position, arguments []Value) []Value {
			from, to := arguments[0].asString(), arguments[1].asString()
			in.access(pos, quoted("rename", from)+" to "+strconv.Quote(to), func() error { return os.Rename(from, to) })
			return nil
		},
		"list_dir": func(pos token.Position, arguments []Value) []Value {
			path := arguments[0].asString()
			var names []string
			in.access(pos, quoted("read", path), func() error {
				entries, err := os.ReadDir(path) // already sorted
				for _, entry := range entries {
					names = append(names, entry.Name())
				}
				return err
			})
			return []Value{stringArray(names)}
		},
		"make_dir": func(pos token.Position, arguments []Value) []Value {
			path := arguments[0].asString()
			in.access(pos, quoted("create", path), func() error { return os.MkdirAll(path, 0o777) })
			return nil
		},
		"remove_dir": func(pos token.Position, arguments []Value) []Value {
			path := arguments[0].asString()
			in.access(pos, quoted("remove", path), func() error {
				if info, err := os.Lstat(path); err == nil && !info.IsDir() {
					return errNotDirectory
				}
				return os.Remove(path)
			})
			return nil
		},

		"join_path": func(_ token.Position, arguments []Value) []Value {
			parts := make([]string, len(arguments))
			for i, part := range arguments {
				parts[i] = part.asString()
			}
			return []Value{stringValue(filepath.Join(parts...))}
		},
	}
}

func pathFunctions() map[string]fixedFunction {
	return map[string]fixedFunction{
		"parent_dir": stringFunction(filepath.Dir),
		"file_name":  stringFunction(filepath.Base),
		"extension": stringFunction(func(path string) string {
			return filepath.Ext(strings.TrimLeft(filepath.Base(path), "."))
		}),
	}
}

// isHidden reports whether a path with slashes contains a name that begins with a
// period, including "." and "..".
func isHidden(name string) bool {
	return strings.HasPrefix(name, ".") || strings.Contains(name, "/.")
}

// The most frequent errors have the same text on all the systems, and for the files
// that are inside an executable. Those of the package syscall, such as syscall.ENOENT,
// have that of the system.
var (
	errNotFound     = errors.New("no such file or directory")
	errIsDirectory  = errors.New("is a directory")
	errNotDirectory = errors.New("not a directory")
)

// readingError returns the error of an attempt to read a file. If it is a directory,
// Windows only says that the function is incorrect.
func readingError(err error, stat func() (fs.FileInfo, error)) error {
	if err != nil {
		if info, statError := stat(); statError == nil && info.IsDir() {
			return errIsDirectory
		}
	}
	return err
}

// access executes an operation on a file or a directory, while the other tasks
// run, and throws an exception if it fails. The description, such as "read x.txt",
// is for the error message. See await for what the operation can do.
func (in *Interpreter) access(pos token.Position, description string, operation func() error) {
	var err error
	in.await(pos, func() { err = operation() })
	if err == nil {
		return
	}
	t := types.IOError
	if errors.Is(err, fs.ErrNotExist) {
		t = types.NotFoundError
	}
	throw(pos, t, "cannot %s: %v", description, reasonOf(err))
}

// reasonOf returns the actual reason of an error of the package os, without the
// name of the operation and the path.
func reasonOf(err error) error {
	var pathError *fs.PathError
	var linkError *os.LinkError // of Rename
	switch {
	case errors.Is(err, fs.ErrNotExist):
		return errNotFound
	case errors.As(err, &pathError):
		return pathError.Err
	case errors.As(err, &linkError):
		return linkError.Err
	}
	return err
}

func quoted(verb, path string) string { return verb + " " + strconv.Quote(path) }

// writeFunction returns a function that writes a file. The flag tells what to do
// with the content that it already has.
func (in *Interpreter) writeFunction(flag int) nativeFunction {
	return func(pos token.Position, arguments []Value) []Value {
		path, content := arguments[0].asString(), arguments[1].asString()
		in.access(pos, quoted("write", path), func() error {
			file, err := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|flag, 0o666)
			if err != nil {
				return err
			}
			_, err = file.WriteString(content)
			// Some errors are only reported when the file is closed.
			return errors.Join(err, file.Close())
		})
		return nil
	}
}

// fileInfo returns the description of a file or directory, or nil if it does not
// exist or cannot be accessed.
func (in *Interpreter) fileInfo(pos token.Position, path string) (info fs.FileInfo) {
	in.await(pos, func() {
		if found, err := os.Stat(path); err == nil {
			info = found
		}
	})
	return info
}

// readLines reads the lines of a file, until yield returns false.
func (in *Interpreter) readLines(pos token.Position, path string, yield func(line Value) bool) {
	var file *os.File
	in.access(pos, quoted("read", path), func() (err error) {
		file, err = os.Open(path)
		return err
	})
	defer file.Close()

	// The buffer makes it possible to let the other tasks run once for every
	// large block of the file, and not for every line.
	reader := bufio.NewReaderSize(readerFunction(func(block []byte) (n int, err error) {
		in.access(pos, quoted("read", path), func() error {
			n, err = file.Read(block)
			if err == io.EOF {
				return nil // it is not a failure, but the reader must know it
			}
			return readingError(err, file.Stat)
		})
		return n, err
	}), 1<<16)
	for {
		line, err := reader.ReadString('\n')
		if err != nil && line == "" || !yield(stringValue(withoutLineEnd(line))) {
			return
		}
	}
}

// readerFunction makes a function an io.Reader.
type readerFunction func(block []byte) (int, error)

func (f readerFunction) Read(block []byte) (int, error) { return f(block) }

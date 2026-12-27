// Command loch is the interpreter for the Loch programming language.
//
// The language is described in SPEC.md at the root of the repository.
package main

import (
	"errors"
	"flag"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"runtime/debug"
	"strings"

	"github.com/venerons/loch"
	"github.com/venerons/loch/internal/checker"
	"github.com/venerons/loch/internal/format"
	"github.com/venerons/loch/internal/interp"
	"github.com/venerons/loch/internal/loader"
	"github.com/venerons/loch/internal/token"
)

const usage = `Loch is an interpreted scripting language.

Usage:

	loch                                 start an interactive session
	loch run [--strict] [--no-jit] FILE [ARGS...]
	                                     check and run a program; without the JIT
	                                     compiler, no code becomes machine code
	loch check [--strict] FILE           check a program without running it
	loch build [--strict] [-o OUTPUT] [--runtime LOCH] PATH
	                                     create an executable that contains a program
	                                     and the interpreter; for a directory, the
	                                     program is main.loch, and all the other files
	                                     are included too; the runtime is the loch
	                                     executable of another operating system, to
	                                     create an executable for it
	loch fmt [--check] PATH...           format source files, or only list those to format;
	                                     for a directory, all the .loch files in it
	loch version [--licenses]            show the version of Loch, or the licenses
	loch help                            show this help
`

func main() {
	// An executable created by "loch build" has no commands: all the arguments
	// are for the program that it contains.
	if status, ok := runEmbedded(os.Args[1:]); ok {
		os.Exit(status)
	}

	if len(os.Args) < 2 {
		os.Exit(interact(os.Stdin, os.Stdout))
	}

	switch command := os.Args[1]; command {
	case "run":
		os.Exit(run(os.Args[2:]))
	case "check":
		os.Exit(check(os.Args[2:]))
	case "build":
		os.Exit(build(os.Args[2:]))
	case "fmt":
		os.Exit(formatFiles(os.Args[2:]))
	case "version", "--version":
		os.Exit(showVersion(os.Args[2:]))
	case "help", "-h", "--help":
		fmt.Print(usage)
	default:
		fmt.Fprintf(os.Stderr, "loch: unknown command %q\n\n%s", command, usage)
		os.Exit(2)
	}
}

// run executes "loch run" with the given arguments and returns the exit status:
// that of the program, or 2 if the program is not valid.
func run(arguments []string) int {
	flags, strict := newFlags("run")
	noJIT := flags.Bool("no-jit", false, "only interpret the program, without compiling parts of it to machine code")
	arguments = parseFlags(flags, arguments)
	program := loadAndCheck(loader.New(), arguments[0], *strict)
	if program == nil {
		return 2
	}
	interpreter := interp.New(os.Stdout)
	if *noJIT {
		interpreter.JIT = "off"
	}
	return execute(interpreter, program, arguments[1:])
}

// execute executes a program that has already been checked, and returns the exit
// status: the one given to os.exit, otherwise 1 if the program ends with an
// exception or a deadlock.
func execute(interpreter *interp.Interpreter, program *loader.Module, arguments []string) int {
	interpreter.Arguments = arguments
	interpreter.Input = interp.NewInput(os.Stdin)
	interpreter.ErrorOutput = os.Stderr
	err := interpreter.Run(program)
	var exit *interp.Exit
	if errors.As(err, &exit) {
		return exit.Status
	}
	status := 0
	for _, err := range separate(err) {
		fmt.Fprintln(os.Stderr, err)
		status = 2
		var failure runtimeError
		if errors.As(err, &failure) {
			fmt.Fprint(os.Stderr, failure.StackTrace())
			status = 1
		}
	}
	return status
}

// runtimeError is an error that ends a program during its execution: an
// *interp.Exception or an *interp.Deadlock.
type runtimeError interface {
	error
	Description() string // without the position
	StackTrace() string
}

// separate returns the errors joined by errors.Join, even in several steps, or
// the only one. The list is empty if the error is nil.
func separate(err error) []error {
	if err == nil {
		return nil
	}
	joined, ok := err.(interface{ Unwrap() []error })
	if !ok {
		return []error{err}
	}
	var list []error
	for _, err := range joined.Unwrap() {
		list = append(list, separate(err)...)
	}
	return list
}

// check executes "loch check" with the given arguments and returns the exit
// status: 2 if the program is not valid.
func check(arguments []string) int {
	flags, strict := newFlags("check")
	files := parseFlags(flags, arguments)
	if len(files) > 1 {
		fail("check: only one file can be given; the modules it imports are checked too")
	}
	if loadAndCheck(loader.New(), files[0], *strict) == nil {
		return 2
	}
	return 0
}

// formatFiles executes "loch fmt" with the given arguments and returns the exit
// status: 2 if some file cannot be read, formatted or written, otherwise 1 if
// there are files to format and the option --check prevents it.
func formatFiles(arguments []string) int {
	flags := flag.NewFlagSet("loch fmt", flag.ExitOnError)
	onlyCheck := flags.Bool("check", false, "list the files to format, without changing them")
	flags.Parse(arguments)
	if flags.NArg() == 0 {
		fail("fmt: no file given")
	}

	status := 0
	files, errs := sourceFiles(flags.Args())
	for _, err := range errs {
		fmt.Fprintln(os.Stderr, err)
		status = 2
	}
	for _, file := range files {
		changed, err := formatFile(file, !*onlyCheck)
		switch {
		case err != nil:
			fmt.Fprintln(os.Stderr, err)
			status = 2
		case changed:
			fmt.Println(file)
			if *onlyCheck {
				status = max(status, 1)
			}
		}
	}
	return status
}

// sourceFiles replaces each directory in a list of paths with the source files
// that it and its subdirectories contain, except the hidden ones. It also returns
// the errors about the paths that cannot be read.
func sourceFiles(paths []string) (files []string, errs []error) {
	for _, root := range paths {
		filepath.WalkDir(root, func(path string, entry fs.DirEntry, err error) error {
			isHidden := path != root && strings.HasPrefix(entry.Name(), ".")
			switch {
			case err != nil:
				errs = append(errs, err)
			case entry.IsDir():
				if isHidden {
					return filepath.SkipDir
				}
			case path == root, filepath.Ext(path) == ".loch" && !isHidden:
				files = append(files, path)
			}
			return nil
		})
	}
	return files, errs
}

// formatFile formats a file, and rewrites it if write is true. It reports
// whether the file was not already in the canonical format.
func formatFile(file string, write bool) (changed bool, err error) {
	source, err := os.ReadFile(file)
	if err != nil {
		return false, err
	}
	formatted, err := format.Source(file, string(source))
	if err != nil || formatted == string(source) {
		return false, err
	}
	if write {
		// The permissions are not used, since the file exists.
		err = os.WriteFile(file, []byte(formatted), 0o644)
	}
	return true, err
}

// newFlags returns the options of a command that checks a program: --strict, to which
// others can be added.
func newFlags(command string) (flags *flag.FlagSet, strict *bool) {
	flags = flag.NewFlagSet("loch "+command, flag.ExitOnError)
	return flags, flags.Bool("strict", false, "report every implicit use of the type any")
}

// parseFlags interprets the options of a command that requires a file, and
// returns the arguments that follow them.
func parseFlags(flags *flag.FlagSet, arguments []string) []string {
	flags.Parse(arguments)
	if flags.NArg() == 0 {
		fail(strings.TrimPrefix(flags.Name(), "loch ") + ": no file given")
	}
	return flags.Args()
}

// showVersion executes "loch version" with the given arguments and returns the exit
// status.
func showVersion(arguments []string) int {
	flags := flag.NewFlagSet("loch version", flag.ExitOnError)
	licenses := flags.Bool("licenses", false, "show the licenses of Loch and of the parts of Go that it contains")
	flags.Parse(arguments)
	if *licenses {
		fmt.Printf("Loch is distributed under this license:\n\n%s\n", strings.Trim(loch.License, "\n"))
		fmt.Printf("\nIt contains parts of Go, which are distributed under this license:\n\n%s", loch.GoLicense)
		return 0
	}
	fmt.Println("loch " + version())
	return 0
}

// loadAndCheck reads a program with the given loader, and checks it. If there are mistakes, it writes
// them to standard error and returns nil.
func loadAndCheck(modules *loader.Loader, file string, strict bool) *loader.Module {
	program, err := modules.Load(file)
	if err != nil {
		var sourceError *token.Error
		if !errors.As(err, &sourceError) {
			fail(err.Error())
		}
		fmt.Fprintln(os.Stderr, err)
		return nil
	}
	c := checker.New()
	c.Strict = strict
	mistakes := c.Check(program)
	for _, mistake := range mistakes {
		fmt.Fprintln(os.Stderr, mistake)
	}
	if len(mistakes) > 0 {
		return nil
	}
	return program
}

// version returns the version of this executable.
//
// The version is not written in the source code: "go build" derives it from the
// git tags of the repository and records it in the executable. On a commit
// without a tag it is a pseudo-version, which includes the time and the hash of
// the commit. It is "(devel)" if the information is missing, for example when
// building outside a git repository.
func version() string {
	info, _ := debug.ReadBuildInfo()
	return versionOf(info)
}

// versionOf returns the version recorded in an executable. The information is nil
// if it is missing.
func versionOf(info *debug.BuildInfo) string {
	if info == nil || info.Main.Version == "" {
		return "(devel)"
	}
	return info.Main.Version
}

// fail prints an error message to standard error and exits with status 2.
func fail(message string) {
	fmt.Fprintln(os.Stderr, "loch: "+message)
	os.Exit(2)
}

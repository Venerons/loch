package main

import (
	"debug/buildinfo"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"runtime"
	"runtime/debug"
	"strings"

	"github.com/venerons/loch/internal/bundle"
	"github.com/venerons/loch/internal/interp"
	"github.com/venerons/loch/internal/loader"
)

// build executes "loch build" with the given arguments and returns the exit
// status: 2 if the program is not valid, or if the executable cannot be created.
//
// For a file, the executable contains only the modules of the program. For a
// directory, it contains all its files, which are listed: this way it is easy to
// notice those that should not be there.
func build(arguments []string) int {
	flags, strict := newFlags("build")
	output := flags.String("o", "", "the `file` to create (default: the name of the file, without .loch, or of the directory)")
	runtimeFile := flags.String("runtime", "", "the loch executable to put in the output, a `file` for another operating system or processor (default: this one)")
	flags.Parse(arguments)
	switch flags.NArg() {
	case 0:
		fail("build: no file or directory given")
	case 1:
	default:
		fail("build: only one file or directory can be given, after the options")
	}

	source := flags.Arg(0)
	file, isDirectory := source, false
	if info, err := os.Stat(source); err == nil && info.IsDir() {
		file, isDirectory = filepath.Join(source, "main.loch"), true
	}
	program := loadAndCheck(loader.New(), file, *strict)
	if program == nil {
		return 2
	}

	interpreter, system, err := findInterpreter(*runtimeFile)
	if *output == "" {
		*output = defaultOutput(source, system)
	}
	var resources []string
	if err == nil && isDirectory {
		resources, err = bundle.Resources(source)
	}
	if err == nil {
		err = bundle.Create(*output, interpreter, program, resources)
	}
	if err != nil {
		fmt.Fprintln(os.Stderr, "loch: build:", err)
		return 2
	}
	for _, name := range resources {
		fmt.Println(filepath.Join(source, filepath.FromSlash(name)))
	}
	return 0
}

// findInterpreter returns the path of the interpreter to put in an executable, and
// its operating system. It is the one given with the option --runtime, if any,
// otherwise the one that is running.
func findInterpreter(runtimeFile string) (path, system string, err error) {
	if runtimeFile == "" {
		path, err = os.Executable()
		return path, runtime.GOOS, err
	}
	// Go records this information in all the executables, and can read it
	// whatever their operating system is.
	info, err := buildinfo.ReadFile(runtimeFile)
	var pathError *fs.PathError
	if errors.As(err, &pathError) {
		return "", "", err // the file cannot be read
	}
	if err != nil {
		info = nil // it is not an executable, or it is not written in Go
	}
	own, _ := debug.ReadBuildInfo()
	system, err = checkRuntime(info, own)
	if err != nil {
		return "", "", fmt.Errorf("%s %w", runtimeFile, err)
	}
	if bundle.IsProgram(runtimeFile) {
		return "", "", fmt.Errorf("%s already contains a program: the runtime must be the plain loch executable", runtimeFile)
	}
	return runtimeFile, system, nil
}

// checkRuntime verifies that an executable is the same version of Loch as this
// one, given the information recorded in both, and returns its operating system.
// Another version could reject the program, although it has just been checked, or
// give it a different meaning; those before "loch build" would ignore it.
func checkRuntime(info, own *debug.BuildInfo) (system string, err error) {
	if info == nil || own == nil || info.Path != own.Path {
		return "", errors.New("is not an executable of Loch")
	}
	if theirs, ours := versionOf(info), versionOf(own); theirs != ours {
		return "", fmt.Errorf("is loch %s, but this is loch %s: the versions must be the same", theirs, ours)
	}
	for _, setting := range info.Settings {
		if setting.Key == "GOOS" {
			system = setting.Value
		}
	}
	return system, nil
}

// defaultOutput returns the name of the executable created from a file or a
// directory for an operating system, in the current directory.
func defaultOutput(source, system string) string {
	// The absolute path gives a name also to directories like "." and "..".
	if absolute, err := filepath.Abs(source); err == nil {
		source = absolute
	}
	name := strings.TrimSuffix(filepath.Base(source), ".loch")
	if system == "windows" {
		name += ".exe"
	}
	return name
}

// runEmbedded executes the program that "loch build" put in this executable, and
// returns its exit status. The second result is false if there is no program,
// because this is the plain interpreter.
func runEmbedded(arguments []string) (status int, ok bool) {
	executable, err := os.Executable()
	if err != nil {
		return 0, false
	}
	embedded, err := bundle.Open(executable)
	if err != nil {
		fail("cannot read the program in this executable: " + err.Error())
	}
	if embedded == nil {
		return 0, false
	}
	// The program was already checked by "loch build", but the interpreter needs
	// the types that the checker records in the syntax tree.
	program := loadAndCheck(loader.NewEmbedded(embedded.Files), filepath.FromSlash(embedded.Main), false)
	if program == nil {
		return 2, true
	}
	interpreter := interp.New(os.Stdout)
	interpreter.Resources = embedded.Resources
	return execute(interpreter, program, arguments), true
}

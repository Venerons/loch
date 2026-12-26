package main

import (
	"flag"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strings"

	"github.com/venerons/loch/internal/bundle"
	"github.com/venerons/loch/internal/loader"
)

// build executes "loch build" with the given arguments and returns the exit
// status: 2 if the program is not valid, or if the executable cannot be created.
//
// For a file, the executable contains only the modules of the program. For a
// directory, it contains all its files, which are listed: this way it is easy to
// notice those that should not be there.
func build(arguments []string) int {
	flags := flag.NewFlagSet("loch build", flag.ExitOnError)
	strict := flags.Bool("strict", false, "report every implicit use of the type any")
	output := flags.String("o", "", "the `file` to create (default: the name of the file, without .loch, or of the directory)")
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
	if *output == "" {
		*output = defaultOutput(source)
	}

	var resources []string
	interpreter, err := os.Executable()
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

// defaultOutput returns the name of the executable created from a file or a
// directory, in the current directory.
func defaultOutput(source string) string {
	// The absolute path gives a name also to directories like "." and "..".
	if absolute, err := filepath.Abs(source); err == nil {
		source = absolute
	}
	name := strings.TrimSuffix(filepath.Base(source), ".loch")
	if runtime.GOOS == "windows" {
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
	return execute(program, arguments, embedded.Resources), true
}

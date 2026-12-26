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
func build(arguments []string) int {
	flags := flag.NewFlagSet("loch build", flag.ExitOnError)
	strict := flags.Bool("strict", false, "report every implicit use of the type any")
	output := flags.String("o", "", "the `file` to create (default: the name of the program, without .loch)")
	flags.Parse(arguments)
	switch flags.NArg() {
	case 0:
		fail("build: no file given")
	case 1:
	default:
		fail("build: only one file can be given, after the options; the modules it imports are included too")
	}

	file := flags.Arg(0)
	program := loadAndCheck(loader.New(), file, *strict)
	if program == nil {
		return 2
	}
	if *output == "" {
		*output = defaultOutput(file)
	}
	interpreter, err := os.Executable()
	if err == nil {
		err = bundle.Create(*output, interpreter, program)
	}
	if err != nil {
		fmt.Fprintln(os.Stderr, "loch: build:", err)
		return 2
	}
	return 0
}

// defaultOutput returns the name of the executable created from a file, in the
// current directory.
func defaultOutput(file string) string {
	name := strings.TrimSuffix(filepath.Base(file), ".loch")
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
	return execute(program, arguments), true
}

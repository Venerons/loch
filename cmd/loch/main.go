// Command loch is the interpreter for the Loch programming language.
//
// The language is described in SPEC.md at the root of the repository.
package main

import (
	"errors"
	"flag"
	"fmt"
	"os"
	"runtime/debug"

	"github.com/venerons/loch/internal/interp"
	"github.com/venerons/loch/internal/loader"
	"github.com/venerons/loch/internal/token"
)

const usage = `Loch is an interpreted scripting language.

Usage:

	loch                                 start an interactive session
	loch run [--strict] FILE [ARGS...]   check and run a program
	loch check [--strict] FILE           check a program without running it
	loch fmt FILE...                     format source files
	loch version                         show the version of Loch
	loch help                            show this help
`

func main() {
	if len(os.Args) < 2 {
		interact(os.Stdin, os.Stdout)
		return
	}

	switch command := os.Args[1]; command {
	case "run":
		os.Exit(run(os.Args[2:]))
	case "check", "fmt":
		fail(command + ": not implemented yet")
	case "version", "--version":
		fmt.Println("loch " + version())
	case "help", "-h", "--help":
		fmt.Print(usage)
	default:
		fmt.Fprintf(os.Stderr, "loch: unknown command %q\n\n%s", command, usage)
		os.Exit(2)
	}
}

// run executes "loch run" with the given arguments and returns the exit status:
// 1 if the program ends with an exception, 2 if the program is not valid.
func run(arguments []string) int {
	flags := flag.NewFlagSet("loch run", flag.ExitOnError)
	strict := flags.Bool("strict", false, "report every implicit use of the type any")
	flags.Parse(arguments)
	if flags.NArg() == 0 {
		fail("run: no file given")
	}
	if *strict {
		fail("run: --strict is not implemented yet")
	}

	// The other arguments are for the program, which will be able to read them
	// when the module std/os is available.
	program, err := loader.New().Load(flags.Arg(0))
	if err != nil {
		var sourceError *token.Error
		if !errors.As(err, &sourceError) {
			fail(err.Error())
		}
		fmt.Fprintln(os.Stderr, err)
		return 2
	}
	err = interp.New(os.Stdout).Run(program)
	if err == nil {
		return 0
	}
	fmt.Fprintln(os.Stderr, err)
	var thrown *interp.Exception
	if errors.As(err, &thrown) {
		fmt.Fprint(os.Stderr, thrown.StackTrace())
		return 1
	}
	return 2
}

// version returns the version of this executable.
//
// The version is not written in the source code: "go build" derives it from the
// git tags of the repository and records it in the executable. On a commit
// without a tag it is a pseudo-version, which includes the time and the hash of
// the commit. It is "(devel)" if the information is missing, for example when
// building outside a git repository.
func version() string {
	info, ok := debug.ReadBuildInfo()
	if !ok || info.Main.Version == "" {
		return "(devel)"
	}
	return info.Main.Version
}

// fail prints an error message to standard error and exits with status 2.
func fail(message string) {
	fmt.Fprintln(os.Stderr, "loch: "+message)
	os.Exit(2)
}

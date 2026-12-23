package main

import (
	"errors"
	"fmt"
	"io"

	"github.com/venerons/loch/internal/ast"
	"github.com/venerons/loch/internal/checker"
	"github.com/venerons/loch/internal/interp"
	"github.com/venerons/loch/internal/loader"
	"github.com/venerons/loch/internal/parser"
	"github.com/venerons/loch/internal/token"
)

const (
	prompt             = "> "
	continuationPrompt = "... " // when an entry goes on in the next line
)

// interact runs an interactive session: it reads entries from input, executes
// each of them as soon as it is complete, and writes the results to output. It
// ends when the input does, or when an entry calls os.exit. It returns the exit
// status.
//
// This is often called a REPL: read, evaluate, print, loop.
func interact(input io.Reader, output io.Writer) int {
	s := session{loader.New(), checker.New(), interp.New(output)}
	// The entries can read the input too, with std/io: for example, the line that
	// follows io.read_line() is its result, and not an entry.
	lines := interp.NewInput(input)
	s.interpreter.Input = lines
	entry := ""
	for {
		if entry == "" {
			fmt.Fprint(output, prompt)
		} else {
			fmt.Fprint(output, continuationPrompt)
		}
		line, readError := lines.ReadLine()
		atEnd := readError != nil
		entry += line

		tree, err := parser.ParseEntry("input", entry)
		var syntaxError *token.Error
		if errors.As(err, &syntaxError) && syntaxError.Incomplete && !atEnd {
			continue
		}
		entry = ""
		if err == nil {
			err = s.execute(tree)
		}
		var exit *interp.Exit
		if errors.As(err, &exit) {
			return exit.Status
		}
		if atEnd {
			fmt.Fprintln(output) // leave the line of the prompt
		}
		reportEntryErrors(output, err)
		if atEnd {
			reportEntryErrors(output, s.interpreter.Close())
			return 0
		}
	}
}

// session contains what remembers the previous entries.
type session struct {
	modules     *loader.Loader
	checker     *checker.Checker
	interpreter *interp.Interpreter
}

// execute loads the modules imported by an entry, whose paths are relative to
// the current directory, then checks the entry and executes it.
func (s *session) execute(tree *ast.File) error {
	entry, err := s.modules.LoadImports(tree, ".")
	if err != nil {
		return err
	}
	var mistakes []error
	for _, mistake := range s.checker.CheckEntry(entry) {
		mistakes = append(mistakes, mistake)
	}
	if len(mistakes) > 0 {
		return errors.Join(mistakes...)
	}
	return s.interpreter.RunEntry(entry)
}

// reportEntryErrors describes one or more errors without their position, which is
// not useful when the entry is just above.
func reportEntryErrors(output io.Writer, err error) {
	for _, err := range separate(err) {
		var failure runtimeError
		var mistake *token.Error
		switch {
		case errors.As(err, &failure):
			fmt.Fprintf(output, "%s\n%s", failure.Description(), failure.StackTrace())
		case errors.As(err, &mistake):
			fmt.Fprintf(output, "check error: %s\n", mistake.Message)
		default:
			fmt.Fprintln(output, err)
		}
	}
}

package interp

import (
	"io"
	"strings"

	"github.com/venerons/loch/internal/token"
	"github.com/venerons/loch/internal/types"
)

// ioFunctions returns the functions of std/io. They are declared, and described,
// in the file io.loch of the package stdlib.
func (in *Interpreter) ioFunctions() map[string]nativeFunction {
	return map[string]nativeFunction{
		"read_line": func(pos token.Position, _ []Value) []Value {
			line, ok := in.readInput(pos)
			if !ok {
				return []Value{nilValue}
			}
			return []Value{stringValue(withoutLineEnd(line))}
		},
		"input_lines": in.iteratorFunction("input_lines", func(pos token.Position, _ []Value, yield func(Value) bool) {
			for {
				line, ok := in.readInput(pos)
				if !ok || !yield(stringValue(withoutLineEnd(line))) {
					return
				}
			}
		}),
		"read_all": func(pos token.Position, _ []Value) []Value {
			var text strings.Builder
			for {
				line, ok := in.readInput(pos)
				if !ok {
					return []Value{stringValue(text.String())}
				}
				text.WriteString(line)
			}
		},
		"print_error": func(pos token.Position, arguments []Value) []Value {
			io.WriteString(in.ErrorOutput, in.joinValues(pos, arguments)+"\n")
			return nil
		},
	}
}

// readInput reads a line of the input, including the characters that end it,
// while the other tasks run. If ok is false, the input is over.
func (in *Interpreter) readInput(pos token.Position) (line string, ok bool) {
	line, err := in.Input.readLine(func(function func()) { in.await(pos, function) })
	if err != nil && err != io.EOF {
		throw(pos, types.IOError, "cannot read the input: %v", reasonOf(err))
	}
	return line, line != ""
}

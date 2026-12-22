package interp

import (
	"fmt"

	"github.com/venerons/loch/internal/token"
)

// The types of the errors thrown by the runtime (SPEC.md, "Run-time errors").
const (
	typeError          = "TypeError"
	nilError           = "NilError"
	indexError         = "IndexError"
	divisionError      = "DivisionError"
	conversionError    = "ConversionError"
	stackOverflowError = "StackOverflowError"

	// undefinedError is for mistakes that the checker will find before
	// execution (stage 4), such as undefined names. They have no type.
	undefinedError = ""
)

// RuntimeError is an error that occurred during the execution of a program.
type RuntimeError struct {
	Pos     token.Position
	Type    string
	Message string
}

func (e *RuntimeError) Error() string {
	if e.Type == "" {
		return fmt.Sprintf("%v: %s", e.Pos, e.Message)
	}
	return fmt.Sprintf("%v: %s: %s", e.Pos, e.Type, e.Message)
}

// throw interrupts the execution of the program with an error.
//
// Loch exceptions are Go panics. Both abandon the functions being executed, one
// after the other, until someone handles them, so the functions of the
// interpreter need not return errors and check them at every step.
func throw(pos token.Position, errorType, format string, args ...any) {
	panic(&RuntimeError{Pos: pos, Type: errorType, Message: fmt.Sprintf(format, args...)})
}

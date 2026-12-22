package interp

import (
	"fmt"
	"strings"

	"github.com/venerons/loch/internal/token"
)

// The types of the errors thrown by the runtime (SPEC.md, "Run-time errors").
var (
	typeError          = &Type{"TypeError"}
	nilError           = &Type{"NilError"}
	indexError         = &Type{"IndexError"}
	divisionError      = &Type{"DivisionError"}
	conversionError    = &Type{"ConversionError"}
	channelError       = &Type{"ChannelError"}
	stackOverflowError = &Type{"StackOverflowError"}
	timeoutError       = &Type{"TimeoutError"}
	assertionError     = &Type{"AssertionError"}

	// genericError is the type of the errors created by errors.new and
	// errors.wrap.
	genericError = &Type{"Error"}

	// errorInterface is the predeclared type error, which includes all errors.
	errorInterface = &Type{"error"}
)

// Error is the object that error values refer to.
//
// For now it is the only kind of value that can be thrown. When programs can
// declare structs, all values with a method message will be errors.
type Error struct {
	Type    *Type
	Message string
	Pos     token.Position // where it was thrown
	cause   Value          // the original error, for errors created by errors.wrap

	// stack is recorded when the error is thrown for the first time, and it is
	// kept if the error is thrown again. The first element is the function
	// that threw the error, the last one is the module.
	stack []stackEntry
}

// stackEntry is a function being executed.
type stackEntry struct {
	function string         // empty for the top level of the module
	pos      token.Position // the point reached by the execution
}

// Error describes the error, with its position but without the stack trace.
func (e *Error) Error() string {
	return e.Pos.String() + ": " + e.Description()
}

// Description returns the type and the message of the error.
func (e *Error) Description() string {
	return e.Type.name + ": " + e.Message
}

// Long stack traces are abbreviated: only their first and last lines are
// interesting, because the others usually repeat the same calls.
const (
	firstTraceLines = 10
	lastTraceLines  = 5
)

// StackTrace returns the calls that led to the error, one for each line. It is
// empty if the error was thrown at the top level of the module.
func (e *Error) StackTrace() string {
	if len(e.stack) <= 1 {
		return ""
	}
	var trace strings.Builder
	omitted := len(e.stack) - firstTraceLines - lastTraceLines
	for i, entry := range e.stack {
		if omitted > 1 && i >= firstTraceLines && i < firstTraceLines+omitted {
			if i == firstTraceLines {
				fmt.Fprintf(&trace, "  ... %d more calls\n", omitted)
			}
			continue
		}
		if entry.function == "" {
			fmt.Fprintf(&trace, "  at %v\n", entry.pos)
		} else {
			fmt.Fprintf(&trace, "  at %s (%v)\n", entry.function, entry.pos)
		}
	}
	return trace.String()
}

// throw throws a new error.
//
// Loch exceptions are Go panics. Both abandon the functions being executed, one
// after the other, until someone handles them, so the functions of the
// interpreter need not return errors and check them at every step.
func throw(pos token.Position, errorType *Type, format string, args ...any) {
	panic(&Error{Pos: pos, Type: errorType, Message: fmt.Sprintf(format, args...)})
}

// fail stops the program because of a mistake in its text, such as an undefined
// name. These are not exceptions, and cannot be caught: in stage 4 the checker
// will find them before the program is executed.
func fail(pos token.Position, format string, args ...any) {
	panic(&token.Error{Pos: pos, Message: fmt.Sprintf(format, args...)})
}

// attempt executes an action and returns the error thrown by it, if any.
func (in *Interpreter) attempt(action func()) (thrown *Error) {
	depth := len(in.calls)
	defer func() {
		r := recover()
		if r == nil {
			return
		}
		err, ok := r.(*Error)
		if !ok {
			panic(r) // not an exception: see fail
		}
		// The functions that were being executed have been abandoned, but they
		// are still in the list of calls, which now serves its purpose.
		if err.stack == nil {
			err.stack = in.stackAt(err.Pos)
		}
		in.calls = in.calls[:depth]
		thrown = err
	}()
	action()
	return nil
}

// stackAt describes the functions being executed, given the point reached by
// the innermost one.
func (in *Interpreter) stackAt(pos token.Position) []stackEntry {
	var stack []stackEntry
	for i := len(in.calls) - 1; i >= 0; i-- {
		name := in.calls[i].function.name
		if name == "" {
			name = "fn"
		}
		stack = append(stack, stackEntry{function: name, pos: pos})
		// The caller has reached the point where it called this function.
		pos = in.calls[i].pos
	}
	return append(stack, stackEntry{pos: pos})
}

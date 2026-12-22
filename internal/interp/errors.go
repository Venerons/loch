package interp

import (
	"fmt"
	"strings"

	"github.com/venerons/loch/internal/token"
)

// The types of the errors thrown by the runtime (SPEC.md, "Run-time errors").
var (
	typeError          = newErrorType("TypeError")
	nilError           = newErrorType("NilError")
	indexError         = newErrorType("IndexError")
	divisionError      = newErrorType("DivisionError")
	conversionError    = newErrorType("ConversionError")
	channelError       = newErrorType("ChannelError")
	stackOverflowError = newErrorType("StackOverflowError")
	timeoutError       = newErrorType("TimeoutError")
	assertionError     = newErrorType("AssertionError")

	// genericError is the type of the errors created by errors.new and
	// errors.wrap.
	genericError = newErrorType("Error")
)

func newErrorType(name string) *Type {
	return &Type{kind: KindError, name: name}
}

// Error is the object that the values of the types above refer to. The errors
// defined by programs are ordinary values with a method message.
type Error struct {
	message   string
	cause     Value      // the original error, for errors created by errors.wrap
	exception *Exception // if it has been thrown: see throwValue
}

// Exception is an error that has been thrown. It adds to the value what is
// known about the moment when it was thrown for the first time.
type Exception struct {
	Pos         token.Position
	value       Value
	description string // set only if the program does not catch the exception

	// The first element of stack is the function that threw the error, the last
	// one is the module.
	stack []stackEntry
}

// stackEntry is a function being executed.
type stackEntry struct {
	function string         // empty for the top level of the module
	pos      token.Position // the point reached by the execution
}

// Error describes the error, with its position but without the stack trace.
func (e *Exception) Error() string {
	return e.Pos.String() + ": " + e.Description()
}

// Description returns the type and the message of the error.
func (e *Exception) Description() string {
	return e.description
}

// Long stack traces are abbreviated: only their first and last lines are
// interesting, because the others usually repeat the same calls.
const (
	firstTraceLines = 10
	lastTraceLines  = 5
)

// StackTrace returns the calls that led to the error, one for each line. It is
// empty if the error was thrown at the top level of the module.
func (e *Exception) StackTrace() string {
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
	throwValue(pos, newError(errorType, fmt.Sprintf(format, args...), nilValue))
}

func newError(t *Type, message string, cause Value) Value {
	return Value{typ: t, ref: &Error{message: message, cause: cause}}
}

// throwValue throws an error. The object that represents the error remembers
// the exception, so that if the program catches the error and throws it again,
// the position and the stack trace are still the original ones.
func throwValue(pos token.Position, value Value) {
	exception := exceptionOf(value)
	switch {
	case exception == nil:
		// A value without identity, such as an enumerator: it cannot remember.
		panic(&Exception{Pos: pos, value: value})
	case *exception == nil:
		*exception = &Exception{Pos: pos, value: value}
	}
	panic(*exception)
}

// exceptionOf returns the place where an error remembers its exception, or nil
// if there is none.
func exceptionOf(value Value) **Exception {
	switch value.kind() {
	case KindError:
		return &value.asError().exception
	case KindStruct:
		return &value.asStruct().exception
	}
	return nil
}

// errorMessage calls the method message of an error.
func (in *Interpreter) errorMessage(pos token.Position, value Value) string {
	method, _ := findMember(pos, value, "message")
	results := in.invoke(pos, method.asFunction(), nil)
	if len(results) != 1 || results[0].kind() != KindString {
		throw(pos, typeError, "the method message of %v must return a string", value.typ)
	}
	return results[0].asString()
}

// describe prepares the description of an exception that has not been caught.
func (in *Interpreter) describe(exception *Exception) {
	message := ""
	if in.attempt(func() { message = in.errorMessage(exception.Pos, exception.value) }) != nil {
		message = "(the method message has thrown an exception)"
	}
	exception.description = exception.value.typ.String() + ": " + message
}

// fail stops the program because of a mistake in its text, such as an undefined
// name. These are not exceptions, and cannot be caught. The checker finds nearly
// all of them before the program is executed; what remains is, for example, a
// function called before the declaration of a module variable that it uses.
func fail(pos token.Position, format string, args ...any) {
	panic(&token.Error{Pos: pos, Message: fmt.Sprintf(format, args...)})
}

// attempt executes an action and returns the error thrown by it, if any.
func (in *Interpreter) attempt(action func()) (thrown *Exception) {
	depth := len(in.calls)
	defer func() {
		r := recover()
		if r == nil {
			return
		}
		err, ok := r.(*Exception)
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
		stack = append(stack, stackEntry{function: in.calls[i].name, pos: pos})
		// The caller has reached the point where it called this function.
		pos = in.calls[i].pos
	}
	return append(stack, stackEntry{pos: pos})
}

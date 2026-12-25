package types

// The types of the errors defined in std/errors (SPEC.md, "Run-time errors").
var (
	GenericError       = newErrorType("Error")
	TypeError          = newErrorType("TypeError")
	NilError           = newErrorType("NilError")
	IndexError         = newErrorType("IndexError")
	DivisionError      = newErrorType("DivisionError")
	ConversionError    = newErrorType("ConversionError")
	ChannelError       = newErrorType("ChannelError")
	IteratorError      = newErrorType("IteratorError")
	StackOverflowError = newErrorType("StackOverflowError")
	TimeoutError       = newErrorType("TimeoutError")
	AssertionError     = newErrorType("AssertionError")
	ArgumentError      = newErrorType("ArgumentError")
	NotFoundError      = newErrorType("NotFoundError")
	IOError            = newErrorType("IOError")
	ParseError         = newErrorType("ParseError")

	ErrorTypes = []*Type{
		GenericError, TypeError, NilError, IndexError, DivisionError, ConversionError,
		ChannelError, IteratorError, StackOverflowError, TimeoutError, AssertionError, ArgumentError,
		NotFoundError, IOError, ParseError,
	}
)

// Failure is the union of the errors that can also happen in a correct program,
// because they depend on something outside it. The others reveal a mistake in the
// program.
var Failure = UnionOf(GenericError, NotFoundError, IOError, ParseError, ConversionError, TimeoutError)

func newErrorType(name string) *Type {
	return &Type{Kind: Error, Name: name, Methods: ErrorType.Methods}
}

// Functions contains the types of the predeclared functions.
//
// The results of clone, min and max have the type of their arguments, which
// cannot be described by a function type. The types given here are used when
// these functions are not called directly. This is not possible for next, since
// even the number of its results depends on the iterator.
var Functions = map[string]*Type{
	"print":    VariadicOf([]*Type{AnyType}),
	"println":  VariadicOf([]*Type{AnyType}),
	"tostring": FunctionOf([]*Type{AnyType}, StringType),
	"typeof":   FunctionOf([]*Type{AnyType}, StringType),
	"assert":   VariadicOf([]*Type{BoolType, AnyType}),
	"clone":    FunctionOf([]*Type{AnyType}, AnyType),
	"min":      VariadicOf([]*Type{AnyType, AnyType}, AnyType),
	"next":     FunctionOf([]*Type{AnyType}, AnyType),
	"max":      VariadicOf([]*Type{AnyType, AnyType}, AnyType),
}

// ErrorFunctions contains the types of the functions of std/errors.
var ErrorFunctions = map[string]*Type{
	"new":   FunctionOf([]*Type{StringType}, ErrorType),
	"wrap":  FunctionOf([]*Type{ErrorType, StringType}, ErrorType),
	"cause": FunctionOf([]*Type{ErrorType}, OptionalOf(ErrorType)),
	"stack": FunctionOf([]*Type{ErrorType}, StringType),
}

// The types defined in std/sync.
var (
	MutexType = &Type{Kind: Mutex, Name: "Mutex", Methods: map[string]*Type{
		"lock":   FunctionOf(nil),
		"unlock": FunctionOf(nil),
	}}
	LockError = newErrorType("LockError")
)

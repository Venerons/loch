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

	ErrorTypes = []*Type{
		GenericError, TypeError, NilError, IndexError, DivisionError, ConversionError,
		ChannelError, IteratorError, StackOverflowError, TimeoutError, AssertionError,
	}
)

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

// TimeFunctions contains the types of the functions of std/time.
var TimeFunctions = map[string]*Type{
	"sleep": FunctionOf([]*Type{FloatType}),
}

// TimeUnits contains the units of std/time, in seconds. They have type float.
var TimeUnits = map[string]float64{
	"millisecond": 0.001,
	"second":      1,
	"minute":      60,
	"hour":        3600,
}

// The types defined in std/sync.
var (
	MutexType = &Type{Kind: Mutex, Name: "Mutex", Methods: map[string]*Type{
		"lock":   FunctionOf(nil),
		"unlock": FunctionOf(nil),
	}}
	LockError = newErrorType("LockError")
)

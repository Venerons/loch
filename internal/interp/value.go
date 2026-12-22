package interp

import (
	"math"

	"github.com/venerons/loch/internal/ast"
	"github.com/venerons/loch/internal/token"
)

// Kind is a class of types.
type Kind uint8

const (
	kindIncomplete Kind = iota // a type being declared: see Interpreter.complete

	KindNil
	KindBool
	KindInt
	KindFloat
	KindByte
	KindString
	KindArray
	KindMap
	KindFunction
	KindStruct
	KindEnum
	KindError // the errors defined in std/errors

	// The types of these kinds do not have values of their own: a variable of
	// type any contains a value of some other type.
	KindAny
	KindOptional
	KindInterface

	// Types and modules are values only inside the interpreter: they are the
	// result of evaluating their names.
	KindType
	KindModule
)

// Value is a Loch value: its type, and its data in one of the other fields.
//
// Scalars are stored in bits, so that arithmetic does not allocate memory. The
// other values are stored in ref. The zero Value is nil.
type Value struct {
	typ  *Type  // nil for the value nil
	bits uint64 // bool (0 or 1), int, float (IEEE 754 encoding), byte, enum
	ref  any    // string, *Array, *Map, *Function, *Struct, *Error, *Type, *Module
}

// Array is the object that array values refer to.
type Array struct {
	elements []Value
}

// Function is the object that function values refer to: either a function
// written in Loch, with a literal and a scope, or one implemented in Go.
type Function struct {
	name       string // empty for function literals
	parameters int    // number of parameters, including the variadic one
	variadic   bool

	// For methods: the name of the receiver in the declaration, and its value
	// in this call.
	receiverName string
	receiver     Value

	literal *ast.FunctionLit
	scope   *scope // where the function was created: this makes it a closure

	native func(pos token.Position, arguments []Value) []Value
}

// Module is a module that has been executed. Its exports are the variables of
// the module, not copies, so that who imports them sees their current values.
type Module struct {
	path    string
	exports map[string]*variable
}

var nilValue = Value{}

func boolValue(b bool) Value {
	if b {
		return Value{typ: boolType, bits: 1}
	}
	return Value{typ: boolType}
}

func intValue(i int64) Value          { return Value{typ: intType, bits: uint64(i)} }
func floatValue(f float64) Value      { return Value{typ: floatType, bits: math.Float64bits(f)} }
func byteValue(b byte) Value          { return Value{typ: byteType, bits: uint64(b)} }
func stringValue(s string) Value      { return Value{typ: stringType, ref: s} }
func mapValue(m *Map) Value           { return Value{typ: objectType, ref: m} }
func functionValue(f *Function) Value { return Value{typ: functionType, ref: f} }
func typeValue(t *Type) Value         { return Value{typ: typeType, ref: t} }
func moduleValue(m *Module) Value     { return Value{typ: moduleType, ref: m} }

func arrayValue(elements []Value) Value {
	return Value{typ: arrayType, ref: &Array{elements: elements}}
}

func structValue(t *Type, fields []Value) Value {
	return Value{typ: t, ref: &Struct{fields: fields}}
}

// numberValue creates a value of an int, byte or enum type. If the number is
// too large for a byte, only its lowest 8 bits are kept.
func numberValue(t *Type, i int64) Value {
	if t.kind == KindByte {
		i = int64(byte(i))
	}
	return Value{typ: t, bits: uint64(i)}
}

// The following methods return the data of a value, whose kind must be the
// right one.

func (v Value) asBool() bool          { return v.bits != 0 }
func (v Value) asString() string      { return v.ref.(string) }
func (v Value) asArray() *Array       { return v.ref.(*Array) }
func (v Value) asMap() *Map           { return v.ref.(*Map) }
func (v Value) asFunction() *Function { return v.ref.(*Function) }
func (v Value) asError() *Error       { return v.ref.(*Error) }
func (v Value) asStruct() *Struct     { return v.ref.(*Struct) }
func (v Value) asType() *Type         { return v.ref.(*Type) }
func (v Value) asModule() *Module     { return v.ref.(*Module) }

// asInt returns the value of an int, byte or enum.
func (v Value) asInt() int64 { return int64(v.bits) }

// asFloat returns the value of any number, converted to float.
func (v Value) asFloat() float64 {
	if v.kind() == KindFloat {
		return math.Float64frombits(v.bits)
	}
	return float64(v.asInt())
}

func (v Value) kind() Kind {
	if v.typ == nil {
		return KindNil
	}
	return v.typ.kind
}

func (v Value) isNil() bool { return v.typ == nil }

// isInteger reports whether the value is an int or a byte.
func (v Value) isInteger() bool { return v.kind() == KindInt || v.kind() == KindByte }

func (v Value) isNumber() bool { return v.isInteger() || v.kind() == KindFloat }

// typeName returns the name of the type of the value, for error messages.
func (v Value) typeName() string {
	switch v.typ {
	case nil:
		return "nil"
	case arrayType:
		return "array"
	case objectType:
		return "map"
	case functionType:
		return "function"
	}
	return v.typ.String()
}

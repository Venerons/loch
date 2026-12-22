package interp

import (
	"math"

	"github.com/venerons/loch/internal/ast"
	"github.com/venerons/loch/internal/token"
)

// Kind is the kind of a run-time value.
type Kind uint8

const (
	KindNil Kind = iota
	KindBool
	KindInt
	KindFloat
	KindByte
	KindString
	KindArray
	KindMap
	KindFunction
	KindError
	KindType   // for now, only the types of errors
	KindModule // an imported module
)

// Value is a Loch value: its kind, and its data in one of the other fields.
//
// Scalars are stored in bits, so that arithmetic does not allocate memory. The
// other values are stored in ref. The zero Value is nil.
//
// Values are only created by the functions below, and are always represented in
// the same way: two values of the same kind are equal in Loch exactly when the
// two structures are equal in Go. The only exception are floats (NaN and -0).
type Value struct {
	kind Kind
	bits uint64 // bool (0 or 1), int, float (IEEE 754 encoding), byte
	ref  any    // string, *Array, *Map, *Function, *Error, *Type, *Module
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

	literal *ast.FunctionLit
	scope   *scope // where the function was created: this makes it a closure

	native func(pos token.Position, arguments []Value) []Value
}

// Type is a type used in an expression, such as errors.TypeError.
type Type struct {
	name string
}

// Module is an imported module, with the values of its exported names.
type Module struct {
	path    string
	exports map[string]Value
}

var nilValue = Value{}

func boolValue(b bool) Value {
	if b {
		return Value{kind: KindBool, bits: 1}
	}
	return Value{kind: KindBool}
}

func intValue(i int64) Value          { return Value{kind: KindInt, bits: uint64(i)} }
func floatValue(f float64) Value      { return Value{kind: KindFloat, bits: math.Float64bits(f)} }
func byteValue(b byte) Value          { return Value{kind: KindByte, bits: uint64(b)} }
func stringValue(s string) Value      { return Value{kind: KindString, ref: s} }
func mapValue(m *Map) Value           { return Value{kind: KindMap, ref: m} }
func functionValue(f *Function) Value { return Value{kind: KindFunction, ref: f} }
func errorValue(e *Error) Value       { return Value{kind: KindError, ref: e} }
func typeValue(t *Type) Value         { return Value{kind: KindType, ref: t} }
func moduleValue(m *Module) Value     { return Value{kind: KindModule, ref: m} }

func arrayValue(elements []Value) Value {
	return Value{kind: KindArray, ref: &Array{elements: elements}}
}

// The following methods return the data of a value, whose kind must be the
// right one.

func (v Value) asBool() bool          { return v.bits != 0 }
func (v Value) asString() string      { return v.ref.(string) }
func (v Value) asArray() *Array       { return v.ref.(*Array) }
func (v Value) asMap() *Map           { return v.ref.(*Map) }
func (v Value) asFunction() *Function { return v.ref.(*Function) }
func (v Value) asError() *Error       { return v.ref.(*Error) }
func (v Value) asType() *Type         { return v.ref.(*Type) }
func (v Value) asModule() *Module     { return v.ref.(*Module) }

// asInt returns the value of an int or byte.
func (v Value) asInt() int64 { return int64(v.bits) }

// asFloat returns the value of any number, converted to float.
func (v Value) asFloat() float64 {
	if v.kind == KindFloat {
		return math.Float64frombits(v.bits)
	}
	return float64(v.asInt())
}

func (v Value) isNil() bool { return v.kind == KindNil }

// isInteger reports whether the value is an int or a byte.
func (v Value) isInteger() bool { return v.kind == KindInt || v.kind == KindByte }

func (v Value) isNumber() bool { return v.isInteger() || v.kind == KindFloat }

// typeName returns the name of the type of the value, for error messages.
func (v Value) typeName() string {
	switch v.kind {
	case KindNil:
		return "nil"
	case KindBool:
		return "bool"
	case KindInt:
		return "int"
	case KindFloat:
		return "float"
	case KindByte:
		return "byte"
	case KindString:
		return "string"
	case KindArray:
		return "array"
	case KindMap:
		return "map"
	case KindFunction:
		return "function"
	case KindError:
		return v.asError().Type.name
	case KindType:
		return "type"
	default:
		return "module"
	}
}

package interp

import (
	"math"

	"github.com/venerons/loch/internal/token"
	"github.com/venerons/loch/internal/types"
)

// Value is a Loch value: its type, and its data in one of the other fields.
//
// Scalars are stored in bits, so that arithmetic does not allocate memory. The
// other values are stored in ref. The zero Value is nil.
type Value struct {
	typ  *types.Type // nil for the value nil
	bits uint64      // bool (0 or 1), int, float (IEEE 754 encoding), byte, enum
	ref  any         // string, *Array, *Map, *Function, *Struct, *Error, *Task, *Channel, *Iterator, *Mutex
}

// Array is the object that array values refer to.
type Array struct {
	elements []Value
}

// Function is the object that function values refer to: either a function
// written in Loch, with its code, or one implemented in Go.
type Function struct {
	name string // empty for function literals
	typ  *types.Type

	// For methods, the value on which the method is called. If isMethod is true,
	// the method is written in Loch, and the receiver is its first parameter.
	isMethod bool
	receiver Value

	// generic is set for generic functions. They can only be called after giving
	// them the type arguments, which instance contains: see instantiate.
	generic *types.Generic
	// instance contains the type arguments, if the function is generic, is a
	// method of a generic type or was created by one of them.
	instance *types.Instance

	code *code
	// captured contains the variables that the function uses among those of the
	// functions that enclose it: this makes it a closure. See
	// ast.FunctionLit.Captured.
	captured []*Value
	module   *namespace // the one that contains the function

	native nativeFunction
}

// nativeFunction is a function implemented in Go. The arguments have already
// been verified; the position is the one of the call, for the errors.
type nativeFunction func(pos token.Position, arguments []Value) []Value

// Module is a module that has been executed. Its exports are the variables of
// the module, not copies, so that who imports them sees their current values.
type Module struct {
	exports map[string]*variable
}

var nilValue = Value{}

func boolValue(b bool) Value {
	if b {
		return Value{typ: types.BoolType, bits: 1}
	}
	return Value{typ: types.BoolType}
}

func intValue(i int64) Value          { return Value{typ: types.IntType, bits: uint64(i)} }
func floatValue(f float64) Value      { return Value{typ: types.FloatType, bits: math.Float64bits(f)} }
func byteValue(b byte) Value          { return Value{typ: types.ByteType, bits: uint64(b)} }
func stringValue(s string) Value      { return Value{typ: types.StringType, ref: s} }
func functionValue(f *Function) Value { return Value{typ: f.typ, ref: f} }

func arrayValue(t *types.Type, elements []Value) Value {
	return Value{typ: t, ref: &Array{elements: elements}}
}

func mapValue(t *types.Type, m *Map) Value { return Value{typ: t, ref: m} }

func structValue(t *types.Type, fields []Value) Value {
	return Value{typ: t, ref: &Struct{fields: fields}}
}

// numberValue creates a value of an int, byte or enum type. If the number is
// too large for a byte, only its lowest 8 bits are kept.
func numberValue(t *types.Type, i int64) Value {
	if t.Kind == types.Byte {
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
func (v Value) asTask() *Task         { return v.ref.(*Task) }
func (v Value) asChannel() *Channel   { return v.ref.(*Channel) }
func (v Value) asIterator() *Iterator { return v.ref.(*Iterator) }
func (v Value) asMutex() *Mutex       { return v.ref.(*Mutex) }

// asInt returns the value of an int, byte or enum.
func (v Value) asInt() int64 { return int64(v.bits) }

// asFloat returns the value of any number, converted to float.
func (v Value) asFloat() float64 {
	if v.kind() == types.Float {
		return math.Float64frombits(v.bits)
	}
	return float64(v.asInt())
}

func (v Value) kind() types.Kind {
	if v.typ == nil {
		return types.Nil
	}
	return v.typ.Kind
}

func (v Value) isNil() bool { return v.typ == nil }

// isInteger reports whether the value is an int or a byte.
func (v Value) isInteger() bool { return v.kind() == types.Int || v.kind() == types.Byte }

func (v Value) isNumber() bool { return v.isInteger() || v.kind() == types.Float }

// typeName returns the name of the type of the value.
func (v Value) typeName() string {
	if v.isNil() {
		return "nil"
	}
	return v.typ.String()
}

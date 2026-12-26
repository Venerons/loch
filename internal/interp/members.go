package interp

import (
	"slices"

	"github.com/venerons/loch/internal/token"
	"github.com/venerons/loch/internal/types"
)

// member returns x.name (SPEC.md, "Selectors").
func (in *Interpreter) member(pos token.Position, x Value, name string) Value {
	if x.isNil() {
		throw(pos, types.NilError, "cannot access %s: the value is nil", name)
	}
	value, found := in.findMember(pos, x, name)
	// Reading an entry of an object that does not exist gives nil, which is
	// what findMember has returned.
	if !found && !x.typ.IsObject() {
		throw(pos, types.TypeError, "%s has no member %s", x.typeName(), name)
	}
	return value
}

// findMember looks for x.name: a field or method of x, one of the built-in
// members of its type, or the entry of an object.
func (in *Interpreter) findMember(pos token.Position, x Value, name string) (value Value, found bool) {
	if x.isNil() {
		return nilValue, false
	}
	if x.kind() == types.Struct {
		if index := fieldIndex(x.typ, name); index >= 0 {
			return x.asStruct().fields[index], true
		}
	}
	if method, ok := in.method(x, name); ok {
		return method, true
	}
	if name == "length" {
		if length, ok := in.callMetamethod(pos, x, "__length"); ok {
			return length, true
		}
	}
	switch x.kind() {
	case types.Struct:
		if member := x.typ.Member(name); member != nil {
			return in.findMember(pos, owner(x, member), name)
		}
	case types.String:
		return stringMember(x.asString(), name)
	case types.Array:
		return arrayMember(x, name)
	case types.Map:
		value, found = mapMember(x, name)
		if !found && x.typ.IsObject() {
			value, found = x.asMap().get(stringValue(name))
		}
		return value, found
	case types.Task:
		return in.taskMember(x, name)
	case types.Channel:
		return in.channelMember(x, name)
	case types.Iterator:
		return in.iteratorMember(x, name)
	case types.Mutex:
		return in.mutexMember(x, name)
	case types.Error:
		if name == "message" {
			message := func(token.Position, []Value) []Value {
				return []Value{stringValue(x.asError().message)}
			}
			return functionValue(&Function{name: name, typ: x.typ.Member(name).Type, native: message}), true
		}
	}
	return nilValue, false
}

// setMember executes x.name = value.
func (in *Interpreter) setMember(pos token.Position, x Value, name string, value Value) {
	switch {
	case x.isNil():
		throw(pos, types.NilError, "cannot assign to %s: the value is nil", name)
	case name == "length" && x.typ.Metamethod("__length") != nil:
		throw(pos, types.TypeError, "cannot assign to length: its value is computed by a metamethod")
	case x.kind() == types.Struct:
		setField(pos, x, name, value)
	case x.typ.BuiltinMember(name) != nil:
		throw(pos, types.TypeError, "cannot assign to the built-in member %s", name)
	case x.typ.IsObject():
		in.setIndex(pos, x, stringValue(name), value)
	default:
		throw(pos, types.TypeError, "%s has no member %s", x.typeName(), name)
	}
}

// builtinMethod creates the value of a method that x has because of its kind.
func builtinMethod(x Value, name string, native nativeFunction) (Value, bool) {
	return functionValue(&Function{name: name, typ: x.typ.BuiltinMember(name), native: native}), true
}

func stringMember(s, name string) (value Value, found bool) {
	if name == "length" {
		return intValue(int64(len(s))), true
	}
	return nilValue, false
}

func arrayMember(x Value, name string) (value Value, found bool) {
	array := x.asArray()
	switch name {
	case "length":
		return intValue(int64(len(array.elements))), true
	case "push":
		return builtinMethod(x, name, func(_ token.Position, values []Value) []Value {
			array.elements = append(array.elements, values...)
			return nil
		})
	}
	return arrayMethod(name).of(x, name)
}

func mapMember(x Value, name string) (value Value, found bool) {
	if name == "length" {
		return intValue(int64(x.asMap().length())), true
	}
	return mapMethod(name).of(x, name)
}

// collectionMethod is a method that all the arrays, or all the maps, have. It
// receives the object x and the arguments, which have already been verified and
// are at most two: those that the method does not have are nil. The result is
// ignored if the type of the method has none.
//
// Most calls execute it directly, without creating a function that remembers x,
// nor slices for the arguments and the results: see directCall. The only method
// with any number of arguments is push, which is apart: see directPush.
type collectionMethod func(pos token.Position, x, first, second Value) Value

// of returns the method as a function that remembers its object. It is not found
// if the method is nil.
func (method collectionMethod) of(x Value, name string) (value Value, found bool) {
	if method == nil {
		return nilValue, false
	}
	hasResult := len(x.typ.BuiltinMember(name).Results) > 0
	return builtinMethod(x, name, func(pos token.Position, arguments []Value) []Value {
		var both [2]Value
		copy(both[:], arguments)
		result := method(pos, x, both[0], both[1])
		if !hasResult {
			return nil
		}
		return []Value{result}
	})
}

// arrayMethod returns the method of arrays with the given name, or nil if there
// is none.
func arrayMethod(name string) collectionMethod {
	switch name {
	case "get":
		return func(_ token.Position, x, index, _ Value) Value {
			elements, i := x.asArray().elements, index.asInt()
			if i < 0 || i >= int64(len(elements)) {
				return nilValue
			}
			return elements[i]
		}
	case "pop":
		return func(pos token.Position, x, _, _ Value) Value {
			a := x.asArray()
			if len(a.elements) == 0 {
				throw(pos, types.IndexError, "pop on an empty array")
			}
			last := len(a.elements) - 1
			value := a.elements[last]
			a.elements = slices.Delete(a.elements, last, last+1)
			return value
		}
	case "insert":
		return func(pos token.Position, x, index, value Value) Value {
			a := x.asArray()
			// Inserting at the end is allowed, hence the + 1.
			i := checkIndex(pos, index, len(a.elements)+1)
			a.elements = slices.Insert(a.elements, i, value)
			return nilValue
		}
	case "remove":
		return func(pos token.Position, x, index, _ Value) Value {
			a := x.asArray()
			i := checkIndex(pos, index, len(a.elements))
			value := a.elements[i]
			a.elements = slices.Delete(a.elements, i, i+1)
			return value
		}
	case "clear":
		return func(_ token.Position, x, _, _ Value) Value {
			x.asArray().elements = nil
			return nilValue
		}
	}
	return nil
}

// mapMethod returns the method of maps with the given name, or nil if there is
// none.
func mapMethod(name string) collectionMethod {
	switch name {
	case "get":
		return func(pos token.Position, x, key, _ Value) Value {
			value, _ := x.asMap().get(checkKey(pos, key))
			return value
		}
	case "set":
		return func(pos token.Position, x, key, value Value) Value {
			x.asMap().set(checkKey(pos, key), value)
			return nilValue
		}
	case "has":
		return func(pos token.Position, x, key, _ Value) Value {
			_, found := x.asMap().get(checkKey(pos, key))
			return boolValue(found)
		}
	case "delete":
		return func(pos token.Position, x, key, _ Value) Value {
			x.asMap().delete(checkKey(pos, key))
			return nilValue
		}
	case "keys":
		return func(_ token.Position, x, _, _ Value) Value {
			m := x.asMap()
			var keys []Value
			for entry := m.first(); entry != nil; entry = m.after(entry) {
				keys = append(keys, entry.key)
			}
			return arrayValue(types.ArrayOf(x.typ.Key), keys)
		}
	case "values":
		return func(_ token.Position, x, _, _ Value) Value {
			m := x.asMap()
			var values []Value
			for entry := m.first(); entry != nil; entry = m.after(entry) {
				values = append(values, entry.value)
			}
			return arrayValue(types.ArrayOf(x.typ.Element), values)
		}
	case "clear":
		return func(_ token.Position, x, _, _ Value) Value {
			x.asMap().clear()
			return nilValue
		}
	}
	return nil
}

// checkIndex verifies that index is an integer from 0 to length - 1.
func checkIndex(pos token.Position, index Value, length int) int {
	return checkRange(pos, checkInteger(pos, index, "an index"), length)
}

// checkRange verifies that an index is from 0 to length - 1.
func checkRange(pos token.Position, i int64, length int) int {
	if i < 0 || i >= int64(length) {
		throw(pos, types.IndexError, "index %d out of range", i)
	}
	return int(i)
}

// checkInteger verifies that a value is an int or a byte, and returns it. What
// the value is used for appears in the error message.
func checkInteger(pos token.Position, v Value, what string) int64 {
	if !v.isInteger() {
		throw(pos, types.TypeError, "%s must be an int, not %s", what, v.typeName())
	}
	return v.asInt()
}

// checkKey verifies that a value can be the key of a map, and returns it.
func checkKey(pos token.Position, key Value) Value {
	switch key.kind() {
	case types.Nil, types.Array, types.Map, types.Function, types.Task, types.Channel, types.Iterator, types.Mutex:
		throw(pos, types.TypeError, "%s cannot be the key of a map", key.typeName())
	case types.Struct:
		if name := key.typ.EqualityMetamethod(); name != "" {
			throw(pos, types.TypeError, "%s cannot be the key of a map, because it declares %s", key.typeName(), name)
		}
	case types.Float:
		if f := key.asFloat(); f != f { // only NaN is different from itself
			throw(pos, types.ConversionError, "NaN cannot be the key of a map")
		}
	}
	return key
}

// getIndex returns x[key].
func (in *Interpreter) getIndex(pos token.Position, x, key Value) Value {
	switch x.kind() {
	case types.String:
		s := x.asString()
		return byteValue(s[checkIndex(pos, key, len(s))])
	case types.Array:
		elements := x.asArray().elements
		return elements[checkIndex(pos, key, len(elements))]
	case types.Map:
		key = store(pos, key, x.typ.Key, "a key of the map")
		value, _ := x.asMap().get(checkKey(pos, key))
		return value
	case types.Nil:
		throw(pos, types.NilError, "cannot index nil")
	}
	if value, ok := in.callMetamethod(pos, x, "__index", key); ok {
		return value
	}
	throw(pos, types.TypeError, "cannot index %s", x.typeName())
	return nilValue
}

// setIndex executes x[key] = value.
func (in *Interpreter) setIndex(pos token.Position, x, key, value Value) {
	switch x.kind() {
	case types.Array:
		elements := x.asArray().elements
		index := checkIndex(pos, key, len(elements))
		elements[index] = store(pos, value, x.typ.Element, "the array")
	case types.Map:
		key = checkKey(pos, store(pos, key, x.typ.Key, "a key of the map"))
		x.asMap().set(key, store(pos, value, x.typ.Element, "the map"))
	case types.Nil:
		throw(pos, types.NilError, "cannot index nil")
	case types.String:
		throw(pos, types.TypeError, "strings cannot be modified")
	default:
		if _, ok := in.callMetamethod(pos, x, "__setindex", key, value); !ok {
			throw(pos, types.TypeError, "cannot assign to an element of %s", x.typeName())
		}
	}
}

// getSlice returns x[low:high].
func getSlice(pos token.Position, x Value, low, high *Value) Value {
	length := 0
	switch x.kind() {
	case types.String:
		length = len(x.asString())
	case types.Array:
		length = len(x.asArray().elements)
	case types.Nil:
		throw(pos, types.NilError, "cannot slice nil")
	default:
		throw(pos, types.TypeError, "cannot slice %s", x.typeName())
	}

	from, to := int64(0), int64(length)
	if low != nil {
		from = checkInteger(pos, *low, "an index")
	}
	if high != nil {
		to = checkInteger(pos, *high, "an index")
	}
	if from < 0 || from > to || to > int64(length) {
		throw(pos, types.IndexError, "slice [%d:%d] out of range with length %d", from, to, length)
	}

	if x.kind() == types.String {
		return Value{typ: x.typ, ref: x.asString()[from:to]}
	}
	return arrayValue(x.typ, slices.Clone(x.asArray().elements[from:to]))
}

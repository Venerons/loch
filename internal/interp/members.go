package interp

import (
	"slices"

	"github.com/venerons/loch/internal/token"
)

// member returns x.name, where name is a built-in member of strings, arrays
// maps and errors, the key of an entry of a map used as an object, or a name
// exported by a module.
func member(pos token.Position, x Value, name string) Value {
	var result Value
	found := false
	switch x.kind {
	case KindNil:
		throw(pos, nilError, "cannot access %s: the value is nil", name)
	case KindString:
		result, found = stringMember(x.asString(), name)
	case KindArray:
		result, found = arrayMember(x.asArray(), name)
	case KindMap:
		result, found = mapMember(x.asMap(), name)
		if !found {
			// Reading an entry that does not exist gives nil.
			result, _ = x.asMap().get(stringValue(name))
			found = true
		}
	case KindError:
		if name == "message" {
			result, found = method(name, 0, func(token.Position, []Value) []Value {
				return []Value{stringValue(x.asError().Message)}
			})
		}
	case KindModule:
		result, found = x.asModule().exports[name]
		if !found {
			fail(pos, "undefined: %s is not exported by %s", name, x.asModule().path)
		}
	}
	if !found {
		throw(pos, typeError, "%s has no member %s", x.typeName(), name)
	}
	return result
}

// setMember executes x.name = value.
func setMember(pos token.Position, x Value, name string, value Value) {
	if x.isNil() {
		throw(pos, nilError, "cannot assign to %s: the value is nil", name)
	}
	if x.kind != KindMap {
		throw(pos, typeError, "cannot assign to member %s of %s", name, x.typeName())
	}
	if _, isBuiltin := mapMember(x.asMap(), name); isBuiltin {
		throw(pos, typeError, "cannot assign to the built-in member %s: use [%q] for the entry", name, name)
	}
	x.asMap().set(stringValue(name), value)
}

// method creates the value of a built-in method.
func method(name string, parameters int, native func(token.Position, []Value) []Value) (Value, bool) {
	return functionValue(&Function{name: name, parameters: parameters, native: native}), true
}

func stringMember(s, name string) (value Value, found bool) {
	if name == "length" {
		return intValue(int64(len(s))), true
	}
	return nilValue, false
}

func arrayMember(a *Array, name string) (value Value, found bool) {
	switch name {
	case "length":
		return intValue(int64(len(a.elements))), true
	case "push":
		push := func(_ token.Position, values []Value) []Value {
			a.elements = append(a.elements, values...)
			return nil
		}
		return functionValue(&Function{name: name, parameters: 1, variadic: true, native: push}), true
	case "pop":
		return method(name, 0, func(pos token.Position, _ []Value) []Value {
			if len(a.elements) == 0 {
				throw(pos, indexError, "pop on an empty array")
			}
			last := len(a.elements) - 1
			value := a.elements[last]
			a.elements = slices.Delete(a.elements, last, last+1)
			return []Value{value}
		})
	case "insert":
		return method(name, 2, func(pos token.Position, arguments []Value) []Value {
			// Inserting at the end is allowed, hence the + 1.
			i := checkIndex(pos, arguments[0], len(a.elements)+1)
			a.elements = slices.Insert(a.elements, i, arguments[1])
			return nil
		})
	case "remove":
		return method(name, 1, func(pos token.Position, arguments []Value) []Value {
			i := checkIndex(pos, arguments[0], len(a.elements))
			value := a.elements[i]
			a.elements = slices.Delete(a.elements, i, i+1)
			return []Value{value}
		})
	case "clear":
		return method(name, 0, func(token.Position, []Value) []Value {
			a.elements = nil
			return nil
		})
	}
	return nilValue, false
}

func mapMember(m *Map, name string) (value Value, found bool) {
	switch name {
	case "length":
		return intValue(int64(m.length())), true
	case "get":
		return method(name, 1, func(pos token.Position, arguments []Value) []Value {
			value, _ := m.get(checkKey(pos, arguments[0]))
			return []Value{value}
		})
	case "set":
		return method(name, 2, func(pos token.Position, arguments []Value) []Value {
			m.set(checkKey(pos, arguments[0]), arguments[1])
			return nil
		})
	case "has":
		return method(name, 1, func(pos token.Position, arguments []Value) []Value {
			_, found := m.get(checkKey(pos, arguments[0]))
			return []Value{boolValue(found)}
		})
	case "delete":
		return method(name, 1, func(pos token.Position, arguments []Value) []Value {
			m.delete(checkKey(pos, arguments[0]))
			return nil
		})
	case "keys":
		return method(name, 0, func(token.Position, []Value) []Value {
			var keys []Value
			for entry := m.first(); entry != nil; entry = m.after(entry) {
				keys = append(keys, entry.key)
			}
			return []Value{arrayValue(keys)}
		})
	case "values":
		return method(name, 0, func(token.Position, []Value) []Value {
			var values []Value
			for entry := m.first(); entry != nil; entry = m.after(entry) {
				values = append(values, entry.value)
			}
			return []Value{arrayValue(values)}
		})
	case "clear":
		return method(name, 0, func(token.Position, []Value) []Value {
			m.clear()
			return nil
		})
	}
	return nilValue, false
}

// checkIndex verifies that index is an integer from 0 to length - 1.
func checkIndex(pos token.Position, index Value, length int) int {
	i := checkInteger(pos, index, "an index")
	if i < 0 || i >= int64(length) {
		throw(pos, indexError, "index %d out of range", i)
	}
	return int(i)
}

// checkInteger verifies that a value is an int or a byte, and returns it. What
// the value is used for appears in the error message.
func checkInteger(pos token.Position, v Value, what string) int64 {
	if !v.isInteger() {
		throw(pos, typeError, "%s must be an int, not %s", what, v.typeName())
	}
	return v.asInt()
}

// checkKey verifies that a value can be the key of a map, and returns it.
func checkKey(pos token.Position, key Value) Value {
	switch key.kind {
	case KindNil, KindArray, KindMap, KindFunction, KindType, KindModule:
		throw(pos, typeError, "%s cannot be the key of a map", key.typeName())
	case KindFloat:
		if f := key.asFloat(); f != f { // only NaN is different from itself
			throw(pos, conversionError, "NaN cannot be the key of a map")
		}
	}
	return key
}

// getIndex returns x[key].
func getIndex(pos token.Position, x, key Value) Value {
	switch x.kind {
	case KindString:
		s := x.asString()
		return byteValue(s[checkIndex(pos, key, len(s))])
	case KindArray:
		elements := x.asArray().elements
		return elements[checkIndex(pos, key, len(elements))]
	case KindMap:
		value, _ := x.asMap().get(checkKey(pos, key))
		return value
	case KindNil:
		throw(pos, nilError, "cannot index nil")
	}
	throw(pos, typeError, "cannot index %s", x.typeName())
	return nilValue
}

// setIndex executes x[key] = value.
func setIndex(pos token.Position, x, key, value Value) {
	switch x.kind {
	case KindArray:
		elements := x.asArray().elements
		elements[checkIndex(pos, key, len(elements))] = value
	case KindMap:
		x.asMap().set(checkKey(pos, key), value)
	case KindNil:
		throw(pos, nilError, "cannot index nil")
	case KindString:
		throw(pos, typeError, "strings cannot be modified")
	default:
		throw(pos, typeError, "cannot index %s", x.typeName())
	}
}

// getSlice returns x[low:high].
func getSlice(pos token.Position, x Value, low, high *Value) Value {
	length := 0
	switch x.kind {
	case KindString:
		length = len(x.asString())
	case KindArray:
		length = len(x.asArray().elements)
	case KindNil:
		throw(pos, nilError, "cannot slice nil")
	default:
		throw(pos, typeError, "cannot slice %s", x.typeName())
	}

	from, to := int64(0), int64(length)
	if low != nil {
		from = checkInteger(pos, *low, "an index")
	}
	if high != nil {
		to = checkInteger(pos, *high, "an index")
	}
	if from < 0 || from > to || to > int64(length) {
		throw(pos, indexError, "slice [%d:%d] out of range with length %d", from, to, length)
	}

	if x.kind == KindString {
		return stringValue(x.asString()[from:to])
	}
	return arrayValue(slices.Clone(x.asArray().elements[from:to]))
}

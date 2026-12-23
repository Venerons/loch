package interp

import (
	"math"
	"strconv"

	"github.com/venerons/loch/internal/token"
	"github.com/venerons/loch/internal/types"
)

// convert implements the conversions T(x) (SPEC.md, "Conversions"). If it is not
// possible, whatever the reason, it throws a ConversionError.
func convert(pos token.Position, v Value, t *types.Type) Value {
	from := v.kind()
	switch {
	case t.Kind == types.Union:
		// It is the same as an assignment: even arrays and maps are not copied.
		if result, ok := conform(v, t); ok {
			return result
		}

	case hasType(v, t) && from != types.Array && from != types.Map:
		return v

	case t.Kind == types.Optional && !v.isNil():
		return convert(pos, v, t.Element)

	case v.isNumber() && t.IsNumeric():
		if f := v.asFloat(); from == types.Float && t.Kind != types.Float && !isInt64(math.Trunc(f)) {
			throw(pos, types.ConversionError, "%s is too large for %v", types.FormatFloat(f), t)
		}
		return convertNumber(v, t)

	case from == types.String && (t.Kind == types.Int || t.Kind == types.Float):
		return parseNumber(pos, v.asString(), t)

	case from == types.String && t.Kind == types.String:
		return Value{typ: t, ref: v.ref}

	case from == types.String && t.Kind == types.Array && t.Element.Kind == types.Byte:
		s := v.asString()
		elements := make([]Value, len(s))
		for i := range len(s) {
			elements[i] = numberValue(t.Element, int64(s[i]))
		}
		return arrayValue(t, elements)

	case from == types.Array && v.typ.Element.Kind == types.Byte && t.Kind == types.String:
		bytes := make([]byte, len(v.asArray().elements))
		for i, element := range v.asArray().elements {
			bytes[i] = byte(element.asInt())
		}
		return Value{typ: t, ref: string(bytes)}

	case from == types.Array && t.Kind == types.Array:
		// Always a new array, even if the type is the same.
		elements := make([]Value, len(v.asArray().elements))
		for i, element := range v.asArray().elements {
			elements[i] = convert(pos, element, t.Element)
		}
		return arrayValue(t, elements)

	case from == types.Map && t.Kind == types.Map:
		// Likewise, always a new map.
		m := newMap()
		for entry := v.asMap().first(); entry != nil; entry = v.asMap().after(entry) {
			key := checkKey(pos, convert(pos, entry.key, t.Key))
			m.set(key, convert(pos, entry.value, t.Element))
		}
		return mapValue(t, m)

	case v.isInteger() && t.Kind == types.Enum:
		for _, enumerator := range t.Enumerators {
			if enumerator.Value == v.asInt() {
				return numberValue(t, enumerator.Value)
			}
		}
		throw(pos, types.ConversionError, "%v has no enumerator with value %d", t, v.asInt())

	case from == types.String && t.Kind == types.Enum:
		for _, enumerator := range t.Enumerators {
			if enumerator.Name == v.asString() {
				return numberValue(t, enumerator.Value)
			}
		}
		throw(pos, types.ConversionError, "%v has no enumerator %q", t, v.asString())

	case from == types.Enum && t.Kind == types.Int:
		return numberValue(t, v.asInt())

	case from == types.Map && v.typ.Key.Kind == types.String && t.Kind == types.Struct:
		return objectToStruct(pos, v.asMap(), t)

	case from == types.Struct && t.IsObject():
		object := newMap()
		for i, f := range v.typ.Fields {
			object.set(stringValue(f.Name), v.asStruct().fields[i])
		}
		return mapValue(t, object)

	case !v.isNil() && types.SameStructure(v.typ, t):
		// Between a declared type and the type it is defined from.
		return Value{typ: t, bits: v.bits, ref: v.ref}
	}

	switch {
	case hasType(v, t): // an array or map converted to an interface or any
		return v
	case t.Kind == types.String && !v.isNil():
		throw(pos, types.ConversionError, "cannot convert %s to %v: use tostring", v.typeName(), t)
	}
	throw(pos, types.ConversionError, "cannot convert %s to %v", v.typeName(), t)
	return nilValue
}

// isInt64 reports whether a float without fractional part can be an int.
func isInt64(f float64) bool {
	return f >= -(1<<63) && f < 1<<63 // false also for NaN
}

// convertNumber converts a number to a numeric type. The fractional part is
// lost if the type is not float, as are the bits that do not fit in a byte.
func convertNumber(v Value, t *types.Type) Value {
	switch {
	case t.Kind == types.Float:
		return Value{typ: t, bits: math.Float64bits(v.asFloat())}
	case v.kind() == types.Float:
		return numberValue(t, int64(v.asFloat()))
	}
	return numberValue(t, v.asInt())
}

func parseNumber(pos token.Position, s string, t *types.Type) Value {
	if t.Kind == types.Int {
		if i, err := strconv.ParseInt(s, 10, 64); err == nil {
			return numberValue(t, i)
		}
	} else if f, err := strconv.ParseFloat(s, 64); err == nil {
		return Value{typ: t, bits: math.Float64bits(f)}
	}
	throw(pos, types.ConversionError, "cannot convert %q to %v", s, t)
	return nilValue
}

// objectToStruct creates a struct from the entries of an object, converting
// each of them to the type of the field with the same name. The entries of the
// fields that can be nil may be missing.
func objectToStruct(pos token.Position, object *Map, t *types.Type) Value {
	fields := make([]Value, len(t.Fields))
	for i, f := range t.Fields {
		entry, found := object.get(stringValue(f.Name))
		if !found {
			if !hasType(nilValue, f.Type) {
				throw(pos, types.ConversionError, "cannot convert the object to %v: there is no entry %s", t, f.Name)
			}
			continue
		}
		fields[i] = convertEntry(pos, entry, t, f)
	}
	return structValue(t, fields)
}

// convertEntry converts the entry of an object to the type of a field. Any
// error becomes a ConversionError that also mentions the field.
func convertEntry(pos token.Position, entry Value, t *types.Type, f types.Field) Value {
	defer func() {
		if r := recover(); r != nil {
			exception, ok := r.(*Exception)
			if !ok {
				panic(r)
			}
			message := exception.value.asError().message
			throw(pos, types.ConversionError, "field %s of %v: %s", f.Name, t, message)
		}
	}()
	return convert(pos, entry, f.Type)
}

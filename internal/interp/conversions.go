package interp

import (
	"math"
	"strconv"
	"strings"

	"github.com/venerons/loch/internal/token"
	"github.com/venerons/loch/internal/types"
)

// conversion is a conversion T(x) in progress (SPEC.md, "Conversions").
type conversion struct {
	pos token.Position
	// path leads from x to the element, entry or field that is being converted. If
	// the conversion fails, it tells where.
	path []step
}

// step is an element of a path: the key of an array or map or, if field is not
// empty, the name of a field.
type step struct {
	key   Value
	field string
}

// convert converts a value to a type. If it is not possible, whatever the reason,
// it throws a ConversionError.
func convert(pos token.Position, v Value, t *types.Type) Value {
	c := &conversion{pos: pos}
	defer c.locate()
	return c.convert(v, t)
}

// locate is deferred by convert. If a part of the value could not be converted, it
// adds its path to the message, as in "[41].labels[1]: cannot convert ...".
func (c *conversion) locate() {
	if len(c.path) == 0 {
		return
	}
	r := recover()
	exception, ok := r.(*Exception)
	if !ok {
		panic(r)
	}
	throw(c.pos, types.ConversionError, "%s: %s", formatPath(c.path), exception.value.asError().message)
}

func formatPath(path []step) string {
	var text strings.Builder
	for i, s := range path {
		switch {
		case s.field != "" && i == 0:
			text.WriteString(s.field)
		case s.field != "":
			text.WriteString("." + s.field)
		case s.key.kind() == types.String:
			text.WriteString("[" + strconv.Quote(s.key.asString()) + "]")
		case s.key.kind() == types.Enum:
			text.WriteString("[" + enumeratorName(s.key) + "]")
		case s.key.isInteger():
			text.WriteString("[" + strconv.FormatInt(s.key.asInt(), 10) + "]")
		default:
			text.WriteString("[a key of type " + s.key.typeName() + "]")
		}
	}
	return text.String()
}

// part converts a part of the value, to which a step leads.
func (c *conversion) part(s step, v Value, t *types.Type) Value {
	if len(c.path) == maxDepth { // probably because an object contains itself
		c.path = nil // it would be too long for the message
		throw(c.pos, types.ConversionError, "too many nested arrays, maps and objects")
	}
	c.path = append(c.path, s)
	result := c.convert(v, t)
	c.path = c.path[:len(c.path)-1] // not executed after an exception: see locate
	return result
}

func (c *conversion) convert(v Value, t *types.Type) Value {
	pos, from := c.pos, v.kind()
	switch {
	case t.Kind == types.Union:
		// It is the same as an assignment: even arrays and maps are not copied.
		if result, ok := conform(v, t); ok {
			return result
		}

	case hasType(v, t) && from != types.Array && from != types.Map:
		return v

	case t.Kind == types.Optional && !v.isNil():
		return c.convert(v, t.Element)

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
			elements[i] = c.part(step{key: intValue(int64(i))}, element, t.Element)
		}
		return arrayValue(t, elements)

	case from == types.Map && t.Kind == types.Map:
		// Likewise, always a new map.
		m := newMap()
		for entry := v.asMap().first(); entry != nil; entry = v.asMap().after(entry) {
			s := step{key: entry.key}
			key := c.part(s, entry.key, t.Key)
			m.set(checkKey(pos, key), c.part(s, entry.value, t.Element))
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
		return c.objectToStruct(v.asMap(), t)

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
func (c *conversion) objectToStruct(object *Map, t *types.Type) Value {
	fields := make([]Value, len(t.Fields))
	for i, f := range t.Fields {
		entry, found := object.get(stringValue(f.Name))
		if !found {
			if !hasType(nilValue, f.Type) {
				throw(c.pos, types.ConversionError, "cannot convert the object to %v: there is no entry %s", t, f.Name)
			}
			continue
		}
		fields[i] = c.part(step{field: f.Name}, entry, f.Type)
	}
	return structValue(t, fields)
}

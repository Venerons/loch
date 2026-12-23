package interp

import (
	"fmt"
	"math"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/venerons/loch/internal/token"
	"github.com/venerons/loch/internal/types"
)

// formatter converts values to text.
type formatter struct {
	strings.Builder
	in  *Interpreter
	pos token.Position // where the text is required, for the metamethods
	// open contains the arrays, maps and structs being written. If one of them is found
	// again inside itself, it is written as "..." to avoid an infinite loop.
	open map[any]bool
}

// toString returns the representation of a value used by print and by string
// interpolation. Strings are written as they are, but those inside arrays and
// maps are in literal syntax, with quotes.
func (in *Interpreter) toString(pos token.Position, v Value) string {
	if v.kind() == types.String && in.metamethod(v, "__tostring") == nil {
		return v.asString()
	}
	return in.toLiteral(pos, v)
}

// toLiteral is like toString, but also writes strings in literal syntax.
func (in *Interpreter) toLiteral(pos token.Position, v Value) string {
	f := &formatter{in: in, pos: pos, open: make(map[any]bool)}
	f.value(v)
	return f.String()
}

func (f *formatter) value(v Value) {
	if text, ok := f.in.callMetamethod(f.pos, v, "__tostring"); ok {
		f.WriteString(text.asString())
		return
	}
	switch v.kind() {
	case types.Nil:
		f.WriteString("nil")
	case types.Bool:
		f.WriteString(strconv.FormatBool(v.asBool()))
	case types.Int, types.Byte:
		f.WriteString(strconv.FormatInt(v.asInt(), 10))
	case types.Float:
		f.WriteString(formatFloat(v.asFloat()))
	case types.String:
		f.quoted(v.asString())
	case types.Array:
		f.nested(v, "[", "]", func() {
			for i, element := range v.asArray().elements {
				if i > 0 {
					f.WriteString(", ")
				}
				f.value(element)
			}
		})
	case types.Map:
		f.nested(v, "{", "}", func() {
			m := v.asMap()
			for entry := m.first(); entry != nil; entry = m.after(entry) {
				if entry != m.first() {
					f.WriteString(", ")
				}
				f.key(entry.key)
				f.WriteString(": ")
				f.value(entry.value)
			}
		})
	case types.Function:
		f.WriteString("fn")
		if name := v.asFunction().name; name != "" {
			f.WriteString(" " + name)
		}
	case types.Task:
		f.WriteString("task")
	case types.Channel:
		f.WriteString("channel")
	case types.Iterator:
		f.WriteString("iter")
	case types.Mutex:
		f.WriteString("mutex")
	case types.Struct:
		f.WriteString(v.typ.Name)
		f.nested(v, "{", "}", func() {
			for i, field := range v.typ.Fields {
				if i > 0 {
					f.WriteString(", ")
				}
				f.WriteString(field.Name + ": ")
				f.value(v.asStruct().fields[i])
			}
		})
	case types.Enum:
		f.WriteString(enumeratorName(v))
	case types.Error:
		f.WriteString(v.typ.Name + ": " + v.asError().message)
	}
}

func enumeratorName(v Value) string {
	for _, enumerator := range v.typ.Enumerators {
		if enumerator.Value == v.asInt() {
			return enumerator.Name
		}
	}
	return ""
}

func (f *formatter) nested(v Value, opening, closing string, content func()) {
	f.WriteString(opening)
	if f.open[v.ref] {
		f.WriteString("...")
	} else {
		f.open[v.ref] = true
		content()
		delete(f.open, v.ref)
	}
	f.WriteString(closing)
}

// key writes the key of a map entry, without quotes if it looks like a name.
func (f *formatter) key(key Value) {
	if key.kind() == types.String && isName(key.asString()) && f.in.metamethod(key, "__tostring") == nil {
		f.WriteString(key.asString())
	} else {
		f.value(key)
	}
}

// isName reports whether a string is an identifier or a keyword.
func isName(s string) bool {
	for i, r := range s {
		if r != '_' && !unicode.IsLetter(r) && (i == 0 || !unicode.IsDigit(r)) {
			return false
		}
	}
	return s != ""
}

// formatFloat uses the smallest number of digits that identify the value, and
// the exponent only for very large and very small numbers.
func formatFloat(x float64) string {
	switch {
	case math.IsNaN(x):
		return "nan"
	case math.IsInf(x, 1):
		return "inf"
	case math.IsInf(x, -1):
		return "-inf"
	}
	return strconv.FormatFloat(x, 'g', -1, 64)
}

// quoted writes a string as a literal.
func (f *formatter) quoted(s string) {
	f.WriteByte('"')
	for i := 0; i < len(s); {
		r, size := utf8.DecodeRuneInString(s[i:])
		switch {
		case r == '"', r == '\\', r == '$' && strings.HasPrefix(s[i:], "${"):
			f.WriteByte('\\')
			f.WriteRune(r)
		case r == '\n':
			f.WriteString(`\n`)
		case r == '\t':
			f.WriteString(`\t`)
		case r == '\r':
			f.WriteString(`\r`)
		case r < ' ', r == utf8.RuneError && size == 1:
			fmt.Fprintf(f, `\x%02x`, s[i])
		default:
			f.WriteRune(r)
		}
		i += size
	}
	f.WriteByte('"')
}

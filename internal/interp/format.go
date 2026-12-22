package interp

import (
	"fmt"
	"math"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/venerons/loch/internal/token"
)

// formatter converts values to text.
type formatter struct {
	strings.Builder
	// open contains the arrays, maps and structs being written. If one of them is found
	// again inside itself, it is written as "..." to avoid an infinite loop.
	open map[any]bool
}

// toString returns the representation of a value used by print and by string
// interpolation. Strings are written as they are, but those inside arrays and
// maps are in literal syntax, with quotes.
func toString(v Value) string {
	if v.kind() == KindString {
		return v.asString()
	}
	return toLiteral(v)
}

// toLiteral is like toString, but also writes strings in literal syntax.
func toLiteral(v Value) string {
	f := &formatter{open: make(map[any]bool)}
	f.value(v)
	return f.String()
}

func (f *formatter) value(v Value) {
	switch v.kind() {
	case KindNil:
		f.WriteString("nil")
	case KindBool:
		f.WriteString(strconv.FormatBool(v.asBool()))
	case KindInt, KindByte:
		f.WriteString(strconv.FormatInt(v.asInt(), 10))
	case KindFloat:
		f.WriteString(formatFloat(v.asFloat()))
	case KindString:
		f.quoted(v.asString())
	case KindArray:
		f.nested(v, "[", "]", func() {
			for i, element := range v.asArray().elements {
				if i > 0 {
					f.WriteString(", ")
				}
				f.value(element)
			}
		})
	case KindMap:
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
	case KindFunction:
		f.WriteString("fn")
		if name := v.asFunction().name; name != "" {
			f.WriteString(" " + name)
		}
	case KindStruct:
		f.WriteString(v.typ.name)
		f.nested(v, "{", "}", func() {
			for i, field := range v.typ.fields {
				if i > 0 {
					f.WriteString(", ")
				}
				f.WriteString(field.name + ": ")
				f.value(v.asStruct().fields[i])
			}
		})
	case KindEnum:
		for _, member := range v.typ.members {
			if member.Value == v.asInt() {
				f.WriteString(member.Name)
			}
		}
	case KindError:
		f.WriteString(v.typ.name + ": " + v.asError().message)
	case KindType:
		f.WriteString(v.asType().String())
	case KindModule:
		f.WriteString("module " + v.asModule().path)
	}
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
	if key.kind() == KindString && isIdentifier(key.asString()) {
		f.WriteString(key.asString())
	} else {
		f.value(key)
	}
}

func isIdentifier(s string) bool {
	for i, r := range s {
		if r != '_' && !unicode.IsLetter(r) && (i == 0 || !unicode.IsDigit(r)) {
			return false
		}
	}
	_, isKeyword := token.Keywords[s]
	return s != "" && !isKeyword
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

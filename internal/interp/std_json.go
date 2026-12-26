package interp

import (
	"fmt"
	"math"
	"strconv"
	"strings"
	"unicode/utf16"
	"unicode/utf8"

	"github.com/venerons/loch/internal/token"
	"github.com/venerons/loch/internal/types"
)

// maxDepth is the maximum number of arrays and objects inside each other, for the
// functions of std/json and for the conversions.
// As with maxCallDepth, without a limit some texts would exhaust the memory of
// the interpreter.
const maxDepth = 10_000

// jsonFunctions returns the functions of std/json. They are declared, and
// described, in the file json.loch of the package stdlib.
func (in *Interpreter) jsonFunctions() map[string]nativeFunction {
	encode := func(pretty bool) nativeFunction {
		return func(pos token.Position, arguments []Value) []Value {
			e := &jsonEncoder{pos: pos, pretty: pretty, open: make(map[any]bool)}
			e.value(arguments[0])
			return []Value{stringValue(e.String())}
		}
	}
	return map[string]nativeFunction{
		"decode": func(pos token.Position, arguments []Value) []Value {
			// Some programs begin the files with this character, called "byte
			// order mark", which is not part of the text.
			text := strings.TrimPrefix(arguments[0].asString(), "\uFEFF")
			d := &jsonDecoder{pos: pos, text: text}
			value := d.value()
			if d.skipSpace(); d.offset < len(d.text) {
				d.expected("the end of the text")
			}
			return []Value{value}
		},
		"encode":        encode(false),
		"encode_pretty": encode(true),
	}
}

// jsonDecoder converts a text in the format JSON to values. The grammar is so
// simple that there is no need of a separate lexer: the first character tells
// what comes next.
type jsonDecoder struct {
	pos    token.Position // of the call, for the exceptions
	text   string
	offset int // of the next character to read
	depth  int
}

// fail throws an exception for a mistake at the given offset.
func (d *jsonDecoder) fail(offset int, format string, arguments ...any) {
	before := d.text[:offset]
	line := strings.Count(before, "\n") + 1
	column := utf8.RuneCountInString(before[strings.LastIndex(before, "\n")+1:]) + 1
	throw(d.pos, types.ParseError, "line %d, column %d: %s", line, column, fmt.Sprintf(format, arguments...))
}

// expected throws an exception because the next character is not what it should
// be. If it is a letter, the message contains the whole word.
func (d *jsonDecoder) expected(what string) {
	found := "the end of the text"
	if rest := d.text[d.offset:]; rest != "" {
		if found = d.word(); found == "" {
			found = firstCharacter(rest)
		}
	}
	d.fail(d.offset, "expected %s, found %s", what, found)
}

// peek returns the next character, or 0 at the end of the text. All the
// characters that have a meaning in JSON are a single byte.
func (d *jsonDecoder) peek() byte {
	if d.offset == len(d.text) {
		return 0
	}
	return d.text[d.offset]
}

// accept reads the next character if it is the given one.
func (d *jsonDecoder) accept(c byte) bool {
	if d.offset < len(d.text) && d.text[d.offset] == c {
		d.offset++
		return true
	}
	return false
}

func (d *jsonDecoder) skipSpace() {
	for d.accept(' ') || d.accept('\n') || d.accept('\r') || d.accept('\t') {
	}
}

func (d *jsonDecoder) value() Value {
	d.skipSpace()
	switch c := d.peek(); {
	case c == '{':
		return d.object()
	case c == '[':
		return d.array()
	case c == '"':
		return stringValue(d.str())
	case c == '-' || c >= '0' && c <= '9':
		return d.number()
	}
	switch word := d.word(); word {
	case "null", "true", "false":
		d.offset += len(word)
		if word == "null" {
			return nilValue
		}
		return boolValue(word == "true")
	}
	d.expected("a value")
	return nilValue
}

// word returns the letters that begin at the current offset, without reading
// them.
func (d *jsonDecoder) word() string {
	end := d.offset
	for end < len(d.text) && (d.text[end] >= 'a' && d.text[end] <= 'z' || d.text[end] >= 'A' && d.text[end] <= 'Z') {
		end++
	}
	return d.text[d.offset:end]
}

// list reads the content of an array or of an object, from the opening bracket
// to the closing one: a list of items separated by commas.
func (d *jsonDecoder) list(closing byte, item func()) {
	if d.depth++; d.depth > maxDepth {
		d.fail(d.offset, "too many nested arrays and objects")
	}
	d.offset++
	d.skipSpace()
	if !d.accept(closing) {
		for {
			item()
			d.skipSpace()
			if d.accept(closing) {
				break
			}
			if !d.accept(',') {
				d.expected(", or " + string(closing))
			}
		}
	}
	d.depth--
}

func (d *jsonDecoder) array() Value {
	var elements []Value
	d.list(']', func() { elements = append(elements, d.value()) })
	return arrayValue(types.ArrayOf(types.AnyType), elements)
}

func (d *jsonDecoder) object() Value {
	object := newMap()
	d.list('}', func() {
		if d.skipSpace(); d.peek() != '"' {
			d.expected("a string")
		}
		key := d.str()
		if d.skipSpace(); !d.accept(':') {
			d.expected(":")
		}
		object.set(stringValue(key), d.value())
	})
	return mapValue(types.ObjectType, object)
}

func (d *jsonDecoder) number() Value {
	start := d.offset
	digits := func() {
		if c := d.peek(); c < '0' || c > '9' {
			d.expected("a digit")
		}
		for d.peek() >= '0' && d.peek() <= '9' {
			d.offset++
		}
	}

	d.accept('-')
	if d.accept('0') {
		if c := d.peek(); c >= '0' && c <= '9' {
			d.fail(start, "a number cannot begin with 0")
		}
	} else {
		digits()
	}
	isInteger := true
	if d.accept('.') {
		isInteger = false
		digits()
	}
	if d.accept('e') || d.accept('E') {
		isInteger = false
		if !d.accept('+') {
			d.accept('-')
		}
		digits()
	}

	text := d.text[start:d.offset]
	if isInteger {
		if i, err := strconv.ParseInt(text, 10, 64); err == nil {
			return intValue(i)
		}
	}
	f, err := strconv.ParseFloat(text, 64)
	if err != nil {
		d.fail(start, "the number is too large")
	}
	return floatValue(f)
}

// str reads a string.
func (d *jsonDecoder) str() string {
	opening := d.offset
	d.offset++
	var s strings.Builder
	for {
		// The characters that have no special meaning are copied all together.
		start := d.offset
		for d.offset < len(d.text) && d.text[d.offset] >= ' ' && d.text[d.offset] != '"' && d.text[d.offset] != '\\' {
			d.offset++
		}
		part := d.text[start:d.offset]
		if !utf8.ValidString(part) {
			d.fail(opening, "the string contains bytes that are not valid UTF-8")
		}
		s.WriteString(part)

		switch {
		case d.offset == len(d.text):
			d.fail(opening, "the string is not terminated")
		case d.accept('"'):
			return s.String()
		case d.accept('\\'):
			s.WriteRune(d.escape())
		default:
			d.fail(d.offset, "a string cannot contain the control character %q: use an escape sequence", d.peek())
		}
	}
}

// escapes contains the escape sequences of one letter.
var escapes = map[byte]rune{
	'"': '"', '\\': '\\', '/': '/', 'b': '\b', 'f': '\f', 'n': '\n', 'r': '\r', 't': '\t',
}

// escape reads the part of an escape sequence that follows the backslash.
func (d *jsonDecoder) escape() rune {
	if char, ok := escapes[d.peek()]; ok {
		d.offset++
		return char
	}
	if !d.accept('u') {
		d.fail(d.offset-1, "unknown escape sequence")
	}
	char := d.hexadecimal()
	// The characters that need more than 16 bits are written as two sequences,
	// called a surrogate pair. Half a pair is not a character.
	if utf16.IsSurrogate(char) {
		if !strings.HasPrefix(d.text[d.offset:], `\u`) {
			return utf8.RuneError
		}
		second := d.offset
		d.offset += 2
		if pair := utf16.DecodeRune(char, d.hexadecimal()); pair != utf8.RuneError {
			return pair
		}
		d.offset = second // it is another character
		return utf8.RuneError
	}
	return char
}

// hexadecimal reads the four digits of a sequence such as \u00e8.
func (d *jsonDecoder) hexadecimal() rune {
	end := min(d.offset+4, len(d.text))
	code, err := strconv.ParseUint(d.text[d.offset:end], 16, 16)
	if err != nil || end-d.offset < 4 {
		d.fail(d.offset-2, `\u must be followed by four hexadecimal digits`)
	}
	d.offset = end
	return rune(code)
}

// jsonEncoder converts values to a text in the format JSON.
type jsonEncoder struct {
	strings.Builder
	pos    token.Position // of the call, for the exceptions
	pretty bool
	open   map[any]bool // the arrays, maps and structs being written
}

func (e *jsonEncoder) fail(format string, arguments ...any) {
	throw(e.pos, types.ArgumentError, "cannot encode "+format, arguments...)
}

func (e *jsonEncoder) value(v Value) {
	switch v.kind() {
	case types.Nil:
		e.WriteString("null")
	case types.Bool:
		e.WriteString(strconv.FormatBool(v.asBool()))
	case types.Int, types.Byte:
		e.WriteString(strconv.FormatInt(v.asInt(), 10))
	case types.Float:
		f := v.asFloat()
		if math.IsNaN(f) || math.IsInf(f, 0) {
			e.fail("%s: JSON only has finite numbers", types.FormatFloat(f))
		}
		text := types.FormatFloat(f)
		if !strings.ContainsAny(text, ".e") {
			text += ".0" // otherwise it would be decoded as an int
		}
		e.WriteString(text)
	case types.String:
		e.str(v.asString())
	case types.Enum:
		e.str(enumeratorName(v))
	case types.Array:
		elements := v.asArray().values()
		e.list(v, '[', ']', len(elements), func(i int) { e.value(elements[i]) })
	case types.Map:
		m := v.asMap()
		entry := m.first()
		e.list(v, '{', '}', m.length(), func(int) {
			e.entry(e.key(entry.key), entry.value)
			entry = m.after(entry)
		})
	case types.Struct:
		e.list(v, '{', '}', len(v.typ.Fields), func(i int) {
			e.entry(v.typ.Fields[i].Name, v.asStruct().fields[i])
		})
	default:
		e.fail("a value of type %s", v.typeName())
	}
}

// list writes an array or an object with the given number of items. The function
// item writes each of them, given its index.
func (e *jsonEncoder) list(v Value, opening, closing byte, length int, item func(i int)) {
	switch {
	case e.open[v.ref]:
		e.fail("a value that contains itself")
	case len(e.open) == maxDepth:
		e.fail("the value: too many nested arrays and objects")
	}
	e.open[v.ref] = true
	e.WriteByte(opening)
	for i := range length {
		if i > 0 {
			e.WriteByte(',')
		}
		e.newLine()
		item(i)
	}
	delete(e.open, v.ref)
	if length > 0 {
		e.newLine()
	}
	e.WriteByte(closing)
}

// newLine begins a line, if each item has its own.
func (e *jsonEncoder) newLine() {
	if e.pretty {
		e.WriteString("\n" + strings.Repeat("  ", len(e.open)))
	}
}

func (e *jsonEncoder) entry(key string, value Value) {
	e.str(key)
	e.WriteByte(':')
	if e.pretty {
		e.WriteByte(' ')
	}
	e.value(value)
}

// key returns the text that represents the key of a map.
func (e *jsonEncoder) key(key Value) string {
	switch key.kind() {
	case types.String:
		return key.asString()
	case types.Int, types.Byte:
		return strconv.FormatInt(key.asInt(), 10)
	case types.Enum:
		return enumeratorName(key)
	}
	e.fail("a map with a key of type %s", key.typeName())
	return ""
}

func (e *jsonEncoder) str(s string) {
	if !utf8.ValidString(s) {
		e.fail("a string that is not valid UTF-8")
	}
	e.WriteByte('"')
	for _, char := range s {
		switch char {
		case '"', '\\':
			e.WriteByte('\\')
			e.WriteRune(char)
		case '\n':
			e.WriteString(`\n`)
		case '\r':
			e.WriteString(`\r`)
		case '\t':
			e.WriteString(`\t`)
		default:
			if char < ' ' {
				fmt.Fprintf(e, `\u%04x`, char)
			} else {
				e.WriteRune(char)
			}
		}
	}
	e.WriteByte('"')
}

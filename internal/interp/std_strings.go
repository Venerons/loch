package interp

import (
	"slices"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/venerons/loch/internal/token"
	"github.com/venerons/loch/internal/types"
)

// maxStringLength limits the strings created by functions such as repeat. A
// request for a longer one is almost certainly a mistake, and without this limit
// it would exhaust the memory, which cannot be reported as an exception.
const maxStringLength = 1 << 30

// stringFunctions returns the functions of std/strings that have more than one
// result. The others are in fixedStringFunctions. They are all declared, and
// described, in the file strings.loch of the package stdlib.
func (in *Interpreter) stringFunctions() map[string]nativeFunction {
	return map[string]nativeFunction{
		"cut": func(pos token.Position, arguments []Value) []Value {
			separator := arguments[1].asString()
			requireText(pos, "the separator", separator)
			before, after, found := strings.Cut(arguments[0].asString(), separator)
			if !found {
				return []Value{stringValue(before), nilValue}
			}
			return []Value{stringValue(before), stringValue(after)}
		},
	}
}

func (in *Interpreter) fixedStringFunctions() map[string]fixedFunction {
	return map[string]fixedFunction{
		"contains":      stringTest(strings.Contains),
		"starts_with":   stringTest(strings.HasPrefix),
		"ends_with":     stringTest(strings.HasSuffix),
		"index_of":      stringSearch(strings.Index),
		"last_index_of": stringSearch(strings.LastIndex),

		"upper":         stringFunction(strings.ToUpper),
		"lower":         stringFunction(strings.ToLower),
		"trim":          stringFunction(strings.TrimSpace),
		"trim_start":    stringFunction(func(s string) string { return strings.TrimLeftFunc(s, unicode.IsSpace) }),
		"trim_end":      stringFunction(func(s string) string { return strings.TrimRightFunc(s, unicode.IsSpace) }),
		"remove_prefix": stringFunction2(strings.TrimPrefix),
		"remove_suffix": stringFunction2(strings.TrimSuffix),
		"replace": func(pos token.Position, text, part, other Value) Value {
			s, old, new := text.asString(), part.asString(), other.asString()
			requireText(pos, "the string to replace", old)
			checkLength(pos, strings.Count(s, old), len(new))
			return stringValue(strings.ReplaceAll(s, old, new))
		},
		"repeat": func(pos token.Position, text, count, _ Value) Value {
			s, times := text.asString(), count.asInt()
			if times < 0 {
				throw(pos, types.ArgumentError, "cannot repeat a string %d times", times)
			}
			checkLength(pos, int(times), len(s))
			return stringValue(strings.Repeat(s, int(times)))
		},
		"pad_start": func(pos token.Position, s, width, fill Value) Value {
			return stringValue(padding(pos, s.asString(), width.asInt(), fill.asString()) + s.asString())
		},
		"pad_end": func(pos token.Position, s, width, fill Value) Value {
			return stringValue(s.asString() + padding(pos, s.asString(), width.asInt(), fill.asString()))
		},

		"split": func(pos token.Position, s, separator, _ Value) Value {
			requireText(pos, "the separator", separator.asString())
			return stringArray(strings.Split(s.asString(), separator.asString()))
		},
		"lines": func(_ token.Position, s, _, _ Value) Value {
			var lines []string
			for line := range strings.Lines(s.asString()) {
				lines = append(lines, withoutLineEnd(line))
			}
			return stringArray(lines)
		},
		"words": func(_ token.Position, s, _, _ Value) Value {
			return stringArray(strings.Fields(s.asString()))
		},
		"chars": func(_ token.Position, text, _, _ Value) Value {
			var chars []string
			for s := text.asString(); len(s) > 0; {
				char := firstCharacter(s)
				chars = append(chars, char)
				s = s[len(char):]
			}
			return stringArray(chars)
		},
		"join": func(pos token.Position, array, separator, _ Value) Value {
			// A metamethod __tostring could modify the array in the meantime.
			items := slices.Clone(array.asArray().values())
			texts := make([]string, len(items))
			for i, item := range items {
				texts[i] = in.toString(pos, item)
			}
			return stringValue(strings.Join(texts, separator.asString()))
		},

		"is_letter": everyCharacter(unicode.IsLetter),
		"is_digit":  everyCharacter(func(r rune) bool { return r >= '0' && r <= '9' }),
		"is_space":  everyCharacter(unicode.IsSpace),
		"code_of": func(pos token.Position, char, _, _ Value) Value {
			s := char.asString()
			r, size := utf8.DecodeRuneInString(s)
			if size != len(s) || r == utf8.RuneError && size <= 1 { // also if s is empty
				throw(pos, types.ArgumentError, "expected one character, not %s", in.toLiteral(pos, char))
			}
			return intValue(int64(r))
		},
		"from_code": func(pos token.Position, number, _, _ Value) Value {
			code := number.asInt()
			if code < 0 || code > unicode.MaxRune || !utf8.ValidRune(rune(code)) {
				throw(pos, types.ArgumentError, "%d is not a Unicode code point", code)
			}
			return stringValue(string(rune(code)))
		},
	}
}

// requireText throws an exception if an argument is an empty string.
func requireText(pos token.Position, what, s string) {
	if s == "" {
		throw(pos, types.ArgumentError, "%s is empty", what)
	}
}

// checkLength throws an exception if a text repeated the given number of times
// is too long. The numbers are compared without multiplying them, because the
// result could be too large even for an int.
func checkLength(pos token.Position, times, length int) {
	if length > 0 && times > maxStringLength/length {
		throw(pos, types.ArgumentError, "the resulting string would be too long")
	}
}

// padding returns what pad_start and pad_end add to a string to reach a width, by
// repeating the text called fill.
func padding(pos token.Position, s string, columns int64, fill string) string {
	requireText(pos, "the string to add", fill)
	width, length := int(columns), utf8.RuneCountInString(s)
	if width <= length {
		return ""
	}
	missing, count := width-length, utf8.RuneCountInString(fill)
	checkLength(pos, missing/count+1, len(fill))
	end := 0 // of the incomplete repetition
	for range missing % count {
		end += len(firstCharacter(fill[end:]))
	}
	return strings.Repeat(fill, missing/count) + fill[:end]
}

// withoutLineEnd removes the characters that end a line. The last line of a text
// may have none.
func withoutLineEnd(line string) string {
	if text, ended := strings.CutSuffix(line, "\n"); ended {
		return strings.TrimSuffix(text, "\r")
	}
	return line
}

func stringArray(list []string) Value {
	elements := make([]Value, len(list))
	for i, s := range list {
		elements[i] = stringValue(s)
	}
	return arrayValue(types.ArrayOf(types.StringType), elements)
}

// The functions that follow make simple functions on strings available to Loch.

func stringFunction(f func(string) string) fixedFunction {
	return func(_ token.Position, s, _, _ Value) Value {
		return stringValue(f(s.asString()))
	}
}

func stringFunction2(f func(s, other string) string) fixedFunction {
	return func(_ token.Position, s, other, _ Value) Value {
		return stringValue(f(s.asString(), other.asString()))
	}
}

func stringTest(f func(s, part string) bool) fixedFunction {
	return func(_ token.Position, s, part, _ Value) Value {
		return boolValue(f(s.asString(), part.asString()))
	}
}

// stringSearch is for functions that return an index, or a negative number if
// they find nothing.
func stringSearch(f func(s, part string) int) fixedFunction {
	return func(_ token.Position, s, part, _ Value) Value {
		index := f(s.asString(), part.asString())
		if index < 0 {
			return nilValue
		}
		return intValue(int64(index))
	}
}

func everyCharacter(f func(rune) bool) fixedFunction {
	return func(_ token.Position, text, _, _ Value) Value {
		s := text.asString()
		accepted := s != "" && !strings.ContainsFunc(s, func(r rune) bool { return !f(r) })
		return boolValue(accepted)
	}
}

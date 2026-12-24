package format

import (
	"github.com/venerons/loch/internal/lexer"
	"github.com/venerons/loch/internal/parser"
	"github.com/venerons/loch/internal/token"
)

// spaceBefore reports whether there is a space between the previous item and the
// current one, which are on the same line.
func (f *formatter) spaceBefore(current item) bool {
	return f.wantsSpace(current) || wouldMerge(f.previous, current)
}

// wantsSpace applies the rules of the canonical format. There is a space between
// two tokens unless one of the rules says otherwise.
func (f *formatter) wantsSpace(current item) bool {
	previous, b := f.previous, f.bracket()

	// Next to the brackets: (a), [a], {a: 1}, but { a } for all the other braces.
	isPadded := b.opening == token.LeftBrace && b.kind != literal
	switch {
	case previous.Kind == token.LeftParen, previous.Kind == token.LeftBracket,
		current.Kind == token.RightParen, current.Kind == token.RightBracket:
		return false
	case previous.Kind == token.LeftBrace, current.Kind == token.RightBrace:
		return isPadded
	case previous.Kind == token.StringHead, previous.Kind == token.StringMiddle,
		current.Kind == token.StringMiddle, current.Kind == token.StringTail:
		return false
	}

	if current.role == parser.Annotation {
		return true // x []int, x ?T, fn f() (int, string)
	}

	switch current.Kind {
	case token.Comma, token.Colon, token.Increment, token.Decrement, token.Range, token.RangeHalfOpen, token.OptionalDot:
		return false
	case token.Semicolon: // for ; ; { ... }
		return previous.Kind == token.Semicolon || previous.Kind == token.For
	case token.Dot:
		return !endsOperand(previous.Kind) // a.b, but import . "./file"
	case token.LeftParen:
		if previous.Kind == token.Fn {
			return previous.role == parser.Function // "fn (x) { ... }", but the type is "fn(int)"
		}
		if endsOperand(previous.Kind) {
			return false // f(x)
		}
	case token.LeftBracket:
		if previous.Kind == token.Map || endsOperand(previous.Kind) {
			return false // map[K]V, a[0]
		}
	case token.LeftBrace:
		if current.role == parser.Literal && endsOperand(previous.Kind) {
			return false // Point{x: 1}
		}
	case token.Ellipsis:
		// "names ...string", but "names..." in calls and without a type.
		next := f.next().Kind
		return !endsOperand(previous.Kind) || next != token.RightParen && next != token.Comma
	}

	switch previous.Kind {
	case token.Dot:
		return current.Kind == token.String // import . "./file"
	case token.Range, token.RangeHalfOpen, token.Ellipsis, token.Question, token.OptionalDot, token.Not:
		return false
	case token.Plus, token.Minus, token.Caret:
		return !f.previousIsUnary
	case token.Colon:
		return b.opening != token.LeftBracket // a[1:2]
	case token.RightBracket:
		// []int, map[K]V, []?T, []fn()
		return !beginsType(current.Kind)
	}
	return true
}

// endsOperand reports whether a token can be the last one of an operand. An
// operator after it is binary, and a bracket belongs to a call or to an index.
func endsOperand(k token.Kind) bool {
	switch k {
	case token.Ident, token.Int, token.Float, token.String, token.StringTail,
		token.RightParen, token.RightBracket, token.RightBrace:
		return true
	}
	return false
}

// beginsType reports whether a token can be the first one of a type. The
// brackets are not included, because after "]" they never need a space, unless
// they are annotations.
func beginsType(k token.Kind) bool {
	switch k {
	case token.Ident, token.Map, token.Fn, token.Question, token.Struct, token.Interface, token.Enum:
		return true
	}
	return false
}

// wouldMerge reports whether two tokens, written without a space in between,
// would be read as something else. It happens in unusual but valid programs: a
// space is necessary in "- -x", in "? ?int" and in "5 .double()".
func wouldMerge(a, b item) bool {
	switch a.Kind {
	case token.String, token.StringHead, token.StringMiddle, token.StringTail, token.Comment:
		return false
	}
	switch b.Kind {
	case token.String, token.StringHead, token.StringMiddle, token.StringTail, token.Comment:
		return false
	}
	tokens, err := lexer.Tokenize("", a.source+b.source)
	return err != nil || len(tokens) < 2 || tokens[0].End != len(a.source) || tokens[1].End != len(a.source)+len(b.source)
}

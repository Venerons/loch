// Package token defines the tokens of the Loch language and the positions of
// source code elements.
package token

import "fmt"

// Position is a place in a source file. Lines and columns start from 1, and
// columns count characters (Unicode code points), not bytes.
type Position struct {
	File   string
	Line   int
	Column int
}

func (p Position) String() string {
	return fmt.Sprintf("%s:%d:%d", p.File, p.Line, p.Column)
}

// Error is an error found in the source code before execution.
type Error struct {
	Pos     Position
	Message string
	// Incomplete is true if the source code ends too early, so that adding
	// something to it could correct the error. The interactive session uses it
	// to know when to read another line.
	Incomplete bool
}

func (e *Error) Error() string {
	return e.Pos.String() + ": " + e.Message
}

// Token is a lexical element of the source code.
type Token struct {
	Kind Kind
	// Text depends on the kind of token:
	//   - for identifiers and numbers, it is the text as written in the source;
	//   - for strings and string pieces, it is the value, without quotes and
	//     with the escape sequences already decoded;
	//   - for semicolons, it is "\n" if the semicolon was inserted automatically.
	// For the other kinds it is empty, since the kind says it all.
	Text string
	Pos  Position
	// Start and End delimit the token in the source, as byte offsets that do not
	// count the byte order mark. They coincide in a semicolon inserted
	// automatically.
	Start, End int
}

// String describes the token for error messages.
func (t Token) String() string {
	switch t.Kind {
	case Ident, Int, Float:
		return t.Text
	case Semicolon:
		if t.Text == "\n" {
			return "end of line"
		}
	}
	return t.Kind.String()
}

// Kind identifies a class of tokens.
type Kind int

const (
	EOF Kind = iota

	Ident
	Int
	Float
	String

	// A string with interpolations is split into several tokens, with the
	// tokens of the interpolated expressions in between. For example,
	// "a ${x} b ${y} c" becomes:
	//
	//	StringHead("a ")  Ident(x)  StringMiddle(" b ")  Ident(y)  StringTail(" c")
	StringHead
	StringMiddle
	StringTail

	// A comment. Its text is the one written in the source. Only lexer.Scan
	// returns comments, separately from the other tokens.
	Comment

	// Operators and punctuation.
	Plus          // +
	Minus         // -
	Star          // *
	Slash         // /
	Percent       // %
	Amp           // &
	Pipe          // |
	Caret         // ^
	ShiftLeft     // <<
	ShiftRight    // >>
	PlusEq        // +=
	MinusEq       // -=
	StarEq        // *=
	SlashEq       // /=
	PercentEq     // %=
	AmpEq         // &=
	PipeEq        // |=
	CaretEq       // ^=
	ShiftLeftEq   // <<=
	ShiftRightEq  // >>=
	AndAnd        // &&
	OrOr          // ||
	Not           // !
	Increment     // ++
	Decrement     // --
	Equal         // ==
	NotEqual      // !=
	Less          // <
	LessEqual     // <=
	Greater       // >
	GreaterEqual  // >=
	Assign        // =
	Define        // :=
	LeftParen     // (
	RightParen    // )
	LeftBracket   // [
	RightBracket  // ]
	LeftBrace     // {
	RightBrace    // }
	Comma         // ,
	Semicolon     // ;
	Colon         // :
	Dot           // .
	Range         // ..
	RangeHalfOpen // ..<
	Ellipsis      // ...
	Question      // ?
	Coalesce      // ??
	OptionalDot   // ?.

	// Keywords.
	Alias
	Break
	Case
	Catch
	Continue
	Default
	Defer
	Else
	Enum
	Export
	Fn
	For
	If
	Import
	In
	Interface
	Is
	Map
	Return
	Select
	Spawn
	Struct
	Switch
	Throw
	Try
	Type
	Var
	Yield
)

var kindNames = [...]string{
	EOF:          "end of file",
	Ident:        "identifier",
	Int:          "integer",
	Float:        "floating-point number",
	String:       "string",
	StringHead:   "string",
	StringMiddle: "} in string",
	StringTail:   "} in string",
	Comment:      "comment",

	Plus:          "+",
	Minus:         "-",
	Star:          "*",
	Slash:         "/",
	Percent:       "%",
	Amp:           "&",
	Pipe:          "|",
	Caret:         "^",
	ShiftLeft:     "<<",
	ShiftRight:    ">>",
	PlusEq:        "+=",
	MinusEq:       "-=",
	StarEq:        "*=",
	SlashEq:       "/=",
	PercentEq:     "%=",
	AmpEq:         "&=",
	PipeEq:        "|=",
	CaretEq:       "^=",
	ShiftLeftEq:   "<<=",
	ShiftRightEq:  ">>=",
	AndAnd:        "&&",
	OrOr:          "||",
	Not:           "!",
	Increment:     "++",
	Decrement:     "--",
	Equal:         "==",
	NotEqual:      "!=",
	Less:          "<",
	LessEqual:     "<=",
	Greater:       ">",
	GreaterEqual:  ">=",
	Assign:        "=",
	Define:        ":=",
	LeftParen:     "(",
	RightParen:    ")",
	LeftBracket:   "[",
	RightBracket:  "]",
	LeftBrace:     "{",
	RightBrace:    "}",
	Comma:         ",",
	Semicolon:     ";",
	Colon:         ":",
	Dot:           ".",
	Range:         "..",
	RangeHalfOpen: "..<",
	Ellipsis:      "...",
	Question:      "?",
	Coalesce:      "??",
	OptionalDot:   "?.",

	Alias:     "alias",
	Break:     "break",
	Case:      "case",
	Catch:     "catch",
	Continue:  "continue",
	Default:   "default",
	Defer:     "defer",
	Else:      "else",
	Enum:      "enum",
	Export:    "export",
	Fn:        "fn",
	For:       "for",
	If:        "if",
	Import:    "import",
	In:        "in",
	Interface: "interface",
	Is:        "is",
	Map:       "map",
	Return:    "return",
	Select:    "select",
	Spawn:     "spawn",
	Struct:    "struct",
	Switch:    "switch",
	Throw:     "throw",
	Try:       "try",
	Type:      "type",
	Var:       "var",
	Yield:     "yield",
}

func (k Kind) String() string {
	return kindNames[k]
}

// IsKeyword reports whether the kind is that of a keyword.
func (k Kind) IsKeyword() bool {
	return Alias <= k && k <= Yield
}

// Operators maps the text of every operator and punctuation mark to its kind.
var Operators = kindsByName(Plus, OptionalDot)

// Keywords maps every keyword to its kind.
var Keywords = kindsByName(Alias, Yield)

func kindsByName(first, last Kind) map[string]Kind {
	kinds := make(map[string]Kind)
	for kind := first; kind <= last; kind++ {
		kinds[kindNames[kind]] = kind
	}
	return kinds
}

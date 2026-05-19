package token

type TokenType byte

const (
	ILLEGAL TokenType = iota
	EOF

	// identifiers
	IDENTIFIER

	// keywords
	LET
	TRUE
	FALSE
	AND
	OR
	NOT
	FUNCTION
	RETURN
	IF
	ELSE
	FOR

	// literals
	NUMBER
	STRING

	// operators
	ASSIGN   // "="
	PLUS     // "+"
	MINUS    // "-"
	BANG     // "!"
	ASTERISK // "*"
	SLASH    // "/"

	// comparison operators
	EQ  // "=="
	NE  // "!="
	GT  // ">"
	GTE // ">="
	LT  // "<"
	LTE // "<="

	// delimiters
	COMMA     // ","
	SEMICOLON // ";"
	COLON     // ":"
	LPAREN    // "("
	RPAREN    // ")"
	LBRACKET  // "["
	RBRACKET  // "]"
	LBRACE    // "{"
	RBRACE    // "}"
)

type Token struct {
	Type    TokenType
	Literal string
}

var Keywords = map[string]TokenType{
	"let":    LET,
	"true":   TRUE,
	"false":  FALSE,
	"and":    AND,
	"or":     OR,
	"not":    NOT,
	"fn":     FUNCTION,
	"return": RETURN,
	"if":     IF,
	"else":   ELSE,
	"for":    FOR,
}

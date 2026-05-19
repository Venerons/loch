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

var tokenTypeToString = map[TokenType]string{
	ILLEGAL:    "ILLEGAL",
	EOF:        "EOF",
	IDENTIFIER: "IDENTIFIER",
	LET:        "LET",
	TRUE:       "TRUE",
	FALSE:      "FALSE",
	AND:        "AND",
	OR:         "OR",
	NOT:        "NOT",
	FUNCTION:   "FUNCTION",
	RETURN:     "RETURN",
	IF:         "IF",
	ELSE:       "ELSE",
	FOR:        "FOR",
	NUMBER:     "NUMBER",
	STRING:     "STRING",
	ASSIGN:     "ASSIGN",
	PLUS:       "PLUS",
	MINUS:      "MINUS",
	BANG:       "BANG",
	ASTERISK:   "ASTERISK",
	SLASH:      "SLASH",
	EQ:         "EQ",
	NE:         "NE",
	GT:         "GT",
	GTE:        "GTE",
	LT:         "LT",
	LTE:        "LTE",
	COMMA:      "COMMA",
	SEMICOLON:  "SEMICOLON",
	COLON:      "COLON",
	LPAREN:     "LPAREN",
	RPAREN:     "RPAREN",
	LBRACKET:   "LBRACKET",
	RBRACKET:   "RBRACKET",
	LBRACE:     "LBRACE",
	RBRACE:     "RBRACE",
}

func (t TokenType) String() string {
	if str, ok := tokenTypeToString[t]; ok {
		return str
	}
	return "UNKNOWN"
}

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

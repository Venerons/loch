package token

type Token int

const (
	ILLEGAL Token = iota
	EOF
	COMMENT

	NUMBER
	STRING
	BOOLEAN
	NULL

	ASSIGN // =

	EQ  // ==
	NE  // !=
	GT  // >
	GTE // >=
	LT  // <
	LTE // <=

	AND // and
	OR  // or
	NOT // not

	PLUS      // +
	MINUS     // -
	MULTIPLY  // *
	EXPONENT  // **
	SLASH     // /
	REMAINDER // %

	COMMA     // ,
	PERIOD    // .
	SEMICOLON // ;
	COLON     // :
	// BANG		     // !
	// QUESTION_MARK // ?
	// ARROW         // =>
	// ELLIPSIS      // ...
	// BACKTICK      // `

	LEFT_PARENTHESIS  // (
	RIGHT_PARENTHESIS // )
	LEFT_BRACKET      // [
	RIGHT_BRACKET     // ]
	LEFT_BRACE        // {
	RIGHT_BRACE       // }

	IDENTIFIER

	LET
	FUNCTION
	RETURN
	IF
	ELSE

	FOR
	BREAK
	CONTINUE
	IN
	OF

	SWITCH
	CASE
	DEFAULT

	TRY
	CATCH
	FINALLY
	THROW
)

var tokenToString = map[Token]string{
	ILLEGAL:           "ILLEGAL",
	EOF:               "EOF",
	COMMENT:           "COMMENT",
	NUMBER:            "NUMBER",
	STRING:            "STRING",
	BOOLEAN:           "BOOLEAN",
	NULL:              "NULL",
	ASSIGN:            "ASSIGN",
	EQ:                "EQ",
	NE:                "NE",
	GT:                "GT",
	GTE:               "GTE",
	LT:                "LT",
	LTE:               "LTE",
	AND:               "AND",
	OR:                "OR",
	NOT:               "NOT",
	PLUS:              "PLUS",
	MINUS:             "MINUS",
	MULTIPLY:          "MULTIPLY",
	EXPONENT:          "EXPONENT",
	SLASH:             "SLASH",
	REMAINDER:         "REMAINDER",
	COMMA:             "COMMA",
	PERIOD:            "PERIOD",
	SEMICOLON:         "SEMICOLON",
	COLON:             "COLON",
	LEFT_PARENTHESIS:  "LEFT_PARENTHESIS",
	RIGHT_PARENTHESIS: "RIGHT_PARENTHESIS",
	LEFT_BRACKET:      "LEFT_BRACKET",
	RIGHT_BRACKET:     "RIGHT_BRACKET",
	LEFT_BRACE:        "LEFT_BRACE",
	RIGHT_BRACE:       "RIGHT_BRACE",
	IDENTIFIER:        "IDENTIFIER",
	LET:               "LET",
	FUNCTION:          "FUNCTION",
	RETURN:            "RETURN",
	IF:                "IF",
	ELSE:              "ELSE",
	FOR:               "FOR",
	BREAK:             "BREAK",
	CONTINUE:          "CONTINUE",
	IN:                "IN",
	OF:                "OF",
	SWITCH:            "SWITCH",
	CASE:              "CASE",
	DEFAULT:           "DEFAULT",
	TRY:               "TRY",
	CATCH:             "CATCH",
	FINALLY:           "FINALLY",
	THROW:             "THROW",
}

var keywords = map[string]Token{
	"let":      LET,
	"fn":       FUNCTION,
	"return":   RETURN,
	"if":       IF,
	"else":     ELSE,
	"for":      FOR,
	"break":    BREAK,
	"continue": CONTINUE,
	"in":       IN,
	"of":       OF,
	"switch":   SWITCH,
	"case":     CASE,
	"default":  DEFAULT,
	"try":      TRY,
	"catch":    CATCH,
	"finally":  FINALLY,
	"throw":    THROW,
}

func (t Token) String() string {
	if str, exists := tokenToString[t]; exists {
		return str
	}
	return "UNKNOWN"
}

type TokenLiteral struct {
	Type    Token
	Literal string
}

func IsKeyword(literal string) (Token, bool) {
	if keyword, exists := keywords[literal]; exists {
		return keyword, true
	}
	return ILLEGAL, false
}

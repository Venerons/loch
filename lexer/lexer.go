package lexer

import (
	"unicode/utf8"

	"github.com/Venerons/kira-lang/token"
)

type Lexer struct {
	input        string
	position     int  // current position in input (points to current char)
	readPosition int  // current reading position in input (after current char)
	ch           rune // current char under examination
}

func New(input string) *Lexer {
	l := &Lexer{input: input}
	l.readChar()
	return l
}

func (l *Lexer) NextToken() (tok token.TokenLiteral) {
	l.skipWhitespace()
	switch l.ch {
	case 0:
		tok.Type = token.EOF
		tok.Literal = ""
	case '=':
		if l.peekChar() == '=' {
			ch := l.ch
			l.readChar()
			tok.Type = token.EQ
			tok.Literal = string(ch) + string(l.ch)
		} else {
			tok.Type = token.ASSIGN
			tok.Literal = string(l.ch)
		}
	case '!':
		if l.peekChar() == '=' {
			ch := l.ch
			l.readChar()
			tok.Type = token.NE
			tok.Literal = string(ch) + string(l.ch)
		} else {
			tok.Type = token.ILLEGAL
		}
	case '>':
		if l.peekChar() == '=' {
			ch := l.ch
			l.readChar()
			tok.Type = token.GTE
			tok.Literal = string(ch) + string(l.ch)
		} else {
			tok.Type = token.GT
			tok.Literal = string(l.ch)
		}
	case '<':
		if l.peekChar() == '=' {
			ch := l.ch
			l.readChar()
			tok.Type = token.LTE
			tok.Literal = string(ch) + string(l.ch)
		} else {
			tok.Type = token.LT
			tok.Literal = string(l.ch)
		}
	case '+':
		tok.Type = token.PLUS
		tok.Literal = string(l.ch)
	case '-':
		tok.Type = token.MINUS
		tok.Literal = string(l.ch)
	case '*':
		if l.peekChar() == '*' {
			ch := l.ch
			l.readChar()
			tok.Type = token.EXPONENT
			tok.Literal = string(ch) + string(l.ch)
		} else {
			tok.Type = token.MULTIPLY
			tok.Literal = string(l.ch)
		}
	case '/':
		tok.Type = token.SLASH
		tok.Literal = string(l.ch)
	case '%':
		tok.Type = token.REMAINDER
		tok.Literal = string(l.ch)
	case ',':
		tok.Type = token.COMMA
		tok.Literal = string(l.ch)
	case '.':
		tok.Type = token.PERIOD
		tok.Literal = string(l.ch)
	case ';':
		tok.Type = token.SEMICOLON
		tok.Literal = string(l.ch)
	case ':':
		tok.Type = token.COLON
		tok.Literal = string(l.ch)
	case '(':
		tok.Type = token.LEFT_PARENTHESIS
		tok.Literal = string(l.ch)
	case ')':
		tok.Type = token.RIGHT_PARENTHESIS
		tok.Literal = string(l.ch)
	case '[':
		tok.Type = token.LEFT_BRACKET
		tok.Literal = string(l.ch)
	case ']':
		tok.Type = token.RIGHT_BRACKET
		tok.Literal = string(l.ch)
	case '{':
		tok.Type = token.LEFT_BRACE
		tok.Literal = string(l.ch)
	case '}':
		tok.Type = token.RIGHT_BRACE
		tok.Literal = string(l.ch)
	case '"':
		tok.Type = token.STRING
		tok.Literal = l.readString()
	default:
		if isNumberFirstChar(l.ch) {
			tok.Type = token.NUMBER
			tok.Literal = l.readNumber()
			return tok
		} else if isWordFirstChar(l.ch) {
			tok.Literal = l.readWord()
			if tok.Literal == "true" || tok.Literal == "false" {
				tok.Type = token.BOOLEAN
			} else if tok.Literal == "null" {
				tok.Type = token.NULL
			} else if tok.Literal == "and" {
				tok.Type = token.AND
			} else if tok.Literal == "or" {
				tok.Type = token.OR
			} else if tok.Literal == "not" {
				tok.Type = token.NOT
			} else if t, ok := token.IsKeyword(tok.Literal); ok {
				tok.Type = t
			} else {
				tok.Type = token.IDENTIFIER
			}
			return tok
		} else {
			tok.Type = token.ILLEGAL
			tok.Literal = string(l.ch)
		}
	}

	l.readChar()
	return tok
}

func (l *Lexer) skipWhitespace() {
	for isWhitespace(l.ch) {
		l.readChar()
	}
}

func (l *Lexer) readChar() {
	var width int = 1
	if l.readPosition >= len(l.input) {
		l.ch = 0
	} else {
		l.ch, width = utf8.DecodeRuneInString(l.input[l.readPosition:])
	}
	l.position = l.readPosition
	l.readPosition += width
}

func (l *Lexer) peekChar() rune {
	if l.readPosition >= len(l.input) {
		return 0
	} else {
		ch, _ := utf8.DecodeRuneInString(l.input[l.readPosition:])
		return ch
	}
}

func (l *Lexer) readWord() string {
	position := l.position
	for isWordChar(l.ch) {
		l.readChar()
	}
	return l.input[position:l.position]
}

func (l *Lexer) readNumber() string {
	position := l.position
	for isNumberChar(l.ch) {
		l.readChar()
	}
	return l.input[position:l.position]
}

func (l *Lexer) readString() string {
	position := l.position + 1
	for {
		l.readChar()
		if l.ch == '"' || l.ch == 0 {
			break
		}
	}
	return l.input[position:l.position]
}

func isWhitespace(ch rune) bool {
	return ch == ' ' || ch == '\t' || ch == '\n' || ch == '\r'
}

func isWordFirstChar(ch rune) bool {
	//return ch >= 'a' && ch <= 'z' || ch >= 'A' && ch <= 'Z' || ch == '_'
	return !isWhitespace(ch) && ch != ';' && ch != 0
}

func isWordChar(ch rune) bool {
	//return isWordFirstChar(ch) || (ch >= '0' && ch <= '9')
	return !isWhitespace(ch) && ch != ';' && ch != 0
}

func isNumberFirstChar(ch rune) bool {
	return ch >= '0' && ch <= '9'
}

func isNumberChar(ch rune) bool {
	return isNumberFirstChar(ch) || ch == '.'
}

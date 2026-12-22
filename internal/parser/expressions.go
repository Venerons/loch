package parser

import (
	"strconv"
	"strings"

	"github.com/venerons/loch/internal/ast"
	"github.com/venerons/loch/internal/token"
)

// precedence gives the precedence level of the binary operators. For the other
// tokens it is 0, which is lower than any operator.
var precedence = map[token.Kind]int{
	token.Coalesce: 1,

	token.OrOr: 2,

	token.AndAnd: 3,

	token.Equal:        4,
	token.NotEqual:     4,
	token.Less:         4,
	token.LessEqual:    4,
	token.Greater:      4,
	token.GreaterEqual: 4,

	token.Plus:  5,
	token.Minus: 5,
	token.Pipe:  5,
	token.Caret: 5,

	token.Star:       6,
	token.Slash:      6,
	token.Percent:    6,
	token.ShiftLeft:  6,
	token.ShiftRight: 6,
	token.Amp:        6,
}

func (p *parser) expression() ast.Expr {
	return p.binary(1)
}

func (p *parser) expressionList() []ast.Expr {
	list := []ast.Expr{p.expression()}
	for p.accept(token.Comma) {
		list = append(list, p.expression())
	}
	return list
}

func (p *parser) expressionOrRange() ast.Expr {
	low := p.expression()
	if !p.at(token.Range) && !p.at(token.RangeHalfOpen) {
		return low
	}
	at := p.here()
	halfOpen := p.advance().Kind == token.RangeHalfOpen
	return &ast.Range{At: at, Low: low, High: p.expression(), HalfOpen: halfOpen}
}

// binary parses an expression made of operators whose precedence is at least
// minimum. This technique is called precedence climbing.
//
// The loop collects operators from left to right, using what has been read so
// far as the left operand: this makes them left-associative. The right operand
// may only contain operators that bind more tightly than the current one, so
// in 1*2+3 the operand of * is just 2, while in 1+2*3 the operand of + is 2*3.
func (p *parser) binary(minimum int) ast.Expr {
	left := p.unary()
	for {
		operator := p.current().Kind
		level := precedence[operator]
		if level < minimum {
			return left
		}
		at := p.here()
		p.advance()
		left = &ast.Binary{At: at, Operator: operator, Left: left, Right: p.binary(level + 1)}
	}
}

func (p *parser) unary() ast.Expr {
	at := p.here()
	switch operator := p.current().Kind; operator {
	case token.Minus:
		// The smallest int is a special case: 9223372036854775808 is too large
		// to be an int, but its opposite is not.
		if next := p.peek(1); next.Kind == token.Int {
			if value, err := parseInt(next.Text); err == nil && value == 1<<63 {
				p.advance()
				p.advance()
				return &ast.IntLit{At: at, Value: -1 << 63}
			}
		}
		fallthrough
	case token.Plus, token.Not, token.Caret:
		p.advance()
		return &ast.Unary{At: at, Operator: operator, Operand: p.unary()}
	case token.Spawn:
		p.notSupported(at.Position, "spawn expressions")
	}
	return p.primary()
}

// primary parses an operand followed by any number of selectors, indexes,
// slices and calls, as in a.b[0](c).
func (p *parser) primary() ast.Expr {
	expr := p.operand()
	for {
		at := p.here()
		switch p.current().Kind {
		case token.Dot:
			p.advance()
			if p.at(token.LeftParen) {
				p.notSupported(at.Position, "type assertions")
			}
			at = p.here()
			expr = &ast.Selector{At: at, Object: expr, Name: p.expect(token.Ident).Text}
		case token.LeftBracket:
			expr = p.indexOrSlice(expr)
		case token.LeftParen:
			expr = p.call(expr)
		case token.LeftBrace:
			if _, isName := expr.(*ast.Ident); isName && !p.inHeader {
				p.notSupported(at.Position, "struct literals")
			}
			return expr
		default:
			return expr
		}
	}
}

func (p *parser) indexOrSlice(object ast.Expr) ast.Expr {
	at := p.here()
	p.expect(token.LeftBracket)
	var low, high ast.Expr
	isSlice := false
	p.withHeader(false, func() {
		if !p.at(token.Colon) {
			low = p.expression()
		}
		if p.accept(token.Colon) {
			isSlice = true
			if !p.at(token.RightBracket) {
				high = p.expression()
			}
		}
	})
	p.expect(token.RightBracket)
	if isSlice {
		return &ast.Slice{At: at, Object: object, Low: low, High: high}
	}
	return &ast.Index{At: at, Object: object, Key: low}
}

func (p *parser) call(function ast.Expr) ast.Expr {
	call := &ast.Call{At: p.here(), Function: function}
	p.expect(token.LeftParen)
	p.commaSeparated(token.RightParen, func() {
		if call.Spread {
			p.fail(p.current().Pos, "only the last argument can be followed by ...")
		}
		call.Arguments = append(call.Arguments, p.expression())
		call.Spread = p.accept(token.Ellipsis)
	})
	return call
}

func (p *parser) operand() ast.Expr {
	at := p.here()
	switch t := p.current(); t.Kind {
	case token.Ident:
		return p.identifier()
	case token.Int:
		p.advance()
		value, err := parseInt(t.Text)
		if err != nil || value > 1<<63-1 {
			p.fail(t.Pos, "integer %s is too large", t.Text)
		}
		return &ast.IntLit{At: at, Value: int64(value)}
	case token.Float:
		p.advance()
		value, err := strconv.ParseFloat(strings.ReplaceAll(t.Text, "_", ""), 64)
		if err != nil {
			p.fail(t.Pos, "number %s is too large", t.Text)
		}
		return &ast.FloatLit{At: at, Value: value}
	case token.String:
		p.advance()
		return &ast.StringLit{At: at, Value: t.Text}
	case token.StringHead:
		return p.interpolation()
	case token.LeftParen:
		p.advance()
		var expr ast.Expr
		p.withHeader(false, func() { expr = p.expression() })
		p.expect(token.RightParen)
		return expr
	case token.LeftBracket:
		p.advance()
		array := &ast.ArrayLit{At: at}
		p.commaSeparated(token.RightBracket, func() {
			array.Elements = append(array.Elements, p.expression())
		})
		return array
	case token.LeftBrace:
		if p.inHeader {
			p.fail(t.Pos, "expected an expression, found { (here, a map literal must be in parentheses)")
		}
		p.advance()
		literal := &ast.MapLit{At: at}
		p.commaSeparated(token.RightBrace, func() {
			literal.Entries = append(literal.Entries, p.mapEntry())
		})
		return literal
	case token.Fn:
		p.advance()
		return p.functionRest(at)
	default:
		p.fail(t.Pos, "expected an expression, found %v", t)
		return nil
	}
}

func (p *parser) identifier() *ast.Ident {
	at := p.here()
	return &ast.Ident{At: at, Name: p.expect(token.Ident).Text}
}

// parseInt converts an integer literal. With base 0, strconv understands the
// prefixes 0b, 0o and 0x, and accepts underscores.
func parseInt(text string) (uint64, error) {
	return strconv.ParseUint(text, 0, 64)
}

func (p *parser) interpolation() ast.Expr {
	str := &ast.Interpolation{At: p.here()}
	p.withHeader(false, func() {
		str.Texts = append(str.Texts, p.expect(token.StringHead).Text)
		for {
			str.Values = append(str.Values, p.expression())
			str.Texts = append(str.Texts, p.current().Text)
			if !p.accept(token.StringMiddle) {
				p.expect(token.StringTail)
				return
			}
		}
	})
	return str
}

func (p *parser) mapEntry() ast.MapEntry {
	var key ast.Expr
	switch {
	case p.at(token.Ident) && p.peek(1).Kind == token.Colon:
		at := p.here()
		key = &ast.StringLit{At: at, Value: p.advance().Text}
	case p.accept(token.LeftBracket):
		key = p.expression()
		p.expect(token.RightBracket)
	default:
		key = p.expression()
	}
	p.expect(token.Colon)
	return ast.MapEntry{Key: key, Value: p.expression()}
}

// functionRest parses the signature and the body of a function.
func (p *parser) functionRest(at ast.At) *ast.FunctionLit {
	function := &ast.FunctionLit{At: at, Signature: p.signature(true)}

	enclosing := p.function
	p.function = &functionContext{}
	function.Body = p.block()
	function.ReturnsValue = p.function.returnsValue
	p.function = enclosing
	return function
}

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
	token.Is:           4,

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
	if p.at(token.If) {
		return p.ifExpression()
	}
	return p.binary(1)
}

// ifExpression parses an if used as an expression. It is always a whole
// expression, and never an operand: in "if a { 1 } else { 2 } + 3", it would not
// be clear where the last branch ends.
func (p *parser) ifExpression() ast.Expr {
	if p.inHeader {
		p.fail(p.current().Pos, "expected an expression, found if (here, an if expression must be in parentheses)")
	}
	n := &ast.IfExpr{At: p.here()}
	p.mark(Conditional)
	p.expect(token.If)
	p.withHeader(true, func() {
		start := p.here()
		n.Init, n.Condition = p.initAndExpression()
		if n.Condition == nil {
			p.fail(p.current().Pos, "expected a condition")
		}
		// An expression does not modify the variables that already exist.
		if declaration, ok := n.Init.(*ast.VarDecl); n.Init != nil && (!ok || !declaration.Short) {
			p.fail(start.Position, "in an if expression, only a declaration with := can precede the condition")
		}
	})
	n.Then = p.branch()
	if !p.accept(token.Else) {
		p.fail(p.current().Pos, "expected else, found %v: an if expression must always have a value", p.current())
	}
	if p.at(token.If) {
		n.Else = p.ifExpression()
		return n
	}
	n.Else = p.branch()

	next := p.current().Kind
	if precedence[next] > 0 || next == token.Dot || next == token.LeftParen || next == token.LeftBracket {
		p.failOperand()
	}
	return n
}

// branch parses a branch of an if expression.
func (p *parser) branch() ast.Expr {
	const rule = "each branch of an if expression contains only an expression"
	p.mark(Branch)
	p.expect(token.LeftBrace)
	if p.at(token.RightBrace) {
		p.fail(p.current().Pos, "expected an expression, found }: %s", rule)
	}
	var value ast.Expr
	p.withHeader(false, func() { value = p.expression() })
	for p.accept(token.Semicolon) {
	}
	if !p.at(token.RightBrace) {
		p.fail(p.current().Pos, "expected }, found %v: %s", p.current(), rule)
	}
	p.advance()
	return value
}

// failOperand reports that an if expression is used as an operand.
func (p *parser) failOperand() {
	p.fail(p.current().Pos, "unexpected %v: an if expression used as an operand must be in parentheses", p.current())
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
		if operator == token.Is {
			if p.at(token.Ident) && p.current().Text == "nil" {
				p.fail(p.current().Pos, "nil is not a type: use == nil")
			}
			left = &ast.TypeTest{At: at, Value: left, Type: p.typ()}
			continue
		}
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
		p.advance()
		return &ast.Spawn{At: at, Call: p.callAfter("spawn", p.primary())}
	}
	return p.primary()
}

// primary parses an operand followed by any number of selectors, indexes,
// slices, calls and type assertions, as in a.b[0](c), or by a struct literal.
func (p *parser) primary() ast.Expr {
	expr := p.operand()
	for {
		expr = p.chain(expr)
		switch at := p.here(); {
		case p.at(token.Dot): // followed by a parenthesis
			p.advance()
			expr = p.typeAssertion(at, expr)
		case p.at(token.LeftBrace) && !p.inHeader && isTypeName(expr):
			expr = p.structLiteral(expr)
		default:
			return expr
		}
	}
}

// chain parses the selectors, indexes, slices and calls that follow an expression.
// A type assertion is not part of the chain, so that in a?.b.(T) it is applied to
// the result, even if it is nil.
func (p *parser) chain(expr ast.Expr) ast.Expr {
	for {
		switch p.current().Kind {
		case token.Dot:
			if p.peek(1).Kind == token.LeftParen {
				return expr
			}
			p.advance()
			expr = p.selector(expr)
		case token.OptionalDot:
			return p.optionalChain(expr)
		case token.LeftBracket:
			expr = p.indexOrSlice(expr)
		case token.LeftParen:
			expr = p.call(expr)
		default:
			return expr
		}
	}
}

// selector parses the name that follows a period.
func (p *parser) selector(object ast.Expr) ast.Expr {
	at := p.here()
	return &ast.Selector{At: at, Object: object, Name: p.expect(token.Ident).Text}
}

// optionalChain parses "?." and the rest of the chain.
func (p *parser) optionalChain(object ast.Expr) ast.Expr {
	at := p.here()
	p.expect(token.OptionalDot)
	present := &ast.Present{At: ast.At{Position: object.Pos()}, Object: object}
	var first ast.Expr
	switch p.current().Kind {
	case token.LeftBracket:
		first = p.indexOrSlice(present)
	case token.LeftParen:
		first = p.call(present)
	default:
		first = p.selector(present)
	}
	return &ast.OptionalChain{At: at, Object: object, Present: present, Rest: p.chain(first)}
}

// isTypeName reports whether an expression has the form of a type name: "name"
// or "module.name", which can be followed by type arguments, as in "name[int]".
func isTypeName(expr ast.Expr) bool {
	if index, ok := expr.(*ast.Index); ok {
		expr = index.Object
	}
	if selector, ok := expr.(*ast.Selector); ok {
		expr = selector.Object
	}
	_, isName := expr.(*ast.Ident)
	return isName
}

func (p *parser) structLiteral(typeName ast.Expr) ast.Expr {
	literal := &ast.StructLit{At: ast.At{Position: typeName.Pos()}, Type: typeName}
	p.mark(Literal)
	p.expect(token.LeftBrace)
	p.commaSeparated(token.RightBrace, func() {
		if p.atAbbreviation() {
			name := p.identifier()
			literal.Fields = append(literal.Fields, ast.FieldValue{At: name.At, Name: name.Name, Value: name})
			return
		}
		name := p.memberName()
		field := ast.FieldValue{At: name.At, Name: name.Name}
		p.expect(token.Colon)
		field.Value = p.expression()
		literal.Fields = append(literal.Fields, field)
	})
	return literal
}

// atAbbreviation reports whether the current token is a name without a value in
// a struct or map literal, as in Point{x, y}, which stands for Point{x: x, y: y}.
func (p *parser) atAbbreviation() bool {
	if !p.at(token.Ident) {
		return false
	}
	switch p.peek(1).Kind {
	case token.Comma, token.RightBrace, token.Semicolon: // the last one is a mistake: a comma is missing
		return true
	}
	return false
}

// typeAssertion parses the "(type)" of "object.(type)".
func (p *parser) typeAssertion(at ast.At, object ast.Expr) ast.Expr {
	assertion := &ast.TypeAssertion{At: at, Object: object}
	p.expect(token.LeftParen)
	if p.accept(token.Type) {
		p.typeSwitch = &at.Position
	} else {
		assertion.Type = p.typ()
	}
	p.expect(token.RightParen)
	return assertion
}

// atArrayType reports whether the "[" at the current position begins a type,
// such as []int, and not an array literal. Only "[]" can begin both, and an
// empty literal cannot be followed by another type.
func (p *parser) atArrayType() bool {
	if p.peek(1).Kind != token.RightBracket {
		return false
	}
	switch p.peek(2).Kind {
	case token.Ident, token.Map, token.Fn, token.Question, token.LeftParen:
		return true
	case token.LeftBracket: // [][]int, but not [][0]
		return p.peek(3).Kind == token.RightBracket
	}
	return false
}

// typeExpression parses a type literal, which must be followed by the value to
// convert, unless it is one of the types in channel[string | []int](): without
// knowing what comes before the brackets, that is parsed like a[x | y].
func (p *parser) typeExpression() ast.Expr {
	expr := &ast.TypeExpr{At: p.here(), Type: p.unionTerm()}
	if !p.at(token.LeftParen) && !p.at(token.RightBracket) && !p.at(token.Pipe) && !p.at(token.Comma) {
		p.fail(p.current().Pos, "expected ( and a value to convert, found %v", p.current())
	}
	return expr
}

// typeArgument parses the type literal in brackets of channel[[]int](). Without
// knowing what comes before the brackets, a type can only be distinguished from
// the key of a[key] by its form: a type name is parsed as an expression. The
// result is nil, and nothing is consumed, if there is something else.
func (p *parser) typeArgument() ast.Expr {
	switch p.current().Kind {
	case token.Map, token.Question, token.Fn:
	case token.LeftBracket:
		if !p.atArrayType() {
			return nil
		}
	default:
		return nil
	}
	start := p.index
	expr := &ast.TypeExpr{At: p.here(), Type: p.typ()}
	if !p.at(token.RightBracket) && !p.at(token.Comma) { // it was the beginning of []int(x) or fn () { ... }
		p.index = start
		return nil
	}
	return expr
}

func (p *parser) indexOrSlice(object ast.Expr) ast.Expr {
	at := p.here()
	p.expect(token.LeftBracket)
	var low, high ast.Expr
	var others []ast.Expr
	isSlice := false
	// element parses a key or a type argument.
	element := func() ast.Expr {
		if argument := p.typeArgument(); argument != nil {
			return argument
		}
		return p.expression()
	}
	p.withHeader(false, func() {
		if !p.at(token.Colon) {
			low = element()
		}
		for low != nil && p.accept(token.Comma) && !p.at(token.RightBracket) {
			others = append(others, element())
		}
		if others == nil && p.accept(token.Colon) {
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
	return &ast.Index{At: at, Object: object, Key: low, Others: others}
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
	case token.Map:
		return p.typeExpression()
	case token.LeftBracket:
		if p.atArrayType() {
			return p.typeExpression()
		}
		p.advance()
		array := &ast.ArrayLit{At: at}
		p.commaSeparated(token.RightBracket, func() {
			array.Elements = append(array.Elements, p.expression())
		})
		return array
	case token.LeftBrace:
		if p.inHeader {
			p.fail(t.Pos, "expected an expression, found { (here, map and struct literals must be in parentheses)")
		}
		p.mark(Literal)
		p.advance()
		literal := &ast.MapLit{At: at}
		p.commaSeparated(token.RightBrace, func() {
			literal.Entries = append(literal.Entries, p.mapEntry())
		})
		return literal
	case token.Fn:
		p.mark(Function)
		p.advance()
		return p.functionRest(at, true)
	case token.If:
		p.failOperand()
		return nil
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
	case p.atAbbreviation():
		name := p.identifier()
		return ast.MapEntry{Key: &ast.StringLit{At: name.At, Value: name.Name}, Value: name}
	case p.atMemberName() && p.peek(1).Kind == token.Colon:
		name := p.memberName()
		key = &ast.StringLit{At: name.At, Value: name.Name}
	case p.accept(token.LeftBracket):
		key = p.expression()
		p.expect(token.RightBracket)
	default:
		key = p.expression()
	}
	p.expect(token.Colon)
	return ast.MapEntry{Key: key, Value: p.expression()}
}

// functionRest parses the signature and the body of a function, which is a
// literal or a declaration.
func (p *parser) functionRest(at ast.At, isLiteral bool) *ast.FunctionLit {
	function := &ast.FunctionLit{At: at, Signature: p.signature(true)}
	if isLiteral {
		p.mark(LiteralBody)
	} else if p.bodiless && p.at(token.Semicolon) {
		return function
	}

	enclosing := p.function
	p.function = &functionContext{}
	function.Body = p.block()
	function.ReturnsValue, function.Yields = p.function.returnsValue, p.function.yields
	p.function = enclosing
	return function
}

package parser

import (
	"github.com/venerons/loch/internal/ast"
	"github.com/venerons/loch/internal/token"
)

// laterFeatures lists the keywords that begin statements not supported yet.
var laterFeatures = map[token.Kind]string{
	token.Import: "imports",
	token.Export: "exports",
	token.Type:   "type declarations",
	token.Throw:  "throw statements",
	token.Try:    "try statements",
	token.Defer:  "defer statements",
	token.Select: "select statements",
	token.Yield:  "yield statements",
}

func (p *parser) statement() ast.Stmt {
	start := p.current()
	if feature, ok := laterFeatures[start.Kind]; ok {
		p.notSupported(start.Pos, feature)
	}
	switch start.Kind {
	case token.Var:
		return p.varDeclaration()
	case token.Fn:
		if p.peek(1).Kind == token.Ident {
			return p.functionDeclaration()
		}
		// Otherwise it is a function literal, which is called immediately.
	case token.LeftBrace:
		return p.block()
	case token.If:
		return p.ifStatement()
	case token.Switch:
		return p.switchStatement("")
	case token.For:
		return p.forStatement("")
	case token.Break, token.Continue:
		return p.jumpStatement()
	case token.Return:
		return p.returnStatement()
	case token.Ident:
		if p.peek(1).Kind == token.Colon {
			return p.labeledStatement()
		}
	}
	return p.simpleStatement()
}

// endOfStatement consumes the semicolon after a statement.
func (p *parser) endOfStatement() {
	if !p.accept(token.Semicolon) && !p.at(token.EOF) {
		p.fail(p.current().Pos, "expected the end of the statement, found %v", p.current())
	}
}

// statementList parses statements up to a token that cannot begin one: the
// closing brace of a block or the next clause of a switch.
func (p *parser) statementList() []ast.Stmt {
	var statements []ast.Stmt
	for !p.at(token.RightBrace) && !p.at(token.Case) && !p.at(token.Default) && !p.at(token.EOF) {
		if p.accept(token.Semicolon) {
			continue // an empty statement
		}
		statements = append(statements, p.statement())
		// The semicolon may be omitted before a closing brace.
		if !p.at(token.RightBrace) {
			p.endOfStatement()
		}
	}
	return statements
}

func (p *parser) block() *ast.Block {
	block := &ast.Block{At: p.here()}
	p.expect(token.LeftBrace)
	p.withHeader(false, func() {
		block.Statements = p.statementList()
	})
	p.expect(token.RightBrace)
	return block
}

func (p *parser) varDeclaration() ast.Stmt {
	at := p.here()
	p.expect(token.Var)
	if !p.at(token.LeftParen) {
		return p.varSpec()
	}

	p.advance()
	group := &ast.VarGroup{At: at}
	for !p.at(token.RightParen) {
		group.Decls = append(group.Decls, p.varSpec())
		if !p.at(token.RightParen) {
			p.expect(token.Semicolon)
		}
	}
	p.expect(token.RightParen)
	return group
}

func (p *parser) varSpec() *ast.VarDecl {
	decl := &ast.VarDecl{At: p.here()}
	decl.Names = append(decl.Names, p.identifier())
	for p.accept(token.Comma) {
		decl.Names = append(decl.Names, p.identifier())
	}
	if p.atType() {
		decl.Type = p.typ()
	}
	if p.accept(token.Assign) {
		decl.Values = p.expressionList()
		p.checkCount(decl.At, len(decl.Names), decl.Values)
	}
	return decl
}

// checkCount verifies that there is a value for each variable. A single call
// may give several values, but how many is known only when it is executed.
func (p *parser) checkCount(at ast.At, variables int, values []ast.Expr) {
	if len(values) == 1 {
		if _, isCall := values[0].(*ast.Call); isCall {
			return
		}
	}
	if variables != len(values) {
		p.fail(at.Position, "cannot assign %d values to %d variables", len(values), variables)
	}
}

func (p *parser) functionDeclaration() ast.Stmt {
	p.expect(token.Fn)
	at := p.here()
	name := p.expect(token.Ident).Text
	if p.at(token.LeftBracket) {
		p.notSupported(p.current().Pos, "generic functions")
	}
	return &ast.FunctionDecl{At: at, Name: name, Function: p.functionRest(at)}
}

// simpleStatement parses the statements that may also appear in the header of
// other statements: calls, assignments and short variable declarations.
func (p *parser) simpleStatement() ast.Stmt {
	start := p.here()
	left := p.expressionList()
	at := p.here()

	switch kind := p.current().Kind; kind {
	case token.Define:
		p.advance()
		decl := &ast.VarDecl{At: at, Short: true}
		for _, expr := range left {
			name, ok := expr.(*ast.Ident)
			if !ok {
				p.fail(expr.Pos(), "only names can appear on the left of :=")
			}
			decl.Names = append(decl.Names, name)
		}
		decl.Values = p.expressionList()
		p.checkCount(at, len(decl.Names), decl.Values)
		return decl

	case token.Assign:
		p.advance()
		for _, target := range left {
			p.checkTarget(target)
		}
		values := p.expressionList()
		p.checkCount(at, len(left), values)
		return &ast.Assignment{At: at, Targets: left, Values: values}

	default:
		operator, isUpdate := updateOperators[kind]
		if !isUpdate {
			break
		}
		p.advance()
		if len(left) > 1 {
			p.fail(at.Position, "%v can only be applied to one variable", kind)
		}
		p.checkTarget(left[0])
		update := &ast.Update{At: at, Operator: operator, Target: left[0]}
		if kind == token.Increment || kind == token.Decrement {
			update.Value = &ast.IntLit{At: at, Value: 1}
		} else {
			update.Value = p.expression()
		}
		return update
	}

	call, ok := left[0].(*ast.Call)
	if !ok || len(left) > 1 {
		// If the expression is followed by something unexpected, that is
		// probably the real mistake.
		if !p.at(token.Semicolon) && !p.at(token.RightBrace) && !p.at(token.EOF) {
			p.fail(p.current().Pos, "unexpected %v", p.current())
		}
		p.fail(start.Position, "this expression is not used: only calls can be statements")
	}
	return &ast.ExprStmt{At: call.At, Call: call}
}

// updateOperators gives the operation performed by each assignment operator.
var updateOperators = map[token.Kind]token.Kind{
	token.PlusEq:       token.Plus,
	token.MinusEq:      token.Minus,
	token.StarEq:       token.Star,
	token.SlashEq:      token.Slash,
	token.PercentEq:    token.Percent,
	token.AmpEq:        token.Amp,
	token.PipeEq:       token.Pipe,
	token.CaretEq:      token.Caret,
	token.ShiftLeftEq:  token.ShiftLeft,
	token.ShiftRightEq: token.ShiftRight,
	token.Increment:    token.Plus,
	token.Decrement:    token.Minus,
}

// checkTarget verifies that a value can be assigned to the expression.
func (p *parser) checkTarget(target ast.Expr) {
	switch target.(type) {
	case *ast.Ident, *ast.Selector, *ast.Index:
	default:
		p.fail(target.Pos(), "cannot assign to this expression")
	}
}

func (p *parser) ifStatement() ast.Stmt {
	statement := &ast.If{At: p.here()}
	p.expect(token.If)
	p.withHeader(true, func() {
		statement.Init, statement.Condition = p.initAndExpression()
		if statement.Condition == nil {
			p.fail(p.current().Pos, "expected a condition")
		}
	})
	statement.Then = p.block()
	if p.accept(token.Else) {
		if p.at(token.If) {
			statement.Else = p.ifStatement()
		} else {
			statement.Else = p.block()
		}
	}
	return statement
}

// initAndExpression parses the header "[ SimpleStmt ; ] [ Expression ]" of if
// and switch statements.
func (p *parser) initAndExpression() (init ast.Stmt, expr ast.Expr) {
	if !p.headerStartsWithStatement() {
		if p.at(token.LeftBrace) {
			return nil, nil
		}
		return nil, p.expression()
	}
	if !p.at(token.Semicolon) {
		init = p.simpleStatement()
	}
	p.expect(token.Semicolon)
	if !p.at(token.LeftBrace) {
		expr = p.expression()
	}
	return init, expr
}

// headerStartsWithStatement reports whether the header that begins at the
// current token contains a semicolon, looking for it before the "{" of the
// block. What is inside parentheses, brackets or interpolated strings is not
// considered: a function literal, for example, contains semicolons and blocks.
func (p *parser) headerStartsWithStatement() bool {
	depth := 0
	for n := 0; ; n++ {
		switch p.peek(n).Kind {
		case token.EOF:
			return false
		case token.Semicolon:
			if depth == 0 {
				return true
			}
		case token.LeftParen, token.LeftBracket, token.StringHead:
			depth++
		case token.RightParen, token.RightBracket, token.StringTail:
			depth--
		case token.LeftBrace:
			if depth == 0 {
				return false
			}
			depth++
		case token.RightBrace:
			depth--
		}
	}
}

func (p *parser) switchStatement(label string) ast.Stmt {
	statement := &ast.Switch{At: p.here(), Label: label}
	p.expect(token.Switch)
	p.withHeader(true, func() {
		statement.Init, statement.Value = p.initAndExpression()
	})
	p.expect(token.LeftBrace)
	p.withHeader(false, func() {
		p.inside(enclosing{label: label}, func() {
			hasDefault := false
			for !p.at(token.RightBrace) {
				clause := p.caseClause()
				if clause.Default && hasDefault {
					p.fail(clause.Pos(), "a switch can have only one default clause")
				}
				hasDefault = hasDefault || clause.Default
				statement.Cases = append(statement.Cases, clause)
			}
		})
	})
	p.expect(token.RightBrace)
	return statement
}

func (p *parser) caseClause() *ast.Case {
	clause := &ast.Case{At: p.here()}
	if p.accept(token.Default) {
		clause.Default = true
	} else {
		p.expect(token.Case)
		clause.Items = append(clause.Items, p.expressionOrRange())
		for p.accept(token.Comma) {
			clause.Items = append(clause.Items, p.expressionOrRange())
		}
	}
	p.expect(token.Colon)
	clause.Body = &ast.Block{At: p.here(), Statements: p.statementList()}
	return clause
}

func (p *parser) forStatement(label string) ast.Stmt {
	at := p.here()
	p.expect(token.For)

	// "for x in" and "for x, y in" can be recognized from the first tokens.
	if p.peek(1).Kind == token.In || p.peek(1).Kind == token.Comma && p.peek(3).Kind == token.In {
		loop := &ast.ForIn{At: at, Label: label}
		loop.Names = append(loop.Names, p.identifier())
		if p.accept(token.Comma) {
			loop.Names = append(loop.Names, p.identifier())
		}
		p.expect(token.In)
		p.withHeader(true, func() {
			loop.Value = p.expressionOrRange()
		})
		if _, isRange := loop.Value.(*ast.Range); isRange && len(loop.Names) > 1 {
			p.fail(loop.Names[1].Pos(), "a range gives only one value for each iteration")
		}
		loop.Body = p.loopBody(label)
		return loop
	}

	loop := &ast.For{At: at, Label: label}
	p.withHeader(true, func() { p.forClause(loop) })
	loop.Body = p.loopBody(label)
	return loop
}

// forClause parses "[ condition ]" or "[ init ] ; [ condition ] ; [ post ]".
func (p *parser) forClause(loop *ast.For) {
	if !p.headerStartsWithStatement() {
		if !p.at(token.LeftBrace) {
			loop.Condition = p.expression()
		}
		return
	}
	if !p.at(token.Semicolon) {
		loop.Init = p.simpleStatement()
	}
	p.expect(token.Semicolon)
	if !p.at(token.Semicolon) {
		loop.Condition = p.expression()
	}
	p.expect(token.Semicolon)
	if !p.at(token.LeftBrace) {
		loop.Post = p.simpleStatement()
		if decl, ok := loop.Post.(*ast.VarDecl); ok {
			p.fail(decl.Pos(), "cannot declare variables in the last part of a for statement")
		}
	}
}

func (p *parser) loopBody(label string) *ast.Block {
	var body *ast.Block
	p.inside(enclosing{label: label, isLoop: true}, func() {
		body = p.block()
	})
	return body
}

// inside calls parse for the content of a statement that break and continue
// can refer to.
func (p *parser) inside(statement enclosing, parse func()) {
	function := p.function
	function.enclosing = append(function.enclosing, statement)
	parse()
	function.enclosing = function.enclosing[:len(function.enclosing)-1]
}

func (p *parser) labeledStatement() ast.Stmt {
	label := p.expect(token.Ident)
	p.expect(token.Colon)
	for p.accept(token.Semicolon) {
	}
	for _, statement := range p.function.enclosing {
		if statement.label == label.Text {
			p.fail(label.Pos, "label %s is already used by an enclosing statement", label.Text)
		}
	}
	switch p.current().Kind {
	case token.For:
		return p.forStatement(label.Text)
	case token.Switch:
		return p.switchStatement(label.Text)
	}
	p.fail(label.Pos, "only for, switch and select statements can have a label")
	return nil
}

// jumpStatement parses break and continue, and checks that the statement they
// refer to exists.
func (p *parser) jumpStatement() ast.Stmt {
	at := p.here()
	keyword := p.advance().Kind
	isContinue := keyword == token.Continue
	label := ""
	if p.at(token.Ident) {
		label = p.advance().Text
	}

	found := false
	for _, statement := range p.function.enclosing {
		if label != "" && statement.label != label {
			continue
		}
		if label != "" && isContinue && !statement.isLoop {
			p.fail(at.Position, "%s is not the label of a loop", label)
		}
		found = found || statement.isLoop || !isContinue
	}
	switch {
	case !found && label != "":
		p.fail(at.Position, "no enclosing statement has the label %s", label)
	case !found && isContinue:
		p.fail(at.Position, "continue outside a loop")
	case !found:
		p.fail(at.Position, "break outside a loop or switch")
	}

	if isContinue {
		return &ast.Continue{At: at, Label: label}
	}
	return &ast.Break{At: at, Label: label}
}

func (p *parser) returnStatement() ast.Stmt {
	statement := &ast.Return{At: p.here()}
	p.expect(token.Return)
	if p.function.topLevel {
		p.fail(statement.Pos(), "return outside a function")
	}
	if !p.at(token.Semicolon) && !p.at(token.RightBrace) {
		statement.Values = p.expressionList()
		p.function.returnsValue = true
	}
	return statement
}

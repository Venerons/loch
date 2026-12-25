package parser

import (
	"path"
	"slices"
	"strings"

	"github.com/venerons/loch/internal/ast"
	"github.com/venerons/loch/internal/lexer"
	"github.com/venerons/loch/internal/token"
)

func (p *parser) statement() ast.Stmt {
	statement := p.anyStatement()
	if p.typeSwitch != nil {
		p.fail(*p.typeSwitch, "x.(type) can only be used in the header of a switch")
	}
	return statement
}

func (p *parser) anyStatement() ast.Stmt {
	start := p.current()
	switch start.Kind {
	case token.Export:
		return p.exportedDeclaration()
	case token.Var:
		return p.varDeclaration()
	case token.Fn:
		if p.peek(1).Kind == token.Ident {
			return p.functionDeclaration()
		}
		if p.atMethod() {
			return p.methodDeclaration()
		}
		// Otherwise it is a function literal, which is called immediately.
	case token.Type, token.Alias:
		return p.typeDeclaration()
	case token.LeftBrace:
		return p.block()
	case token.If:
		return p.ifStatement()
	case token.Switch:
		return p.switchStatement("")
	case token.Select:
		return p.selectStatement("")
	case token.For:
		return p.forStatement("")
	case token.Break, token.Continue:
		return p.jumpStatement()
	case token.Return:
		return p.returnStatement()
	case token.Yield:
		return p.yieldStatement()
	case token.Throw:
		p.advance()
		return &ast.Throw{At: ast.At{Position: start.Pos}, Value: p.expression()}
	case token.Try:
		return p.tryStatement()
	case token.Defer:
		return p.deferStatement()
	case token.Import:
		p.fail(start.Pos, "imports must come before everything else in the file")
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
	interactive := p.interactive
	p.interactive = false // expressions are only printed at the top level
	p.blockDepth++
	defer func() {
		p.interactive = interactive
		p.blockDepth--
	}()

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
	block.HasDefer = hasDefer(block.Statements)
	block.End = p.current().Pos
	p.expect(token.RightBrace)
	return block
}

func hasDefer(statements []ast.Stmt) bool {
	return slices.ContainsFunc(statements, func(statement ast.Stmt) bool {
		_, isDefer := statement.(*ast.Defer)
		return isDefer
	})
}

// importDeclaration parses "import spec" or "import ( specs )".
func (p *parser) importDeclaration() []*ast.Import {
	p.expect(token.Import)
	if !p.accept(token.LeftParen) {
		return []*ast.Import{p.importSpec()}
	}
	var imports []*ast.Import
	for !p.at(token.RightParen) {
		imports = append(imports, p.importSpec())
		if !p.at(token.RightParen) {
			p.expect(token.Semicolon)
		}
	}
	p.expect(token.RightParen)
	return imports
}

func (p *parser) importSpec() *ast.Import {
	name := ""
	if p.accept(token.Dot) {
		name = "."
	} else if p.at(token.Ident) {
		name = p.advance().Text
	}
	at := p.here()
	spec := &ast.Import{At: at, Name: name, Path: p.expect(token.String).Text}

	isFile := strings.HasPrefix(spec.Path, "./") || strings.HasPrefix(spec.Path, "../")
	switch {
	case !isFile && !spec.IsStandard():
		p.fail(at.Position, "the path of a module must begin with std/, ./ or ../")
	case strings.HasSuffix(spec.Path, ".loch"):
		p.fail(at.Position, "the extension .loch must be omitted")
	}
	if spec.Name == "" {
		spec.Name = path.Base(spec.Path)
		if !isName(spec.Name) {
			p.fail(at.Position, "%q cannot be the name of a module: write another name before the path", spec.Name)
		}
	}
	return spec
}

// isName reports whether a text would be read as an identifier.
func isName(text string) bool {
	tokens, err := lexer.Tokenize("", text)
	return err == nil && tokens[0].Kind == token.Ident && tokens[0].Text == text
}

// exportedDeclaration parses "export declaration".
func (p *parser) exportedDeclaration() ast.Stmt {
	export := p.expect(token.Export)
	if p.blockDepth > 0 {
		p.fail(export.Pos, "only declarations at the top level of a module can be exported")
	}
	start := p.current()
	if !slices.Contains([]token.Kind{token.Var, token.Type, token.Alias, token.Fn}, start.Kind) {
		p.fail(start.Pos, "expected a declaration after export, found %v", start)
	}
	declaration := p.anyStatement()
	switch n := declaration.(type) {
	case *ast.VarDecl:
		n.Exported = true
	case *ast.VarGroup:
		for _, decl := range n.Decls {
			decl.Exported = true
		}
	case *ast.TypeDecl:
		n.Exported = true
	case *ast.FunctionDecl:
		n.Exported = true
	case *ast.MethodDecl:
		p.fail(export.Pos, "methods are not exported: they can be used wherever their type is")
	default:
		p.fail(start.Pos, "expected a declaration after export")
	}
	return declaration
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
		p.mark(Annotation)
		decl.Type = p.typ()
	}
	if p.accept(token.Assign) {
		decl.Values = p.expressionList()
		p.checkCount(decl.At, len(decl.Names), decl.Values)
	}
	return decl
}

// checkCount verifies that there is a value for each variable. A single call
// may give several values, but how many is known only when it is executed. A
// type assertion can give two: see SPEC.md, "Type assertions".
func (p *parser) checkCount(at ast.At, variables int, values []ast.Expr) {
	if len(values) == 1 {
		switch values[0].(type) {
		case *ast.Call:
			return
		case *ast.TypeAssertion:
			if variables == 2 {
				return
			}
		}
	}
	if variables != len(values) {
		p.fail(at.Position, "cannot assign %d values to %d variables", len(values), variables)
	}
}

func (p *parser) functionDeclaration() ast.Stmt {
	p.expect(token.Fn)
	at := p.here()
	declaration := &ast.FunctionDecl{At: at, Name: p.expect(token.Ident).Text}
	if p.at(token.LeftBracket) {
		declaration.TypeParameters = p.typeParameters()
	}
	declaration.Function = p.functionRest(at, false)
	return declaration
}

// atMethod reports whether the "fn (" at the current position begins a method
// and not a function literal. In a method, the parentheses contain the receiver
// and are followed by a name and by other parentheses. There can be brackets
// between them: that is a mistake, but methodDeclaration explains it better.
func (p *parser) atMethod() bool {
	next := p.afterClosing(1, token.LeftParen, token.RightParen)
	if p.peek(next).Kind != token.Ident {
		return false
	}
	next++
	if p.peek(next).Kind == token.LeftBracket {
		next = p.afterClosing(next, token.LeftBracket, token.RightBracket)
	}
	return p.peek(next).Kind == token.LeftParen
}

// afterClosing returns the distance of the token that follows the bracket that
// closes the one at the given distance.
func (p *parser) afterClosing(start int, opening, closing token.Kind) int {
	depth := 0
	for n := start; ; n++ {
		switch p.peek(n).Kind {
		case token.EOF:
			return n
		case opening:
			depth++
		case closing:
			depth--
			if depth == 0 {
				return n + 1
			}
		}
	}
}

func (p *parser) methodDeclaration() ast.Stmt {
	p.mark(Function)
	start := p.expect(token.Fn).Pos
	if p.blockDepth > 0 {
		p.fail(start, "methods can only be declared at the top level of a module")
	}
	p.expect(token.LeftParen)
	receiver := ast.Parameter{At: p.here(), Name: p.expect(token.Ident).Text}
	receiver.Type = p.namedType()
	p.expect(token.RightParen)

	at := p.here()
	name := p.expect(token.Ident).Text
	if p.at(token.LeftBracket) {
		p.fail(p.current().Pos, "a method cannot have type parameters: use a function, which can also be called as x.%s(...)", name)
	}
	method := &ast.MethodDecl{At: at, Receiver: receiver, Name: name, Function: p.functionRest(at, false)}
	for _, parameter := range method.Function.Signature.Parameters {
		if parameter.Name == receiver.Name && receiver.Name != "_" {
			p.fail(parameter.Pos(), "the parameter %s has the same name as the receiver", parameter.Name)
		}
	}
	return method
}

// typeDeclaration parses "type name type" or "alias name = type", in which the
// name can be followed by type parameters.
func (p *parser) typeDeclaration() ast.Stmt {
	isAlias := p.advance().Kind == token.Alias
	decl := &ast.TypeDecl{At: p.here(), Name: p.expect(token.Ident).Text, Alias: isAlias}
	if p.at(token.LeftBracket) && p.peek(1).Kind != token.RightBracket {
		decl.TypeParameters = p.typeParameters()
	}
	if isAlias {
		p.expect(token.Assign)
	} else if p.at(token.Assign) {
		p.fail(p.current().Pos, "type creates a new type: to give another name to a type, use alias %s = ...", decl.Name)
	}
	p.mark(Annotation)
	decl.Type = p.typ()
	return decl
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
			update.Value, update.IsStep = &ast.IntLit{At: at, Value: 1}, true
		} else {
			update.Value = p.expression()
		}
		return update
	}

	isCall := false
	switch lastOfChain(left[0]).(type) {
	case *ast.Call, *ast.Spawn:
		isCall = true
	}
	if !isCall && !p.interactive || len(left) > 1 {
		// If the expression is followed by something unexpected, that is
		// probably the real mistake.
		if !p.at(token.Semicolon) && !p.at(token.RightBrace) && !p.at(token.EOF) {
			p.fail(p.current().Pos, "unexpected %v", p.current())
		}
		p.fail(start.Position, "this expression is not used: only calls can be statements")
	}
	return &ast.ExprStmt{At: start, Expr: left[0]}
}

// lastOfChain returns the last operation of an expression that contains "?.", such
// as the call in a?.b?.c(), or the expression itself.
func lastOfChain(expr ast.Expr) ast.Expr {
	for {
		chain, ok := expr.(*ast.OptionalChain)
		if !ok {
			return expr
		}
		expr = chain.Rest
	}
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
	case *ast.OptionalChain:
		p.fail(target.Pos(), "cannot assign to an expression that contains ?.: use an if")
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
// statements and expressions.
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
// block. What is inside parentheses, brackets, braces or interpolated strings is
// not considered: a function literal, for example, contains semicolons and
// blocks.
//
// The "{" of the block is the first one that is neither that of an interface
// type nor that of the body of a function literal.
func (p *parser) headerStartsWithStatement() bool {
	depth := 0
	inFunction := false // a function literal has begun, but not yet its body
	previous := token.EOF
	for n := 0; ; n++ {
		kind := p.peek(n).Kind
		switch kind {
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
		case token.Fn:
			if depth == 0 && !precedesType(previous) {
				inFunction = true
			}
		case token.LeftBrace:
			if depth == 0 && previous != token.Interface {
				if !inFunction {
					return false
				}
				inFunction = false
			}
			depth++
		case token.RightBrace:
			depth--
		}
		previous = kind
	}
}

// precedesType reports whether a "fn" that follows the given token, outside
// parentheses and brackets, begins a function type and not a function literal, as
// in "x is fn()", "x is ?fn()", "x is int | fn()", "x is []fn()" and in the result
// of "fn (a int) fn()".
func precedesType(kind token.Kind) bool {
	switch kind {
	case token.Is, token.Question, token.Pipe, token.RightBracket, token.RightParen:
		return true
	}
	return false
}

func (p *parser) switchStatement(label string) ast.Stmt {
	statement := &ast.Switch{At: p.here(), Label: label}
	p.expect(token.Switch)
	var name string // the variable of a type switch
	p.withHeader(true, func() {
		if p.headerStartsWithStatement() {
			if !p.at(token.Semicolon) {
				statement.Init = p.simpleStatement()
			}
			p.expect(token.Semicolon)
		}
		if p.at(token.Ident) && p.peek(1).Kind == token.Define {
			name = p.advance().Text
			p.advance()
		}
		if name != "" || !p.at(token.LeftBrace) {
			statement.Value = p.expression()
		}
	})
	if assertion, ok := statement.Value.(*ast.TypeAssertion); ok && assertion.Type == nil {
		p.typeSwitch = nil
		return p.typeSwitchRest(&ast.TypeSwitch{
			At: statement.At, Label: label, Init: statement.Init, Name: name, Value: assertion.Object,
		})
	}
	if name != "" {
		p.fail(statement.Value.Pos(), "expected x.(type) after :=, or a semicolon after the statement")
	}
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

// typeSwitchRest parses the clauses of a type switch.
func (p *parser) typeSwitchRest(statement *ast.TypeSwitch) ast.Stmt {
	p.expect(token.LeftBrace)
	p.withHeader(false, func() {
		p.inside(enclosing{label: statement.Label}, func() {
			hasDefault := false
			for !p.at(token.RightBrace) {
				clause := &ast.TypeCase{At: p.here()}
				if p.accept(token.Default) {
					if hasDefault {
						p.fail(clause.Pos(), "a switch can have only one default clause")
					}
					clause.Default, hasDefault = true, true
				} else {
					p.expect(token.Case)
					clause.Types = append(clause.Types, p.typ())
					for p.accept(token.Comma) {
						clause.Types = append(clause.Types, p.typ())
					}
				}
				clause.Body = p.clauseBody()
				statement.Cases = append(statement.Cases, clause)
			}
		})
	})
	p.expect(token.RightBrace)
	return statement
}

func (p *parser) selectStatement(label string) ast.Stmt {
	statement := &ast.Select{At: p.here(), Label: label}
	p.expect(token.Select)
	p.expect(token.LeftBrace)
	p.withHeader(false, func() {
		p.inside(enclosing{label: label}, func() {
			hasDefault := false
			for !p.at(token.RightBrace) {
				clause := p.selectCase()
				if clause.Default && hasDefault {
					p.fail(clause.Pos(), "a select can have only one default clause")
				}
				hasDefault = hasDefault || clause.Default
				statement.Cases = append(statement.Cases, clause)
			}
		})
	})
	p.expect(token.RightBrace)
	return statement
}

func (p *parser) selectCase() *ast.SelectCase {
	clause := &ast.SelectCase{At: p.here()}
	if p.accept(token.Default) {
		clause.Default = true
		clause.Body = p.clauseBody()
		return clause
	}
	p.expect(token.Case)
	if p.at(token.Ident) && p.peek(1).Kind == token.Define {
		clause.Name = p.advance().Text
		p.advance()
	}

	start := p.here()
	call, _ := p.expression().(*ast.Call)
	if call != nil && !call.Spread {
		operation, _ := call.Function.(*ast.Selector)
		switch {
		case operation == nil:
		case operation.Name == "receive" && len(call.Arguments) == 0:
			clause.Channel = operation.Object
		case operation.Name == "send" && len(call.Arguments) == 1:
			clause.Channel, clause.Value = operation.Object, call.Arguments[0]
		}
	}
	if clause.Channel == nil {
		p.fail(start.Position, "a case of select must be channel.send(value) or channel.receive()")
	}
	if clause.Value != nil && clause.Name != "" {
		p.fail(start.Position, "send does not return a value")
	}
	clause.Body = p.clauseBody()
	return clause
}

// clauseBody parses the colon and the statements of a clause.
func (p *parser) clauseBody() *ast.Block {
	p.expect(token.Colon)
	body := &ast.Block{At: p.here(), Statements: p.statementList()}
	body.HasDefer = hasDefer(body.Statements)
	return body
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
	clause.Body = p.clauseBody()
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
	case token.Select:
		return p.selectStatement(label.Text)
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
		p.fail(at.Position, "break outside a loop, switch or select")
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

func (p *parser) yieldStatement() ast.Stmt {
	statement := &ast.Yield{At: p.here()}
	p.expect(token.Yield)
	if p.function.topLevel {
		p.fail(statement.Pos(), "yield outside a function")
	}
	statement.Values = p.expressionList()
	if len(statement.Values) > 2 {
		p.fail(statement.Pos(), "yield produces one value or a pair of values, not %d", len(statement.Values))
	}
	if p.function.yields == 0 {
		p.function.yields = len(statement.Values)
	}
	return statement
}

func (p *parser) tryStatement() ast.Stmt {
	statement := &ast.Try{At: p.here()}
	p.expect(token.Try)
	statement.Body = p.block()
	if !p.at(token.Catch) {
		p.fail(p.current().Pos, "expected catch on the same line as the closing brace, found %v", p.current())
	}
	for p.at(token.Catch) {
		clause := &ast.Catch{At: p.here()}
		p.advance()
		if p.at(token.Ident) {
			clause.Name = p.advance().Text
			if !p.at(token.LeftBrace) {
				p.mark(Annotation)
				clause.Type = p.typ()
			}
		}
		clause.Body = p.block()
		statement.Catches = append(statement.Catches, clause)
	}
	return statement
}

func (p *parser) deferStatement() ast.Stmt {
	at := p.here()
	p.expect(token.Defer)
	return &ast.Defer{At: at, Call: p.callAfter("defer", p.expression())}
}

// callAfter verifies that the expression that follows a keyword is a call.
func (p *parser) callAfter(keyword string, expr ast.Expr) *ast.Call {
	if _, isChain := expr.(*ast.OptionalChain); isChain {
		p.fail(expr.Pos(), "the call after %s cannot depend on ?.: use an if", keyword)
	}
	call, ok := expr.(*ast.Call)
	if !ok {
		p.fail(expr.Pos(), "%s must be followed by a function call", keyword)
	}
	return call
}

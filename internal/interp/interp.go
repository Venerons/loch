// Package interp executes Loch programs by walking their syntax tree: each kind
// of statement and expression corresponds to a method that executes it, calling
// itself recursively for the nodes it contains.
//
// Programs are first verified by the package checker, but for now the types that
// it finds are not used here: type annotations are ignored, and every operation
// is verified when it is executed.
package interp

import (
	"fmt"
	"io"

	"github.com/venerons/loch/internal/ast"
	"github.com/venerons/loch/internal/loader"
	"github.com/venerons/loch/internal/token"
)

// maxCallDepth is the maximum number of nested function calls. Without a limit,
// a function that calls itself forever would exhaust the memory available to
// the interpreter, which Go does not allow to handle as an ordinary error.
const maxCallDepth = 10_000

// Interpreter executes programs.
type Interpreter struct {
	output   io.Writer
	universe *scope // the predeclared names
	session  *scope // the module of the interactive session, if there is one
	calls    []call // the functions being executed, from the outermost

	// standardModules contains the modules of the standard library. For now
	// there is only std/errors, which is closely tied to the interpreter.
	standardModules map[string]*Module
	modules         map[*loader.Module]*Module // the files already executed
}

// call is a call to a function written in Loch, or the import of a file.
type call struct {
	name string         // empty for imports
	pos  token.Position // of the call
}

// New creates an interpreter that writes the output of programs to output.
func New(output io.Writer) *Interpreter {
	in := &Interpreter{output: output, modules: make(map[*loader.Module]*Module)}
	in.universe = in.newUniverse()
	in.standardModules = map[string]*Module{"std/errors": in.newErrorsModule()}
	return in
}

// Run executes a program. The error it returns is an *Exception if it is an
// exception that the program has not caught, or a *token.Error if it is a
// mistake in the program found during the execution.
func (in *Interpreter) Run(main *loader.Module) error {
	return in.runModule(main, newScope(in.universe))
}

// RunEntry executes an entry of the interactive session. All the entries belong
// to the same module. The values of expressions are printed.
func (in *Interpreter) RunEntry(entry *loader.Module) error {
	if in.session == nil {
		in.session = newScope(in.universe)
		in.session.redeclarable = true
	}
	return in.runModule(entry, in.session)
}

func (in *Interpreter) runModule(module *loader.Module, s *scope) (err error) {
	defer func() {
		if r := recover(); r != nil {
			mistake, ok := r.(*token.Error)
			if !ok {
				panic(r) // a bug in the interpreter
			}
			err = mistake
		}
	}()

	in.calls = nil
	thrown := in.attempt(func() { in.executeModule(module, s) })
	if thrown != nil {
		in.describe(thrown)
		return thrown
	}
	return nil
}

// declareAll declares the types, methods and functions of a module, which are
// visible everywhere in it, also before their declaration.
func (in *Interpreter) declareAll(statements []ast.Stmt, module *scope) {
	var types []*ast.TypeDecl
	for _, statement := range statements {
		if decl, ok := statement.(*ast.TypeDecl); ok {
			types = append(types, decl)
		}
	}
	in.declareTypes(types, module)

	for _, statement := range statements {
		switch n := statement.(type) {
		case *ast.FunctionDecl:
			in.declareFunction(n, module)
		case *ast.MethodDecl:
			in.declareMethod(n, module)
		}
	}
}

// outcome tells how the execution of a statement ended, so that the enclosing
// statements know whether to go on. The zero value means that the statement
// reached its end.
type outcome struct {
	kind   outcomeKind
	label  string  // for break and continue; may be empty
	values []Value // for return
}

type outcomeKind uint8

const (
	completed outcomeKind = iota
	broken                // break
	continued             // continue
	returned              // return
)

// refersTo reports whether a break or continue is directed to the statement
// with the given label.
func (o outcome) refersTo(label string) bool {
	return o.label == "" || o.label == label
}

func (in *Interpreter) execute(statement ast.Stmt, s *scope) outcome {
	switch n := statement.(type) {
	case *ast.VarDecl:
		in.declareVariables(n, s)
	case *ast.VarGroup:
		for _, declaration := range n.Decls {
			in.declareVariables(declaration, s)
		}
	case *ast.FunctionDecl:
		// Those at the top level have already been declared by declareAll.
		if s.parent != in.universe {
			in.declareFunction(n, s)
		}
	case *ast.TypeDecl:
		if s.parent != in.universe {
			in.declareTypes([]*ast.TypeDecl{n}, s)
		}
	case *ast.ExprStmt:
		in.executeExpression(n, s)
	case *ast.Assignment:
		in.assign(n, s)
	case *ast.Update:
		target := in.place(n.Target, s)
		current := target.get()
		target.set(binaryOperation(n.Pos(), n.Operator, current, in.evaluate(n.Value, s)))
	case *ast.Block:
		return in.executeBlock(n, newScope(s))
	case *ast.If:
		return in.executeIf(n, s)
	case *ast.Switch:
		return in.executeSwitch(n, s)
	case *ast.TypeSwitch:
		return in.executeTypeSwitch(n, s)
	case *ast.For:
		return in.executeFor(n, s)
	case *ast.ForIn:
		return in.executeForIn(n, s)
	case *ast.Break:
		return outcome{kind: broken, label: n.Label}
	case *ast.Continue:
		return outcome{kind: continued, label: n.Label}
	case *ast.Return:
		return outcome{kind: returned, values: in.evaluateList(n.Values, s)}
	case *ast.Throw:
		value := in.evaluate(n.Value, s)
		if !hasType(value, errorInterface) {
			throw(n.Pos(), typeError, "cannot throw %s: it is not an error", value.typeName())
		}
		throwValue(n.Pos(), value)
	case *ast.Try:
		return in.executeTry(n, s)
	case *ast.Defer:
		// The function and its arguments are evaluated now, but the call
		// happens when the block ends.
		function, arguments := in.prepareCall(n.Call, s)
		s.deferred = append(s.deferred, func() { in.invoke(n.Call.Pos(), function, arguments) })
	}
	return outcome{}
}

// executeExpression executes an expression used as a statement, discarding its
// value. In the interactive session, the value is printed instead.
func (in *Interpreter) executeExpression(n *ast.ExprStmt, s *scope) {
	var values []Value
	if call, isCall := n.Expr.(*ast.Call); isCall {
		values = in.call(call, s)
	} else {
		values = []Value{in.evaluate(n.Expr, s)}
	}
	if s == in.session {
		for _, value := range values {
			fmt.Fprintln(in.output, toLiteral(value))
		}
	}
}

// executeBlock executes the statements of a block in the given scope, which
// the caller has created for the block.
func (in *Interpreter) executeBlock(block *ast.Block, s *scope) outcome {
	return in.executeStatements(block.Statements, block.HasDefer, s)
}

func (in *Interpreter) executeStatements(statements []ast.Stmt, hasDefer bool, s *scope) outcome {
	if hasDefer {
		// The statements are executed by the recursive call, and the deferred
		// calls after it. Most blocks do not need this extra work.
		return in.withDeferred(s, func() outcome {
			return in.executeStatements(statements, false, s)
		})
	}
	for _, statement := range statements {
		if o := in.execute(statement, s); o.kind != completed {
			return o
		}
	}
	return outcome{}
}

// withDeferred executes the body of a block, then the calls deferred by it, the
// last one first. It does so also if the body throws an exception, which
// continues to propagate afterwards. An exception thrown by a deferred call
// replaces the previous one, and does not prevent the other calls.
func (in *Interpreter) withDeferred(s *scope, body func() outcome) outcome {
	var o outcome
	thrown := in.attempt(func() { o = body() })
	for len(s.deferred) > 0 {
		last := len(s.deferred) - 1
		deferred := s.deferred[last]
		s.deferred = s.deferred[:last]
		if err := in.attempt(deferred); err != nil {
			thrown = err
		}
	}
	if thrown != nil {
		panic(thrown)
	}
	return o
}

func (in *Interpreter) executeTry(n *ast.Try, s *scope) outcome {
	var o outcome
	thrown := in.attempt(func() { o = in.execute(n.Body, s) })
	if thrown == nil {
		return o
	}
	for _, clause := range n.Catches {
		if clause.Type != nil && !in.catches(clause.Type, thrown.value, s) {
			continue
		}
		clauseScope := newScope(s)
		if clause.Name != "" {
			clauseScope.declare(clause.Name, variable{value: thrown.value})
		}
		return in.execute(clause.Body, clauseScope)
	}
	panic(thrown)
}

// catches reports whether a catch clause for the given type accepts an error.
func (in *Interpreter) catches(typ ast.Type, err Value, s *scope) bool {
	t := in.resolve(typ, s)
	if t.kind != KindInterface && !implements(t, errorInterface) {
		fail(typ.Pos(), "%v is not a type of error", t)
	}
	return hasType(err, t)
}

func (in *Interpreter) declareVariables(n *ast.VarDecl, s *scope) {
	values := make([]Value, len(n.Names)) // nil, if there are no initial values
	if n.Values != nil {
		values = in.evaluateExactly(len(n.Names), n.Pos(), n.Values, s)
	}

	anyNew := false
	for i, name := range n.Names {
		// A short declaration may include variables that already exist, if at
		// least one is new: those are simply assigned.
		if n.Short && s.declares(name.Name) {
			assignVariable(name, s, values[i])
			continue
		}
		in.checkNew(name.Pos(), name.Name, s)
		s.declare(name.Name, variable{value: values[i]})
		anyNew = anyNew || name.Name != "_"
	}
	if n.Short && !anyNew {
		fail(n.Pos(), "no new variables on the left of :=")
	}
}

func (in *Interpreter) declareFunction(n *ast.FunctionDecl, s *scope) {
	in.checkNew(n.Pos(), n.Name, s)
	function := newFunction(n.Name, n.Function, s)
	s.declare(n.Name, variable{value: functionValue(function), constant: true})
}

func (in *Interpreter) checkNew(pos token.Position, name string, s *scope) {
	if s.declares(name) && !s.redeclarable {
		fail(pos, "%s is already declared in this block", name)
	}
}

func (in *Interpreter) assign(n *ast.Assignment, s *scope) {
	// All the values are evaluated before any assignment, so that
	// "a, b = b, a" exchanges the variables.
	var targets []place
	for _, target := range n.Targets {
		targets = append(targets, in.place(target, s))
	}
	values := in.evaluateExactly(len(targets), n.Pos(), n.Values, s)
	for i, target := range targets {
		target.set(values[i])
	}
}

// place is something that can be assigned to: a variable, an element of an
// array or an entry of a map. The expressions it is made of, such as a and i in
// a[i], are evaluated only once, when the place is created.
type place struct {
	get func() Value
	set func(Value)
}

func (in *Interpreter) place(target ast.Expr, s *scope) place {
	switch n := target.(type) {
	case *ast.Selector:
		object := in.evaluate(n.Object, s)
		return place{
			get: func() Value { return member(n.Pos(), object, n.Name) },
			set: func(v Value) { setMember(n.Pos(), object, n.Name, v) },
		}
	case *ast.Index:
		object := in.evaluate(n.Object, s)
		key := in.evaluate(n.Key, s)
		return place{
			get: func() Value { return getIndex(n.Pos(), object, key) },
			set: func(v Value) { setIndex(n.Pos(), object, key, v) },
		}
	default:
		name := target.(*ast.Ident) // the parser accepts nothing else
		return place{
			get: func() Value { return in.evaluate(name, s) },
			set: func(v Value) { assignVariable(name, s, v) },
		}
	}
}

func assignVariable(name *ast.Ident, s *scope, value Value) {
	if name.Name == "_" {
		return
	}
	v := s.lookup(name.Name)
	if v == nil {
		fail(name.Pos(), "undefined: %s", name.Name)
	}
	if s.isImported(name.Name) {
		fail(name.Pos(), "cannot assign to %s: it belongs to another module", name.Name)
	}
	if v.constant {
		fail(name.Pos(), "cannot assign to %s: it is not a variable", name.Name)
	}
	v.value = value
}

// condition evaluates an expression that must be a bool.
func (in *Interpreter) condition(expr ast.Expr, s *scope) bool {
	value := in.evaluate(expr, s)
	if value.kind() != KindBool {
		throw(expr.Pos(), typeError, "a condition must be a bool, not %s", value.typeName())
	}
	return value.asBool()
}

func (in *Interpreter) executeIf(n *ast.If, s *scope) outcome {
	s = newScope(s) // for the variables declared by Init
	if n.Init != nil {
		in.execute(n.Init, s)
	}
	switch {
	case in.condition(n.Condition, s):
		return in.execute(n.Then, s)
	case n.Else != nil:
		return in.execute(n.Else, s)
	}
	return outcome{}
}

func (in *Interpreter) executeSwitch(n *ast.Switch, s *scope) outcome {
	s = newScope(s)
	if n.Init != nil {
		in.execute(n.Init, s)
	}
	var value Value
	if n.Value != nil {
		value = in.evaluate(n.Value, s)
	}

	// The default clause can be anywhere, but it is considered last.
	var chosen *ast.Case
	for _, clause := range n.Cases {
		if clause.Default {
			chosen = clause
		} else if in.matches(n, clause, value, s) {
			chosen = clause
			break
		}
	}
	if chosen == nil {
		return outcome{}
	}

	return in.executeClause(chosen.Body, n.Label, s)
}

// executeClause executes the chosen clause of a switch with the given label.
func (in *Interpreter) executeClause(body *ast.Block, label string, s *scope) outcome {
	o := in.execute(body, s)
	if o.kind == broken && o.refersTo(label) {
		return outcome{}
	}
	return o
}

func (in *Interpreter) executeTypeSwitch(n *ast.TypeSwitch, s *scope) outcome {
	s = newScope(s)
	if n.Init != nil {
		in.execute(n.Init, s)
	}
	value := in.evaluate(n.Value, s)

	var chosen *ast.TypeCase
	for _, clause := range n.Cases {
		if clause.Default {
			chosen = clause
		} else if in.matchesType(clause, value, s) {
			chosen = clause
			break
		}
	}
	if chosen == nil {
		return outcome{}
	}
	if n.Name != "" {
		s.declare(n.Name, variable{value: value})
	}
	return in.executeClause(chosen.Body, n.Label, s)
}

func (in *Interpreter) matchesType(clause *ast.TypeCase, value Value, s *scope) bool {
	for _, typ := range clause.Types {
		if named, ok := typ.(*ast.NamedType); ok && named.Module == "" && named.Name == "nil" {
			if value.isNil() {
				return true
			}
			continue
		}
		if hasType(value, in.resolve(typ, s)) {
			return true
		}
	}
	return false
}

// matches reports whether one of the items of a clause matches the value.
func (in *Interpreter) matches(n *ast.Switch, clause *ast.Case, value Value, s *scope) bool {
	for _, item := range clause.Items {
		var matched bool
		if r, isRange := item.(*ast.Range); isRange {
			low, high := in.evaluateRange(r, s)
			matched = inRange(value, low, high)
		} else if n.Value == nil {
			matched = in.condition(item, s)
		} else {
			matched = equal(item.Pos(), value, in.evaluate(item, s))
		}
		if matched {
			return true
		}
	}
	return false
}

func (in *Interpreter) executeFor(n *ast.For, s *scope) outcome {
	s = newScope(s)
	if n.Init != nil {
		in.execute(n.Init, s)
	}
	for n.Condition == nil || in.condition(n.Condition, s) {
		if o, stop := in.executeBody(n.Body, n.Label, s); stop {
			return o
		}
		// Each iteration has its own variables, so that the closures created
		// by the body keep the values of their iteration. The next iteration
		// starts from a copy of the current values.
		s = s.copy()
		if n.Post != nil {
			in.execute(n.Post, s)
		}
	}
	return outcome{}
}

// executeBody executes an iteration of the loop with the given label. If stop
// is true the loop must end, with the returned outcome.
func (in *Interpreter) executeBody(body *ast.Block, label string, s *scope) (o outcome, stop bool) {
	o = in.execute(body, s)
	switch {
	case o.kind == completed, o.kind == continued && o.refersTo(label):
		return outcome{}, false
	case o.kind == broken && o.refersTo(label):
		return outcome{}, true
	}
	// A return, or a jump to an enclosing statement.
	return o, true
}

func (in *Interpreter) executeForIn(n *ast.ForIn, s *scope) outcome {
	var result outcome

	// iterate executes the body once. A loop with one variable takes the
	// value called single, one with two variables takes the pair. It returns
	// false if the loop must end.
	iterate := func(single, first, second Value) bool {
		iteration := newScope(s) // new variables for each iteration
		if len(n.Names) == 1 {
			iteration.declare(n.Names[0].Name, variable{value: single})
		} else {
			iteration.declare(n.Names[0].Name, variable{value: first})
			in.checkNew(n.Names[1].Pos(), n.Names[1].Name, iteration)
			iteration.declare(n.Names[1].Name, variable{value: second})
		}
		o, stop := in.executeBody(n.Body, n.Label, iteration)
		result = o
		return !stop
	}

	if r, isRange := n.Value.(*ast.Range); isRange {
		low, high := in.evaluateRange(r, s)
		for i := low; i <= high; i++ {
			// The second test prevents i from wrapping around, and the loop
			// from never ending, when high is the largest int.
			if !iterate(intValue(i), nilValue, nilValue) || i == high {
				break
			}
		}
		return result
	}

	value := in.evaluate(n.Value, s)
	switch value.kind() {
	case KindArray:
		// The length is read at each iteration, because the body may change it.
		array := value.asArray()
		for i := 0; i < len(array.elements); i++ {
			element := array.elements[i]
			if !iterate(element, intValue(int64(i)), element) {
				break
			}
		}
	case KindString:
		str := value.asString()
		for i := 0; i < len(str); {
			char := firstCharacter(str[i:])
			if !iterate(stringValue(char), intValue(int64(i)), stringValue(char)) {
				break
			}
			i += len(char)
		}
	case KindMap:
		m := value.asMap()
		for entry := m.first(); entry != nil; entry = m.after(entry) {
			if !iterate(entry.key, entry.key, entry.value) {
				break
			}
		}
	case KindNil:
		throw(n.Value.Pos(), nilError, "cannot iterate over nil")
	default:
		throw(n.Value.Pos(), typeError, "cannot iterate over %s", value.typeName())
	}
	return result
}

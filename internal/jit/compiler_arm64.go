//go:build darwin || linux

package jit

import (
	"fmt"
	"math/bits"
	"slices"

	"github.com/venerons/loch/internal/ast"
	"github.com/venerons/loch/internal/token"
	"github.com/venerons/loch/internal/types"
)

// intRegisters and floatRegisters contain the variables of a function. A function
// that needs more of them is not compiled. They keep their values during a call,
// because each function saves on the stack those that it uses.
var (
	intRegisters   = []register{19, 20, 21, 22, 23, 24, 25, 27, 10, 11, 12, 13}
	floatRegisters = []register{46, 47, 48, 49, 50, 51, 52, 53, 54, 55, 56, 57, 58, 59, 60, 61}
)

// maxFrameSize is the most stack that a call can use: the return address, the
// variables, and the temporary values, each of which takes 16 bytes.
const maxFrameSize = 16 + 96 + 128 + 16*(lastTemporary+1)

// compiler translates a function and those that it calls, directly or not.
type compiler struct {
	assembler
	layout Layout
	poolOf func(t *types.Type) int     // see Machine.pools
	labels map[*ast.FunctionLit]*label // the beginning of each function
	queue  []*Function                 // those still to be compiled

	pause    *label // the common code that suspends the execution
	grow     *label // the same, but Go must also enlarge an array
	create   *label // or create other structs
	giveUp   *label
	overflow *label // returns from a function that has just been called
	leave    *label // returns to Go: the status is in scratch

	points map[int]callPoint // the calls, by the index of the instruction that follows

	// facts contains what is only known after translating a function, or the loop,
	// whose key is nil. The first of the two translations only finds it.
	facts         map[*ast.FunctionLit]*facts
	loopVariables []*place // the variables declared outside the loop, in the second translation
	precise       bool     // the code modifies objects: see the description of the package

	// For the function or the loop being compiled. A loop has no Literal.
	function  *Function
	variables map[variable]*place
	outside   []*place      // the variables declared outside the loop being compiled
	free      [2][]register // the registers still available, for int and float
	saved     [2]int        // how many of them the function saves
	fixed     []register    // the variables of the enclosing loops on a range
	arrays    []register    // those on which the enclosing loops iterate
	loops     []loop
	live      []temporaryValue // those to be used after the current expression
	slow      []slowPath

	// See the description of the package about errors.
	scope    []*place // the variables declared by the blocks being compiled
	node     ast.Node // what the interpreter must execute in case of error
	failure  *label   // where to jump then, or nil if it has not been used yet
	modified bool     // node has already called a function that modifies objects
	failures []failurePoint
	stubs    []failureStub // those of the function being compiled
}

type facts struct {
	saved    [2]int // the registers to be saved: see compiler.saved
	modifies bool   // it modifies objects, directly or not
	calls    []*ast.FunctionLit
}

// failureStub is the code that describes an error to Go, or a call to a function
// that has failed.
type failureStub struct {
	start  *label
	point  int     // an index of compiler.failures
	places []place // copies, because declare can change them
}

// variable identifies a variable of a function. Two variables of different blocks
// can have the same index, but if one is a float they need different registers.
type variable struct {
	index   int
	isFloat bool
}

// place is where a variable is.
type place struct {
	Variable
	register register
	assigned bool
	ready    bool // the declaration has been executed, and the block has not ended
}

type loop struct {
	label                 string
	breakTo, continueWith *label
}

// slowPath is code that is rarely executed, and is far from the rest. It suspends
// the execution, and preserves some registers in the meantime.
type slowPath struct {
	start, resume *label
	reason        *label // compiler.pause, compiler.grow for the array in kept[0], or compiler.create
	pool          int    // for compiler.create
	kept          []temporaryValue
	point         callPoint
}

func fail(format string, arguments ...any) { panic(unsupported(fmt.Sprintf(format, arguments...))) }

// Compile translates a function to machine code, unless it has less than the given
// number of instructions, including those of the functions that it calls.
func (m *Machine) Compile(f *Function, minInstructions int) (*Code, []uint32, error) {
	return m.translate(func(c *compiler) *Code {
		c.check(f)
		c.begin()
		code := &Code{Parameters: f.parameters()}
		for i, t := range code.Parameters {
			c.read(temporary(i, t), contextPointer, contextValues+8*uint32(i))
		}
		c.callAt(c.labelOf(f), c.callPoint(nil))
		failed := newLabel()
		if c.precise {
			c.jumpIfZero(fuel, failed)
		}
		if results := f.Literal.Static.Results; len(results) > 0 {
			code.Result = results[0]
			c.result(0, temporary(0, code.Result))
		}
		c.end()
		c.bind(failed)
		c.read(scratch, contextPointer, contextStatus)
		c.jump(c.leave)
		common := len(c.code)
		c.compileQueue()
		if count := len(c.code) - common; count < minInstructions {
			fail("it only has %d instructions", count)
		}
		return code
	})
}

// CompileLoop translates a loop to machine code. Its variables stay in registers,
// also those declared outside, which are read before the loop and written after it.
func (m *Machine) CompileLoop(l *Loop) (*Code, []uint32, error) {
	return m.translate(func(c *compiler) *Code {
		c.function = &Function{Callee: l.Function.Callee, Method: l.Function.Method}
		c.reset()
		c.begin()
		state := c.state(l)
		for i, r := range state {
			c.read(r, contextPointer, contextValues+8*uint32(i))
		}
		code := &Code{}
		for _, v := range c.loopVariables {
			offset := contextValues + 8*uint32(len(state)+len(code.Inputs))
			c.read(c.registerOf(v.Index, v.Type), contextPointer, offset)
			code.Inputs = append(code.Inputs, v.Variable)
		}
		c.remaining(l, state)
		c.loopVariables = c.outside
		for _, v := range c.outside {
			if v.assigned {
				c.result(len(code.Outputs), v.register)
				code.Outputs = append(code.Outputs, v.Variable)
			}
		}
		c.end()
		c.slowPaths()
		c.compileQueue()
		return code
	})
}

// translate calls a function that translates a program twice. Some facts are only
// known at the end of the first translation, which is discarded.
func (m *Machine) translate(build func(c *compiler) *Code) (code *Code, instructions []uint32, err error) {
	defer recoverUnsupported(&err)
	first := m.newCompiler()
	build(first)
	c := m.newCompiler()
	c.facts, c.loopVariables, c.precise = first.facts, first.loopVariables, first.findModifiers()
	code = build(c)
	code.failures = c.failures
	if code.entry, err = m.install(c.code); err != nil {
		return nil, nil, err
	}
	code.Size = len(c.code) * 4
	for i, point := range c.points {
		m.points[code.entry+uintptr(i)*4] = point
	}
	return code, c.code, nil
}

func (m *Machine) newCompiler() *compiler {
	return &compiler{
		layout: m.layout, poolOf: m.poolOf, labels: make(map[*ast.FunctionLit]*label), facts: make(map[*ast.FunctionLit]*facts),
		points: make(map[int]callPoint),
		pause:  newLabel(), grow: newLabel(), create: newLabel(), giveUp: newLabel(), overflow: newLabel(), leave: newLabel(),
	}
}

// findModifiers finds the functions that modify objects because they call others that
// do, and reports whether there are some that modify objects.
func (c *compiler) findModifiers() bool {
	found := false
	for changed := true; changed; {
		changed = false
		for _, f := range c.facts {
			found = found || f.modifies
			if !f.modifies && slices.ContainsFunc(f.calls, func(l *ast.FunctionLit) bool { return c.facts[l].modifies }) {
				f.modifies, changed = true, true
			}
		}
	}
	return found
}

// current returns the facts about the function being compiled, or the loop.
func (c *compiler) current() *facts {
	f := c.facts[c.function.Literal]
	if f == nil {
		f = &facts{}
		c.facts[c.function.Literal] = f
	}
	return f
}

func recoverUnsupported(err *error) {
	if r := recover(); r != nil {
		reason, ok := r.(unsupported)
		if !ok {
			panic(r)
		}
		*err = reason
	}
}

// compileQueue compiles the functions that are called, directly or not.
func (c *compiler) compileQueue() {
	for len(c.queue) > 0 {
		next := c.queue[0]
		c.queue = c.queue[1:]
		c.compile(next)
	}
}

// labelOf returns the label of a function, which will be compiled if it has not
// been already.
func (c *compiler) labelOf(f *Function) *label {
	l := c.labels[f.Literal]
	if l == nil {
		l = newLabel()
		c.labels[f.Literal] = l
		c.queue = append(c.queue, f)
	}
	return l
}

// begin emits the first instructions, which the function enter calls.
func (c *compiler) begin() {
	c.write(linkRegister, contextPointer, contextReturnTo)
	c.read(depthLeft, contextPointer, contextDepth)
	c.read(fuel, contextPointer, contextFuel)
}

// end emits the code that returns to the function enter, with the results already
// in the context.
func (c *compiler) end() {
	c.load(scratch, finished)

	c.bind(c.leave)
	c.write(scratch, contextPointer, contextStatus)
	c.read(scratch, contextPointer, contextGoStack)
	c.constant(opAddConstant, stackPointer, scratch, 0)
	c.read(linkRegister, contextPointer, contextReturnTo)
	c.ret()

	c.bind(c.giveUp)
	c.load(scratch, gaveUp)
	c.jump(c.leave)

	c.bind(c.overflow)
	c.load(scratch, overflow)
	c.write(scratch, contextPointer, contextStatus)
	c.load(fuel, 0)
	c.ret()

	c.suspend(c.pause, paused)
	c.suspend(c.grow, growing)
	c.suspend(c.create, creating)
}

// suspend emits code that is called like a function, and returns to its caller when
// the execution resumes, with a new return address towards Go. The temporary
// registers are not preserved.
func (c *compiler) suspend(start *label, status uint64) {
	c.bind(start)
	c.push(framePointer, linkRegister)
	c.save(len(intRegisters), len(floatRegisters))
	c.write(depthLeft, contextPointer, contextDepth)
	c.write(fuel, contextPointer, contextFuel)
	c.constant(opAddConstant, scratch, stackPointer, 0)
	c.write(scratch, contextPointer, contextNativeStack)
	c.address(scratch, 4) // the instruction after the jump
	c.write(scratch, contextPointer, contextPC)
	c.load(scratch, status)
	c.jump(c.leave)
	c.write(linkRegister, contextPointer, contextReturnTo)
	c.read(depthLeft, contextPointer, contextDepth)
	c.read(fuel, contextPointer, contextFuel)
	c.restore(len(intRegisters), len(floatRegisters))
	c.pop(framePointer, linkRegister)
	c.ret()
}

// save puts the first registers of the two groups on the stack, and restore does
// the opposite.
func (c *compiler) save(ints, floats int) {
	for i := 0; i < ints; i += 2 {
		c.push(intRegisters[i], intRegisters[i+1])
	}
	for i := 0; i < floats; i += 2 {
		c.push(floatRegisters[i], floatRegisters[i+1])
	}
}

func (c *compiler) restore(ints, floats int) {
	for i := (floats+1)/2*2 - 2; i >= 0; i -= 2 {
		c.pop(floatRegisters[i], floatRegisters[i+1])
	}
	for i := (ints+1)/2*2 - 2; i >= 0; i -= 2 {
		c.pop(intRegisters[i], intRegisters[i+1])
	}
}

// check verifies that a function has a form that can be compiled.
func (c *compiler) check(f *Function) {
	l, parameters := f.Literal, f.parameters()
	switch {
	case l.Body == nil || l.Yields > 0 || l.Frame.HasCells || len(l.Captured) > 0:
		fail("it captures variables, is an iterator or is implemented in Go")
	case len(l.Static.Results) > 1:
		fail("it has many results")
	case l.Static.Variadic || len(parameters) != len(l.Parameters) || len(parameters) > maxParameters:
		fail("its parameters")
	}
	for _, t := range parameters {
		if !Supports(t) {
			fail("a parameter of type %v", t)
		}
	}
	for _, t := range l.Static.Results {
		if !Supports(t) {
			fail("a result of type %v", t)
		}
	}
}

func (c *compiler) compile(f *Function) {
	c.function = f
	c.saved = c.current().saved
	c.bind(c.labels[f.Literal])
	c.reset()
	if c.precise {
		c.jumpIfZero(depthLeft, c.overflow)
	} else {
		c.jumpIfZero(depthLeft, c.giveUp)
	}
	c.push(framePointer, linkRegister)
	c.constant(opAddConstant, framePointer, stackPointer, 0)
	c.save(c.saved[0], c.saved[1])
	c.constant(opSubConstant, depthLeft, depthLeft, 1)
	for i, t := range f.parameters() {
		c.move(c.declare(i, t).register, temporary(i, t))
		c.scope[i].ready = true
	}
	c.useFuel()
	c.block(f.Literal.Body)
	if len(f.Literal.Static.Results) == 0 {
		c.returnToCaller()
	} else {
		c.jump(c.giveUp) // never executed: the checker requires a return statement
	}
	c.slowPaths()
	c.current().saved = c.saved
}

func (c *compiler) returnToCaller() {
	c.constant(opAddConstant, depthLeft, depthLeft, 1)
	c.restore(c.saved[0], c.saved[1])
	c.pop(framePointer, linkRegister)
	c.ret()
}

// reset prepares the compiler for a function or a loop.
func (c *compiler) reset() {
	c.variables, c.outside = make(map[variable]*place), nil
	c.free = [2][]register{intRegisters, floatRegisters}
	c.loops, c.live, c.slow, c.fixed, c.arrays, c.scope = nil, nil, nil, nil, nil, nil
}

// result writes a result of the call in the context.
func (c *compiler) result(i int, r register) {
	c.write(r, contextPointer, contextValues+8*uint32(i))
}

// evaluating must be called before translating something that can fail. If an error
// happens, the interpreter will execute the given node. It must have no side
// effects before the last check.
func (c *compiler) evaluating(node ast.Node) { c.node, c.failure, c.modified = node, nil, false }

// onError returns the label to jump to in case of error.
func (c *compiler) onError() *label {
	if !c.precise {
		return c.giveUp
	}
	if c.modified {
		fail("an operation that can fail after a call that modifies objects")
	}
	if c.failure == nil {
		c.failure = c.stub(failurePoint{node: c.node}, true)
	}
	return c.failure
}

// stub returns the label of the code that describes an error to Go, including the
// values of the variables if they are necessary.
func (c *compiler) stub(point failurePoint, withVariables bool) *label {
	s := failureStub{start: newLabel(), point: len(c.failures)}
	if withVariables {
		for _, v := range slices.Concat(c.outside, c.scope) {
			if v.ready && v.Index >= 0 { // the others are not known to the interpreter: see presentIndex
				s.places = append(s.places, *v)
				point.variables = append(point.variables, v.Variable)
			}
		}
	}
	c.failures, c.stubs = append(c.failures, point), append(c.stubs, s)
	return s.start
}

// endScope must be called at the end of a block, with the variables that existed
// before it.
func (c *compiler) endScope(outer int) {
	for _, v := range c.scope[outer:] {
		v.ready = false // its register, or its place in the frame, can have another use
	}
	c.scope = c.scope[:outer]
}

func (c *compiler) slowPaths() {
	for _, s := range c.slow {
		c.bind(s.start)
		for _, v := range s.kept {
			c.push(v.register, v.register)
		}
		switch s.reason {
		case c.grow:
			c.result(0, s.kept[0].register)
		case c.create:
			c.load(scratch, uint64(s.pool))
			c.result(0, scratch)
		}
		c.callAt(s.reason, s.point)
		c.recover(s.kept)
		c.jump(s.resume)
	}
	c.slow = nil
	c.failureStubs()
}

func (c *compiler) failureStubs() {
	isLoop, unwind := c.function.Literal == nil, newLabel()
	for _, s := range c.stubs {
		c.bind(s.start)
		offset := uint32(contextValues)
		if c.failures[s.point].callee == nil {
			c.load(scratch, uint64(failed+s.point))
			c.write(scratch, contextPointer, contextStatus)
		} else {
			offset = contextOuter
			c.read(scratch, contextPointer, contextTrace)
			c.load(scratch2, uint64(s.point))
			c.write(scratch2, scratch, 0)
			c.constant(opAddConstant, scratch, scratch, 8)
			c.write(scratch, contextPointer, contextTrace)
		}
		for i, v := range s.places {
			c.write(v.register, contextPointer, offset+8*uint32(i))
		}
		if isLoop {
			c.read(scratch, contextPointer, contextStatus)
			c.jump(c.leave)
		} else {
			c.jump(unwind)
		}
	}
	if len(c.stubs) > 0 && !isLoop {
		// Return to the caller, which knows from the fuel that something is wrong.
		// There can be temporary values on the stack, above the saved registers.
		c.bind(unwind)
		size := 16 * uint32((c.saved[0]+1)/2+(c.saved[1]+1)/2)
		c.constant(opSubConstant, stackPointer, framePointer, size)
		c.load(fuel, 0)
		c.returnToCaller()
	}
	c.stubs = nil
}

// temporary returns the register for a temporary value of the given type. The first
// ones contain the arguments of a call, and then its result.
func temporary(i int, t *types.Type) register {
	if t == types.FloatType {
		return firstFloat + register(i)
	}
	return register(i)
}

// registerOf returns the register of a variable, given its index and type. If the
// variable has not been declared, it is outside the loop being compiled.
func (c *compiler) registerOf(index int, t *types.Type) register {
	v := variable{index, t == types.FloatType}
	if c.variables[v] == nil {
		c.variables[v] = &place{Variable: Variable{index, t}, register: c.reserve(v.isFloat), ready: true}
		c.outside = append(c.outside, c.variables[v])
	}
	return c.variables[v].register
}

// declare returns the place of a variable that is being declared, which must become
// ready when it has a value. A variable of another block may have had the same
// index, and another type.
func (c *compiler) declare(index int, t *types.Type) *place {
	v := variable{index, t == types.FloatType}
	if c.variables[v] == nil {
		c.variables[v] = &place{register: c.reserve(v.isFloat)}
	}
	p := c.variables[v]
	p.Variable = Variable{index, t}
	c.scope = append(c.scope, p)
	return p
}

// declareName declares a variable of a loop. It must only be used by the function.
func (c *compiler) declareName(location *ast.Location, t *types.Type) *place {
	if location.Kind != ast.Local {
		fail("a variable of a loop used by another function")
	}
	return c.declare(location.Index, t)
}

// reserve returns a register that is not in use.
func (c *compiler) reserve(isFloat bool) register {
	group, all := 0, intRegisters
	if isFloat {
		group, all = 1, floatRegisters
	}
	if len(c.free[group]) == 0 {
		fail("too many variables")
	}
	r := c.free[group][0]
	c.free[group] = c.free[group][1:]
	c.saved[group] = max(c.saved[group], slices.Index(all, r)+1)
	return r
}

// useFuel suspends the execution every now and then: see fuelPerTurn.
func (c *compiler) useFuel() {
	s := slowPath{start: newLabel(), resume: newLabel(), reason: c.pause, point: c.callPoint(nil)}
	c.constant(opDecrement, fuel, fuel, 1)
	c.jumpIf(equal, s.start)
	c.bind(s.resume)
	c.slow = append(c.slow, s)
}

// Statements.

func (c *compiler) block(n *ast.Block) {
	if n.HasDefer {
		fail("defer")
	}
	outer := len(c.scope)
	for _, statement := range n.Statements {
		c.statement(statement)
	}
	c.endScope(outer)
}

func (c *compiler) statement(statement ast.Stmt) {
	switch n := statement.(type) {
	case nil:
	case *ast.Block:
		c.block(n)
	case *ast.VarDecl:
		targets := make([]ast.Expr, len(n.Names))
		for i, name := range n.Names {
			targets[i] = name
		}
		var declared []*place
		for i, name := range n.Names {
			if t := c.typeOf(name); !n.Exists[i] {
				declared = append(declared, c.declare(name.Location.Index, t))
			}
		}
		if n.Values != nil {
			c.evaluating(n)
			c.assign(targets, n.Values)
		}
		for _, v := range declared {
			v.ready = true
			if n.Values == nil {
				c.move(v.register, zero) // Go could take anything else for an address
			}
		}
	case *ast.Assignment:
		c.evaluating(n)
		c.assign(n.Targets, n.Values)
	case *ast.ExprStmt:
		c.evaluating(n)
		c.expressionStatement(n.Expr)
	case *ast.Update:
		c.evaluating(n)
		if _, isVariable := n.Target.(*ast.Ident); !isVariable {
			c.updateSlot(n)
			return
		}
		value := &ast.Binary{At: n.At, Operator: n.Operator, Left: n.Target, Right: n.Value, Operands: n.Operands}
		c.assign([]ast.Expr{n.Target}, []ast.Expr{value})
	case *ast.If:
		outer := len(c.scope)
		c.statement(n.Init)
		otherwise, end := newLabel(), newLabel()
		c.evaluating(n.Condition)
		c.branchIf(n.Condition, false, otherwise, 0)
		c.block(n.Then)
		if n.Else != nil {
			c.jump(end)
		}
		c.bind(otherwise)
		c.statement(n.Else)
		c.bind(end)
		c.endScope(outer)
	case *ast.For:
		outer := len(c.scope)
		c.statement(n.Init)
		c.iterate(n)
		c.endScope(outer)
	case *ast.ForIn:
		outer := len(c.scope)
		if limits, ok := n.Value.(*ast.Range); ok {
			c.loopOnRange(n, limits)
		} else {
			c.loopOnArray(n)
		}
		c.endScope(outer)
	case *ast.Break:
		c.jump(c.enclosing(n.Label).breakTo)
	case *ast.Continue:
		c.jump(c.enclosing(n.Label).continueWith)
	case *ast.Return:
		if c.function.Literal == nil || len(n.Values) > 1 {
			fail("a return statement")
		}
		if len(n.Values) == 1 {
			result := c.function.Literal.Static.Results[0]
			c.evaluating(n.Values[0])
			c.compute(n.Values[0], result, temporary(0, result), 0)
		}
		c.returnToCaller()
	default:
		fail("%T", statement)
	}
}

func (c *compiler) enclosing(name string) loop {
	for _, l := range slices.Backward(c.loops) {
		if name == "" || name == l.label {
			return l
		}
	}
	fail("a jump to %s", name)
	return loop{}
}

// assign translates an assignment to variables, elements and fields. As in the
// interpreter, everything is computed before the first assignment: a, b = b, a.
func (c *compiler) assign(targets, values []ast.Expr) {
	if len(targets) != len(values) {
		fail("a call with many results")
	}
	type destination struct {
		t          *types.Type
		isVariable bool
		register   register // of the variable
		slot       slot     // for the other targets
		value      register
	}
	list, free, single := make([]destination, len(targets)), 0, len(targets) == 1
	live := len(c.live)
	for i, target := range targets {
		d := &list[i]
		d.t = c.typeOf(target)
		n, ok := target.(*ast.Ident)
		if !ok {
			if !isScalar(d.t) {
				fail("the replacement of an object in another one") // the collector must know it
			}
			c.current().modifies = true
			d.slot, free = c.slotOf(target, free, !single)
			c.keepSlot(d.slot)
			continue
		}
		d.isVariable, d.register = true, c.registerOf(n.Location.Index, d.t)
		if slices.Contains(c.fixed, d.register) {
			fail("an assignment to the variable of a loop")
		}
		c.variables[variable{n.Location.Index, d.register.isFloat()}].assigned = true
	}
	if single && list[0].isVariable {
		c.compute(values[0], list[0].t, list[0].register, 0)
		return
	}

	for i, value := range values {
		d := &list[i]
		if single {
			d.value = c.operand(value, d.t, free)
			break
		}
		d.value = temporary(free, d.t)
		c.compute(value, d.t, d.value, free)
		c.keep(d.value, d.t)
		free++
	}
	c.live = c.live[:live]
	for _, d := range list {
		if !d.isVariable {
			c.verify(d.slot)
		}
	}
	for _, d := range list {
		if d.isVariable {
			c.move(d.register, d.value)
			continue
		}
		if !single { // otherwise, verify has just done it
			c.locate(d.slot)
		}
		c.writeSlot(d.value, d.slot)
	}
}

// keep makes the next calls to functions preserve a register, if it is a temporary one:
// those of the variables always are.
func (c *compiler) keep(r register, t *types.Type) {
	if r.bits() <= lastTemporary {
		c.live = append(c.live, newTemporary(r, t))
	}
}

func (c *compiler) keepSlot(s slot) {
	c.keep(s.object, s.owner)
	if s.isElement {
		c.keep(s.index, types.IntType)
	}
}

// expressionStatement translates a call without using its result, also in a chain
// such as x?.f().
func (c *compiler) expressionStatement(expr ast.Expr) {
	switch n := expr.(type) {
	case *ast.OptionalChain:
		absent := newLabel()
		outer := len(c.scope)
		c.chainObject(n, 0, absent)
		c.expressionStatement(n.Rest)
		c.endScope(outer)
		c.bind(absent)
		return
	case *ast.Call:
		if n.Static != nil {
			break // a conversion
		}
		if array := pushedArray(n); array != nil {
			c.pushElement(array, n.Arguments)
		} else {
			c.functionCall(n, 0, 0)
		}
		return
	}
	fail("%T as a statement", expr)
}

// pushedArray returns xs if a call is xs.push(...), or nil.
func pushedArray(n *ast.Call) ast.Expr {
	method, ok := n.Function.(*ast.Selector)
	if !ok || method.Uniform || method.Name != "push" || n.Spread {
		return nil
	}
	if t := method.ObjectType; t == nil || !isArray(t) || t.Member("push") != nil { // a declared type can have its own
		return nil
	}
	return method.Object
}

// pushElement translates the statement xs.push(x), for the arrays that contain only
// the data of their elements. Usually there is room for another one, and nothing to
// ask Go for.
func (c *compiler) pushElement(xs ast.Expr, arguments []ast.Expr) {
	t := withoutNil(c.typeOf(xs))
	if !isArray(t) || !isScalar(t.Element) || len(arguments) != 1 {
		fail("a push in a value of type %v", t)
	}
	c.current().modifies = true
	array, value := c.operandsOf(xs, t, arguments[0], t.Element, 0)
	length, capacity := temporary(2, types.IntType), temporary(3, types.IntType)
	s := slowPath{start: newLabel(), resume: newLabel(), reason: c.grow}
	s.kept = []temporaryValue{newTemporary(array, t), newTemporary(value, t.Element)}
	s.point = c.callPoint(s.kept)
	c.slow = append(c.slow, s)
	c.bind(s.resume)
	c.readTwo(length, capacity, array, c.layout.Numbers+lengthOfSlice)
	c.compare(length, capacity)
	c.jumpIf(equal, s.start)
	c.read(scratch, array, c.layout.Numbers)
	c.writeIndexed(value, scratch, length)
	c.constant(opAddConstant, length, length, 1)
	c.write(length, array, c.layout.Numbers+lengthOfSlice)
}

// updateSlot translates x.name op= value and xs[i] op= value.
func (c *compiler) updateSlot(n *ast.Update) {
	t := c.typeOf(n.Target)
	if t != n.Operands || !isScalar(t) {
		fail("an update of type %v", n.Operands)
	}
	c.current().modifies = true
	s, free := c.slotOf(n.Target, 0, false)
	c.verify(s)
	result := temporary(free, t)
	c.readSlot(result, s)
	live := len(c.live)
	c.keepSlot(s)
	c.keep(result, t)
	operation := &ast.Binary{At: n.At, Operator: n.Operator, Left: &inRegister{n.Target, result, t}, Right: n.Value, Operands: t}
	c.compute(operation, t, result, free+1)
	c.live = c.live[:live]
	c.locate(s)
	c.writeSlot(result, s)
}

// state reserves the registers for the state of a loop: see Code.
func (c *compiler) state(l *Loop) []register {
	if _, ok := l.Statement.(*ast.For); ok {
		return nil
	}
	n := l.Statement.(*ast.ForIn)
	first := n.Names[0].Location
	if l.Array != nil {
		if !isArray(l.Array) {
			fail("a loop on a value of type %v", l.Array)
		}
		array := c.reserve(false)
		if len(n.Names) == 2 && first != nil {
			index := c.declareName(first, types.IntType)
			index.ready = true
			return []register{array, index.register}
		}
		return []register{array, c.reserve(false)}
	}
	if len(n.Names) != 1 {
		fail("a range with two variables")
	}
	if first == nil {
		return []register{c.reserve(false), c.reserve(false)}
	}
	variable := c.declareName(first, types.IntType)
	variable.ready = true
	return []register{variable.register, c.reserve(false)}
}

// remaining translates the iterations of a loop that follow the given state.
func (c *compiler) remaining(l *Loop, state []register) {
	switch n := l.Statement.(type) {
	case *ast.For:
		c.iterate(n)
	case *ast.ForIn:
		if l.Array != nil {
			c.iterateOnArray(n, l.Array, state[0], state[1])
		} else {
			c.iterateOnRange(n, false, state[0], state[1])
		}
	}
}

// iterate translates a for statement, without its first part. The condition is at
// the end, so that each iteration executes only one jump.
func (c *compiler) iterate(n *ast.For) {
	if len(n.Renewed) > 0 {
		fail("a variable of a loop used by another function")
	}
	l := loop{n.Label, newLabel(), newLabel()}
	top, test := newLabel(), newLabel()
	c.jump(test)
	c.bind(top)
	c.loops = append(c.loops, l)
	c.block(n.Body)
	c.loops = c.loops[:len(c.loops)-1]
	c.bind(l.continueWith)
	c.statement(n.Post)
	c.bind(test)
	c.useFuel()
	if n.Condition != nil {
		c.evaluating(n.Condition)
		c.branchIf(n.Condition, true, top, 0)
	} else {
		c.jump(top)
	}
	c.bind(l.breakTo)
}

func (c *compiler) loopOnRange(n *ast.ForIn, limits *ast.Range) {
	if c.typeOf(limits.Low) != types.IntType || c.typeOf(limits.High) != types.IntType {
		fail("a loop on a range of another type")
	}
	// Without a name, the variable does not exist for the interpreter.
	variable := &place{}
	if location := n.Names[0].Location; location != nil {
		variable = c.declareName(location, types.IntType)
	} else {
		variable.register = c.reserve(false)
	}
	high := c.reserve(false)
	c.evaluating(limits.Low)
	c.compute(limits.Low, types.IntType, variable.register, 0)
	c.evaluating(limits.High)
	c.compute(limits.High, types.IntType, high, 0)
	variable.ready = true
	c.iterateOnRange(n, limits.HalfOpen, variable.register, high)
	c.free[0] = append([]register{high}, c.free[0]...)
}

// iterateOnRange translates the iterations from the current value of a variable to
// the one of high, which is excluded if halfOpen is true.
func (c *compiler) iterateOnRange(n *ast.ForIn, halfOpen bool, variable, high register) {
	// If the body could assign the variable, the loop would need a separate counter.
	c.fixed = append(c.fixed, variable)
	l := loop{n.Label, newLabel(), newLabel()}
	c.loops = append(c.loops, l)
	top, test := newLabel(), newLabel()
	if halfOpen {
		c.jump(test)
		c.bind(top)
		c.block(n.Body)
		c.bind(l.continueWith)
		c.constant(opAddConstant, variable, variable, 1)
		c.bind(test)
		c.useFuel()
		c.compare(variable, high)
		c.jumpIf(less, top)
	} else {
		// The last value can be the largest int, after which there is no other.
		c.compare(variable, high)
		c.jumpIf(greater, l.breakTo)
		c.jump(test)
		c.bind(top)
		c.constant(opAddConstant, variable, variable, 1)
		c.bind(test)
		c.block(n.Body)
		c.bind(l.continueWith)
		c.useFuel()
		c.compare(variable, high)
		c.jumpIf(less, top)
	}
	c.bind(l.breakTo)
	c.loops = c.loops[:len(c.loops)-1]
	c.fixed = c.fixed[:len(c.fixed)-1]
}

// loopOnArray translates a loop on the elements of an array. Those that the body
// adds are visited too.
func (c *compiler) loopOnArray(n *ast.ForIn) {
	t := withoutNil(c.typeOf(n.Value))
	if !isArray(t) {
		fail("a loop on a value of type %v", t)
	}
	array := c.reserve(false)
	c.evaluating(n.Value)
	c.compute(n.Value, t, array, 0)
	hidden := []register{array}
	// With two variables, the first one is the index.
	var index register
	if first := n.Names[0].Location; len(n.Names) == 2 && first != nil {
		variable := c.declareName(first, types.IntType)
		variable.ready = true
		index = variable.register
	} else {
		index = c.reserve(false)
		hidden = append(hidden, index)
	}
	c.load(index, 0)
	c.iterateOnArray(n, t, array, index)
	c.free[0] = append(hidden, c.free[0]...)
}

// iterateOnArray translates the iterations from the current value of index to the
// end of an array of type t.
func (c *compiler) iterateOnArray(n *ast.ForIn, t *types.Type, array, index register) {
	c.fixed, c.arrays = append(c.fixed, index), append(c.arrays, array)
	l := loop{n.Label, newLabel(), newLabel()}
	c.loops = append(c.loops, l)
	top, test := newLabel(), newLabel()
	c.jump(test)
	c.bind(top)
	outer := len(c.scope)
	if location := n.Names[len(n.Names)-1].Location; location != nil {
		element := c.declareName(location, t.Element)
		s := slot{t: t.Element, object: array, slice: c.elements(t), isElement: true, index: index}
		c.locate(s)
		c.readSlot(element.register, s)
		element.ready = true
	}
	c.block(n.Body)
	c.endScope(outer)
	c.bind(l.continueWith)
	c.constant(opAddConstant, index, index, 1)
	c.bind(test)
	c.useFuel()
	c.read(scratch, array, c.elements(t)+lengthOfSlice)
	c.compare(index, scratch)
	c.jumpIf(less, top)
	c.bind(l.breakTo)
	c.loops = c.loops[:len(c.loops)-1]
	c.fixed, c.arrays = c.fixed[:len(c.fixed)-1], c.arrays[:len(c.arrays)-1]
}

// Expressions.

// typeOf returns the type of an expression, which must be supported. It
// also verifies that its operands have the types that they need, so the functions
// that follow do not have to.
func (c *compiler) typeOf(expr ast.Expr) *types.Type {
	var t *types.Type
	switch n := expr.(type) {
	case *inRegister:
		return n.t
	case *ast.Ident:
		switch {
		case n.Location == nil:
		case n.Location.Kind == ast.Local:
			t = n.Location.Static
		case n.Location.Kind == ast.Predeclared && (n.Name == "true" || n.Name == "false"):
			return types.BoolType
		case isNil(n):
			return types.NilType
		}
	case *ast.IntLit:
		t = n.Static
	case *ast.FloatLit:
		t = n.Static
	case *ast.Unary:
		t = c.typeOf(n.Operand)
		if (n.Operator == token.Not) != (t == types.BoolType) {
			fail("the operator %v", n.Operator)
		}
	case *ast.Binary:
		if n.Operator == token.Coalesce {
			t = c.coalesceType(n)
			break
		}
		if value := comparedWithNil(n); value != nil {
			if compared := c.typeOf(value); !isReference(compared) {
				fail("a comparison of type %v with nil", compared)
			}
			return types.BoolType
		}
		if !isScalar(n.Operands) || !fits(c.typeOf(n.Left), n.Operands) || !fits(c.typeOf(n.Right), n.Operands) {
			fail("an operation of type %v", n.Operands)
		}
		if isComparison(n.Operator) {
			return types.BoolType
		}
		t = n.Operands
	case *ast.Index:
		object := withoutNil(c.typeOf(n.Object))
		if !isArray(object) || c.typeOf(n.Key) != types.IntType {
			fail("an index of type %v in a value of type %v", n.KeyType, object)
		}
		t = object.Element
	case *ast.Selector:
		if object := withoutNil(c.typeOf(n.Object)); isStruct(object) {
			_, _, t = fieldOf(object, n.Name)
		} else if t = types.IntType; !isArray(object) || n.Name != "length" {
			fail("the member %s of a value of type %v", n.Name, object)
		}
	case *ast.Call:
		if from := c.conversion(n); from != nil || isSquareRoot(n) {
			if from == types.BoolType || from == nil && !fits(c.typeOf(n.Arguments[0]), types.FloatType) {
				fail("a conversion")
			}
			if from == nil {
				return types.FloatType
			}
			return n.Static
		}
		if f, _ := c.callee(n); len(f.Literal.Static.Results) > 0 {
			t = f.Literal.Static.Results[0]
		}
	case *ast.Present:
		t = n.Static
	case *ast.OptionalChain:
		if t = c.chainType(n); isScalar(t) {
			fail("an optional value of type %v", t)
		}
		t = types.OptionalOf(t)
	case *ast.StructLit:
		if t = n.Static; t == nil || !isStruct(t) || len(t.Fields) > maxFields {
			fail("a struct of type %v", t)
		}
		for _, f := range n.Fields {
			if field := t.Field(f.Name); !Supports(field.Type) || !fits(c.typeOf(f.Value), field.Type) {
				fail("a field of type %v", field.Type)
			}
		}
	case *ast.IfExpr:
		if n.Init != nil {
			fail("an if expression that begins with a statement") // it can have side effects
		}
		t = n.Static
		if t == nil || c.typeOf(n.Condition) != types.BoolType || !fits(c.typeOf(n.Then), t) || !fits(c.typeOf(n.Else), t) {
			fail("an if expression of type %v", t)
		}
	}
	if t == nil || !Supports(t) {
		fail("%T of type %v", expr, t)
	}
	return t
}

// fits reports whether a value can be used where a type is required: an int is
// converted to float.
func fits(from, to *types.Type) bool {
	return from == types.IntType && to == types.FloatType || isSame(from, to)
}

// isSame reports whether a value of a type is already one of another: ?T is the same
// as T, because the checker only accepts it where it cannot be nil.
func isSame(from, to *types.Type) bool {
	return types.Identical(withoutNil(from), withoutNil(to)) || from.Kind == types.Nil && withoutNil(to) != to
}

func isNil(expr ast.Expr) bool {
	n, ok := expr.(*ast.Ident)
	return ok && n.Name == "nil" && n.Location != nil && n.Location.Kind == ast.Predeclared
}

// comparedWithNil returns x if an expression is x == nil or x != nil, or the opposite.
// Otherwise, it returns nil.
func comparedWithNil(n *ast.Binary) ast.Expr {
	switch {
	case n.Operator != token.Equal && n.Operator != token.NotEqual:
		return nil
	case isNil(n.Right):
		return n.Left
	case isNil(n.Left):
		return n.Right
	}
	return nil
}

// chainType returns the type of the value at the end of x?.rest, if x is not nil.
func (c *compiler) chainType(n *ast.OptionalChain) *types.Type {
	if t := n.Present.Static; t == nil || !isReference(t) || !isSame(c.typeOf(n.Object), t) {
		fail("a chain on a value of type %v", t)
	}
	if rest, ok := n.Rest.(*ast.OptionalChain); ok {
		return c.chainType(rest)
	}
	return c.typeOf(n.Rest)
}

func (c *compiler) coalesceType(n *ast.Binary) *types.Type {
	var left *types.Type
	if chain, ok := n.Left.(*ast.OptionalChain); ok {
		left = c.chainType(chain) // it can also be a scalar, because nil has no value here
	} else if left = c.typeOf(n.Left); !isReference(left) {
		fail("the operator ?? on a value of type %v", left)
	}
	if n.Static == nil || !isSame(left, n.Static) || !fits(c.typeOf(n.Right), n.Static) {
		fail("the operator ?? of type %v", n.Static)
	}
	return n.Static
}

// conversion returns the type of x in int(x) and float(x), and nil if the call is
// something else.
func (c *compiler) conversion(n *ast.Call) *types.Type {
	if n.Static != types.IntType && n.Static != types.FloatType || len(n.Arguments) != 1 {
		return nil
	}
	return c.typeOf(n.Arguments[0])
}

// isSquareRoot reports whether a call is math.sqrt(x), which is an instruction.
func isSquareRoot(n *ast.Call) bool {
	return n.Native != nil && n.Native.Module == "std/math" && n.Native.Name == "sqrt" && len(n.Arguments) == 1
}

// callee returns the function called by an expression, which must be certain, and the
// arguments, including the object of x.f(...).
func (c *compiler) callee(n *ast.Call) (f *Function, arguments []ast.Expr) {
	if n.Static != nil || n.Spread || n.Instance != nil || n.Native != nil {
		fail("a call")
	}
	arguments = n.Arguments
	switch called := n.Function.(type) {
	case *ast.Ident:
		if called.Location != nil && called.Location.Kind == ast.Global {
			f = c.function.Callee(called.Location)
		}
	case *ast.Selector:
		object := called.Object
		if !called.Uniform {
			// A method can belong to an embedded struct, which is then its receiver.
			t := withoutNil(c.typeOf(object))
			member := t.Member(called.Name)
			if !isStruct(t) || member == nil || member.IsField {
				fail("a call to the member %s of a value of type %v", called.Name, t)
			}
			for _, i := range member.Path {
				object = &ast.Selector{At: called.At, Object: object, Name: t.Fields[i].Name}
				t = t.Fields[i].Type
			}
			f = c.function.Method(t, called.Name)
		} else if called.Location != nil && called.Location.Kind == ast.Global {
			f = c.function.Callee(called.Location)
		}
		arguments = slices.Concat([]ast.Expr{object}, arguments)
	}
	if f == nil || len(f.parameters()) != len(arguments) {
		fail("a call to a function that is not certain")
	}
	c.check(f)
	return f, arguments
}

// operand returns a register with the value of an expression, converted to type t:
// the one of a variable, or the temporary one with the given index.
func (c *compiler) operand(expr ast.Expr, t *types.Type, free int) register {
	if n, ok := expr.(*ast.Ident); ok && n.Location.Kind == ast.Local && isSame(n.Location.Static, t) {
		return c.registerOf(n.Location.Index, n.Location.Static)
	}
	if n, ok := expr.(*ast.Present); ok {
		return c.registerOf(presentIndex(n), n.Static)
	}
	if n, ok := expr.(*inRegister); ok && n.t == t {
		return n.register
	}
	r := temporary(free, t)
	c.compute(expr, t, r, free)
	return r
}

// inRegister is an expression whose value has already been computed.
type inRegister struct {
	ast.Expr
	register register
	t        *types.Type
}

// operands computes two expressions, converted to type t.
func (c *compiler) operands(left, right ast.Expr, t *types.Type, free int) (x, y register) {
	return c.operandsOf(left, t, right, t, free)
}

func (c *compiler) operandsOf(left ast.Expr, t *types.Type, right ast.Expr, u *types.Type, free int) (x, y register) {
	x = c.operand(left, t, free)
	if x == temporary(free, t) {
		c.live = append(c.live, newTemporary(x, t))
		defer func() { c.live = c.live[:len(c.live)-1] }()
		free++
	}
	return x, c.operand(right, u, free)
}

// compute puts the value of an expression, converted to type t, in a register,
// which is only modified by the last instruction: it can be the one of a variable
// used by the expression. The temporary registers from the index free onwards, of
// both groups, are available.
func (c *compiler) compute(expr ast.Expr, t *types.Type, target register, free int) {
	if free >= lastTemporary {
		fail("an expression that is too complex")
	}
	from := c.typeOf(expr)
	switch {
	case !fits(from, t):
		fail("a value of type %v instead of %v", from, t)
	case !isSame(from, t):
		c.two(opIntToFloat, target, c.operand(expr, from, free))
		return
	}

	switch n := expr.(type) {
	case *ast.Ident:
		switch {
		case n.Location.Kind == ast.Local:
			c.move(target, c.registerOf(n.Location.Index, n.Location.Static))
		case n.Name == "true":
			c.load(target, 1)
		default: // false or nil
			c.load(target, 0)
		}
	case *ast.Present:
		c.move(target, c.registerOf(presentIndex(n), n.Static))
	case *ast.OptionalChain:
		absent, end := newLabel(), newLabel()
		c.chain(n, t, target, free, absent)
		c.jump(end)
		c.bind(absent)
		c.load(target, 0)
		c.bind(end)
	case *ast.IntLit:
		if t == types.FloatType {
			c.loadFloat(target, float64(n.Value))
		} else {
			c.load(target, uint64(n.Value))
		}
	case *ast.FloatLit:
		if t == types.IntType { // as in "var x int = 1e6"
			c.load(target, uint64(int64(n.Value)))
		} else {
			c.loadFloat(target, n.Value)
		}
	case *ast.Unary:
		x := c.operand(n.Operand, t, free)
		switch {
		case n.Operator == token.Not:
			c.compareConstant(x, 0)
			c.set(target, equal)
		case n.Operator != token.Minus:
			fail("the operator %v", n.Operator)
		case t == types.FloatType:
			c.two(opNegFloat, target, x)
		default:
			c.three(opSub, target, zero, x)
		}
	case *ast.Binary:
		if n.Operator == token.Coalesce {
			c.coalesce(n, target, free)
		} else {
			c.binary(n, target, free)
		}
	case *ast.Index:
		s, _ := c.slotOf(n, free, false)
		c.verify(s)
		c.readSlot(target, s)
	case *ast.Selector:
		if object := withoutNil(c.typeOf(n.Object)); isArray(object) {
			c.read(target, c.operand(n.Object, object, free), c.elements(object)+lengthOfSlice)
			return
		}
		s, _ := c.slotOf(n, free, false)
		c.verify(s)
		c.readSlot(target, s)
	case *ast.Call:
		switch from := c.conversion(n); {
		case from == nil && isSquareRoot(n):
			c.two(opSqrtFloat, target, c.operand(n.Arguments[0], types.FloatType, free))
		case from == nil:
			c.functionCall(n, target, free)
		case from == types.FloatType && t == types.IntType:
			c.truncate(target, c.operand(n.Arguments[0], from, free))
		default:
			c.compute(n.Arguments[0], t, target, free)
		}
	case *ast.IfExpr:
		c.ifExpression(n, target, free)
	case *ast.StructLit:
		c.createStruct(n, target, free)
	default:
		fail("%T", expr)
	}
}

// chainObject computes the object of x?.rest, and jumps to a label if it is nil.
// Otherwise it is in a variable, which must exist until the end of the rest.
func (c *compiler) chainObject(n *ast.OptionalChain, free int, absent *label) {
	object := c.declare(presentIndex(n.Present), n.Present.Static)
	c.compute(n.Object, n.Present.Static, object.register, free)
	object.ready = true
	c.jumpIfZero(object.register, absent)
}

// presentIndex returns the index of the variable that contains the object of a chain.
// It is different from those of the variables of the program: in "var a = x?.b", the
// interpreter gives them the same place, because a does not exist yet, while here a
// has already been declared.
func presentIndex(n *ast.Present) int { return -1 - n.Location.Index }

// chain translates x?.rest, whose value has type t, and jumps to a label if an object
// of the chain is nil.
func (c *compiler) chain(n *ast.OptionalChain, t *types.Type, target register, free int, absent *label) {
	outer := len(c.scope)
	c.chainObject(n, free, absent)
	if rest, ok := n.Rest.(*ast.OptionalChain); ok {
		c.chain(rest, t, target, free, absent)
	} else {
		c.compute(n.Rest, t, target, free)
	}
	c.endScope(outer)
}

// coalesce translates x ?? y. Since y can use the variable in target, x cannot be
// there until it is certain that it is the result.
func (c *compiler) coalesce(n *ast.Binary, target register, free int) {
	otherwise, end := newLabel(), newLabel()
	var x register
	if chain, ok := n.Left.(*ast.OptionalChain); ok {
		x = temporary(free, n.Static)
		c.chain(chain, n.Static, x, free, otherwise)
	} else {
		x = c.operand(n.Left, n.Static, free)
	}
	if !isScalar(n.Static) {
		c.jumpIfZero(x, otherwise)
	}
	c.move(target, x)
	c.jump(end)
	c.bind(otherwise)
	c.compute(n.Right, n.Static, target, free)
	c.bind(end)
}

func (c *compiler) ifExpression(n *ast.IfExpr, target register, free int) {
	otherwise, end := newLabel(), newLabel()
	c.branchIf(n.Condition, false, otherwise, free)
	before := c.modified
	c.compute(n.Then, n.Static, target, free)
	c.jump(end)
	after := c.modified

	// What the first branch modifies does not matter to the second one, but both
	// matter to what follows.
	c.bind(otherwise)
	c.modified = before
	c.compute(n.Else, n.Static, target, free)
	c.modified = c.modified || after
	c.bind(end)
}

// createStruct translates T{...}. Usually Go has already created the struct, and only the
// data of its fields are missing. Their values are computed before, because they can
// create other structs, or suspend the execution.
func (c *compiler) createStruct(n *ast.StructLit, target register, free int) {
	t, live := n.Static, len(c.live)
	values := make([]register, len(t.Fields))
	given := make([]bool, len(t.Fields))
	for _, f := range n.Fields {
		if isNil(f.Value) {
			continue
		}
		i := slices.IndexFunc(t.Fields, func(field types.Field) bool { return field.Name == f.Name })
		given[i], values[i] = true, c.operand(f.Value, t.Fields[i].Type, free)
		if values[i] == temporary(free, t.Fields[i].Type) {
			c.keep(values[i], t.Fields[i].Type)
			free++
		}
	}

	pool := c.poolOf(t)
	s := slowPath{start: newLabel(), resume: newLabel(), reason: c.create, pool: pool, kept: slices.Clone(c.live)}
	s.point = c.callPoint(s.kept)
	c.slow = append(c.slow, s)
	c.live = c.live[:live]
	next := contextPools + 16*uint32(pool)
	c.bind(s.resume)
	c.read(scratch, contextPointer, next)
	c.read(scratch2, contextPointer, next+8)
	c.compare(scratch, scratch2)
	c.jumpIf(equal, s.start)
	c.constant(opAddConstant, scratch2, scratch, 8)
	c.write(scratch2, contextPointer, next)
	c.read(scratch, scratch, 0)

	c.read(scratch2, scratch, c.layout.Fields)
	for i, f := range t.Fields {
		field := uint32(i) * c.layout.ValueSize
		if given[i] && isScalar(f.Type) {
			c.write(values[i], scratch2, field+c.layout.Bits)
			continue
		}
		if !isReference(f.Type) {
			continue // it is already nil
		}
		end := newLabel()
		if given[i] {
			c.write(values[i], scratch2, field+c.layout.Reference)
			if withoutNil(f.Type) == f.Type {
				continue
			}
			c.jumpIfNot0(values[i], end)
		}
		// The value nil does not have the type that Go has written.
		c.write(zero, scratch2, field+c.layout.Type)
		c.write(zero, scratch2, field+c.layout.Kind)
		c.bind(end)
	}
	c.move(target, scratch)
}

// lengthOfSlice is the distance from the beginning of a slice, which is the address
// of its elements, to its length.
const lengthOfSlice = 8

// elements returns the distance from an array to the slice of its elements.
func (c *compiler) elements(array *types.Type) uint32 {
	if isScalar(array.Element) {
		return c.layout.Numbers
	}
	return c.layout.Values
}

// slot is an element of an array or a field of a struct.
type slot struct {
	t         *types.Type // of its value
	object    register    // the array or the struct
	owner     *types.Type // of object
	slice     uint32      // the distance from the object to the slice of its values
	isElement bool
	index     register // of an element
	field     uint32   // the distance from the first field
}

// slotOf computes the operands of xs[i] or x.name, and returns the index of the next
// temporary register available. If copied is true, they are not in the registers of
// variables, which can then be assigned before using the slot.
func (c *compiler) slotOf(expr ast.Expr, free int, copied bool) (s slot, next int) {
	switch n := expr.(type) {
	case *ast.Index:
		array := withoutNil(c.typeOf(n.Object))
		s = slot{t: array.Element, owner: array, slice: c.elements(array), isElement: true}
		s.object, s.index = c.operandsOf(n.Object, array, n.Key, types.IntType, free)
		if copied {
			object, index := temporary(free, array), temporary(free+1, types.IntType)
			// The index can already be in the register of the object.
			c.move(index, s.index)
			c.move(object, s.object)
			s.object, s.index = object, index
		}
		return s, free + 2
	case *ast.Selector:
		object := withoutNil(c.typeOf(n.Object))
		path, field, t := fieldOf(object, n.Name)
		s = slot{t: t, owner: object, slice: c.layout.Fields, field: field * c.layout.ValueSize}
		s.object = c.operand(n.Object, object, free)
		owner := temporary(free, object)
		for _, embedded := range path {
			c.read(scratch, s.object, c.layout.Fields)
			c.read(owner, scratch, uint32(embedded)*c.layout.ValueSize+c.layout.Reference)
			s.object = owner
		}
		if copied {
			c.move(owner, s.object)
			s.object = owner
		}
		return s, free + 1
	}
	fail("an assignment to %T", expr)
	return slot{}, 0
}

// maxFields is the number of fields whose distance fits in an instruction.
const maxFields = 1000

// fieldOf finds a field of a struct of type t. It can belong to an embedded struct,
// which is reached through the fields in path.
func fieldOf(t *types.Type, name string) (path []int, field uint32, result *types.Type) {
	member := t.Member(name)
	if member == nil || !member.IsField || name == "length" && t.Metamethod("__length") != nil {
		fail("the member %s of a value of type %v", name, t)
	}
	for _, embedded := range member.Path {
		t = t.Fields[embedded].Type
	}
	i := slices.IndexFunc(t.Fields, func(f types.Field) bool { return f.Name == name })
	if i >= maxFields || slices.ContainsFunc(member.Path, func(embedded int) bool { return embedded >= maxFields }) {
		fail("too many fields")
	}
	return member.Path, uint32(i), member.Type
}

// locate puts the address of the first value of the slice of a slot in the register
// scratch, as the functions that follow it need.
func (c *compiler) locate(s slot) { c.read(scratch, s.object, s.slice) }

// verify is like locate, but also verifies the index of an element.
func (c *compiler) verify(s slot) {
	if !s.isElement {
		c.locate(s)
		return
	}
	c.readTwo(scratch, scratch2, s.object, s.slice) // the address and the length
	c.compare(s.index, scratch2)
	c.jumpIf(outOfRange, c.onError())
}

func (c *compiler) readSlot(target register, s slot) {
	switch {
	case s.isElement && isScalar(s.t):
		c.readIndexed(target, scratch, s.index)
	case s.isElement:
		c.addShifted(scratch, scratch, s.index, uint32(bits.TrailingZeros32(c.layout.ValueSize)))
		c.read(target, scratch, c.layout.Reference)
	case isScalar(s.t):
		c.read(target, scratch, s.field+c.layout.Bits)
	default:
		c.read(target, scratch, s.field+c.layout.Reference)
	}
}

// writeSlot writes a scalar.
func (c *compiler) writeSlot(value register, s slot) {
	if s.isElement {
		c.writeIndexed(value, scratch, s.index)
	} else {
		c.write(value, scratch, s.field+c.layout.Bits)
	}
}

// truncate converts a float to int. It is an error if it is too large, or NaN: the
// processor would give the nearest int, or 0.
func (c *compiler) truncate(target, x register) {
	c.loadFloat(floatScratch, 1<<63)
	c.compare(x, floatScratch)
	c.jumpIf(floatNotLess, c.onError())
	c.loadFloat(floatScratch, -1<<63)
	c.compare(x, floatScratch)
	c.jumpIf(floatLess, c.onError())
	c.two(opFloatToInt, target, x)
}

// constantOf returns the value of an int literal that fits in an instruction.
func constantOf(expr ast.Expr) (value uint32, ok bool) {
	n, isInt := expr.(*ast.IntLit)
	if !isInt || n.Static != types.IntType || n.Value < 0 || n.Value > maxImmediate {
		return 0, false
	}
	return uint32(n.Value), true
}

func (c *compiler) binary(n *ast.Binary, target register, free int) {
	if n.Operator == token.AndAnd || n.Operator == token.OrOr {
		no, end := newLabel(), newLabel()
		c.branchIf(n, false, no, free)
		c.load(target, 1)
		c.jump(end)
		c.bind(no)
		c.load(target, 0)
		c.bind(end)
		return
	}
	if isComparison(n.Operator) {
		c.set(target, c.comparison(n, free))
		return
	}
	if n.Operands == types.FloatType {
		instruction, ok := floatOperations[n.Operator]
		if !ok {
			fail("the operator %v", n.Operator)
		}
		x, y := c.operands(n.Left, n.Right, types.FloatType, free)
		c.three(instruction, target, x, y)
		return
	}

	if constant, ok := constantOf(n.Right); ok {
		switch {
		case n.Operator == token.Plus:
			c.constant(opAddConstant, target, c.operand(n.Left, n.Operands, free), constant)
			return
		case n.Operator == token.Minus:
			c.constant(opSubConstant, target, c.operand(n.Left, n.Operands, free), constant)
			return
		case constant < 64 && n.Operator == token.ShiftLeft:
			c.shiftLeft(target, c.operand(n.Left, n.Operands, free), constant)
			return
		case constant < 64 && n.Operator == token.ShiftRight:
			c.shiftRight(target, c.operand(n.Left, n.Operands, free), constant)
			return
		}
	}

	x, y := c.operands(n.Left, n.Right, n.Operands, free)
	switch n.Operator {
	case token.Slash, token.Percent:
		// The processor does not fail: it gives 0.
		if literal, ok := n.Right.(*ast.IntLit); !ok || literal.Value == 0 {
			c.jumpIfZero(y, c.onError())
		}
		if n.Operator == token.Slash {
			c.three(opDiv, target, x, y)
		} else {
			c.three(opDiv, scratch, x, y)
			c.remainder(target, x, y, scratch)
		}
	default:
		instruction, ok := intOperations[n.Operator]
		if !ok {
			fail("the operator %v", n.Operator)
		}
		c.three(instruction, target, x, y)
	}
}

var intOperations = map[token.Kind]uint32{
	token.Plus: opAdd, token.Minus: opSub, token.Star: opMul,
	token.Amp: opAnd, token.Pipe: opOr, token.Caret: opXor,
}

var floatOperations = map[token.Kind]uint32{
	token.Plus: opAddFloat, token.Minus: opSubFloat, token.Star: opMulFloat, token.Slash: opDivFloat,
}

func isComparison(operator token.Kind) bool {
	_, ok := conditions[operator]
	return ok
}

var conditions = map[token.Kind]condition{
	token.Equal: equal, token.NotEqual: notEqual, token.Less: less,
	token.LessEqual: lessOrEqual, token.Greater: greater, token.GreaterEqual: greaterOrEqual,
}

// comparison compares two values, and returns the condition to be verified.
func (c *compiler) comparison(n *ast.Binary, free int) condition {
	if value := comparedWithNil(n); value != nil {
		c.compareConstant(c.operand(value, c.typeOf(value), free), 0)
		return conditions[n.Operator]
	}
	if constant, ok := constantOf(n.Right); ok && n.Operands == types.IntType {
		c.compareConstant(c.operand(n.Left, n.Operands, free), constant)
	} else {
		c.compare(c.operands(n.Left, n.Right, n.Operands, free))
	}
	if n.Operands == types.FloatType {
		switch n.Operator {
		case token.Less:
			return floatLess
		case token.LessEqual:
			return floatLessOrEqual
		}
	}
	return conditions[n.Operator]
}

// branchIf jumps to a label if the value of a condition is the given one.
func (c *compiler) branchIf(expr ast.Expr, value bool, target *label, free int) {
	if c.typeOf(expr) != types.BoolType {
		fail("a condition")
	}
	if n, ok := expr.(*ast.Unary); ok {
		c.branchIf(n.Operand, !value, target, free)
		return
	}
	n, ok := expr.(*ast.Binary)
	switch {
	case ok && (n.Operator == token.AndAnd || n.Operator == token.OrOr):
		// x && y is false as soon as x is false, and x || y true if x is true.
		decisive := n.Operator == token.OrOr
		if value == decisive {
			c.branchIf(n.Left, value, target, free)
			c.branchIf(n.Right, value, target, free)
			return
		}
		end := newLabel()
		c.branchIf(n.Left, decisive, end, free)
		c.branchIf(n.Right, value, target, free)
		c.bind(end)
	case ok:
		condition := c.comparison(n, free)
		if !value {
			condition = condition.opposite()
		}
		c.jumpIf(condition, target)
	default:
		if x := c.operand(expr, types.BoolType, free); value {
			c.jumpIfNot0(x, target)
		} else {
			c.jumpIfZero(x, target)
		}
	}
}

// functionCall translates a call. The result, if there is one, goes to target.
func (c *compiler) functionCall(n *ast.Call, target register, free int) {
	f, arguments := c.callee(n)
	parameters, inUse := f.parameters(), slices.Clone(c.live)
	for i, argument := range arguments {
		r := temporary(free+i, parameters[i])
		c.compute(argument, parameters[i], r, free+i)
		c.live = append(c.live, newTemporary(r, parameters[i]))
	}
	c.live = c.live[:len(inUse)]

	// The function can use all the temporary registers.
	for _, v := range inUse {
		c.push(v.register, v.register)
	}
	for i, t := range parameters {
		c.move(temporary(i, t), temporary(free+i, t))
	}
	c.callAt(c.labelOf(f), c.callPoint(inUse))
	facts := c.current()
	facts.calls = append(facts.calls, f.Literal)
	if c.precise {
		// The variables of a function are not necessary: see Failure.
		isLoop := c.function.Literal == nil
		c.jumpIfZero(fuel, c.stub(failurePoint{node: n, callee: f}, isLoop))
		c.modified = c.modified || c.facts[f.Literal].modifies
	}
	if results := f.Literal.Static.Results; len(results) > 0 {
		c.move(target, temporary(0, results[0]))
	}
	c.recover(inUse)
}

// recover takes from the stack some registers, each of which was put there twice,
// because the stack pointer must remain a multiple of 16.
func (c *compiler) recover(list []temporaryValue) {
	for _, v := range slices.Backward(list) {
		if r := v.register; r.isFloat() {
			c.pop(r, floatScratch)
		} else {
			c.pop(r, zero)
		}
	}
}

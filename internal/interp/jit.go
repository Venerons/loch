package interp

import (
	"fmt"
	"os"
	"runtime"
	"unsafe"

	"github.com/venerons/loch/internal/ast"
	"github.com/venerons/loch/internal/jit"
	"github.com/venerons/loch/internal/types"
)

// jitMode is "off" to never compile functions to machine code, "all" to compile
// everything possible at once, which is useful to verify the compiler, "verify" to also
// verify its references, "trace" to print what happens to each one, and "dump" to also
// print the instructions.
var jitMode = os.Getenv("LOCH_JIT")

// jitLimits tells what is worth compiling. Entering the generated code takes about
// as long as interpreting two or three operations or iterations.
type jitLimits struct {
	instructions int // the minimum for a function: the others are as fast without
	iterations   int // of a loop, before compiling it: see hotLoop
	average      int // the minimum number of iterations for each execution
}

func currentLimits() jitLimits {
	if jitMode == "all" || jitMode == "verify" {
		return jitLimits{instructions: 0, iterations: 1, average: 0}
	}
	return jitLimits{instructions: 21, iterations: 1000, average: 8}
}

// layout describes Array and Struct to the generated code. An interface, such as ref,
// consists of two words: the type of the object, and its address.
var layout = jit.Layout{
	Numbers:   uint32(unsafe.Offsetof(Array{}.numbers)),
	Values:    uint32(unsafe.Offsetof(Array{}.values)),
	Fields:    uint32(unsafe.Offsetof(Struct{}.fields)),
	ValueSize: uint32(unsafe.Sizeof(Value{})),
	Type:      uint32(unsafe.Offsetof(Value{}.typ)),
	Bits:      uint32(unsafe.Offsetof(Value{}.bits)),
	Kind:      uint32(unsafe.Offsetof(Value{}.ref)),
	Reference: uint32(unsafe.Offsetof(Value{}.ref) + unsafe.Sizeof(uintptr(0))),
}

// allocator creates objects for the generated code: see jit.Allocator.
type allocator struct{ verifier *verifier }

func (allocator) Grow(array uint64) { (*(**Array)(unsafe.Pointer(&array))).grow() }

func (a allocator) Create(t *types.Type, list []unsafe.Pointer) {
	model := make([]Value, len(t.Fields))
	for i, field := range t.Fields {
		if !jit.Supports(field.Type) {
			continue
		}
		switch actual := withoutNil(field.Type); actual.Kind {
		case types.Array:
			model[i] = Value{typ: actual, ref: (*Array)(nil)}
		case types.Struct:
			model[i] = Value{typ: actual, ref: (*Struct)(nil)}
		default:
			model[i] = Value{typ: actual}
		}
	}
	for i := range list {
		fields := make([]Value, len(model))
		copy(fields, model)
		list[i] = unsafe.Pointer(&Struct{fields: fields})
	}
	if a.verifier != nil {
		a.verifier.created(list)
	}
}

// jitMachine returns nil if nothing can be compiled.
func (in *Interpreter) jitMachine() *jit.Machine {
	if jitMode == "off" || in.session != nil {
		return nil
	}
	if in.machine == nil {
		if jitMode == "verify" {
			in.verifier = &verifier{}
		}
		machine, err := jit.NewMachine(maxCallDepth, layout, allocator{in.verifier})
		if err != nil {
			jitMode = "off"
			return nil
		}
		in.machine = machine
		if in.verifier != nil {
			machine.Verify(in.verifier.inspect)
		}
	}
	return in.machine
}

// traceJIT prints the result of a compilation, if LOCH_JIT requires it.
func traceJIT(name string, code *jit.Code, instructions []uint32, err error) {
	if jitMode != "trace" && jitMode != "dump" {
		return
	}
	if err != nil {
		fmt.Fprintf(os.Stderr, "jit: %s: %v\n", name, err)
		return
	}
	fmt.Fprintf(os.Stderr, "jit: %s: %d bytes\n", name, code.Size)
	if jitMode == "dump" {
		for _, instruction := range instructions {
			fmt.Fprintf(os.Stderr, ".long 0x%08x\n", instruction)
		}
	}
}

// nativeBits returns what the generated code needs of a value of type t: the address
// of an array or a struct, or the data of a scalar. A variable without a value can
// contain anything, but the generated code never uses it.
func nativeBits(value *Value, t *types.Type) uint64 {
	switch withoutNil(t).Kind {
	case types.Array:
		array, _ := value.ref.(*Array)
		return uint64(uintptr(unsafe.Pointer(array)))
	case types.Struct:
		object, _ := value.ref.(*Struct)
		return uint64(uintptr(unsafe.Pointer(object)))
	}
	return value.bits
}

// withoutNil returns T if a type is ?T.
func withoutNil(t *types.Type) *types.Type {
	if t.Kind == types.Optional {
		return t.Element
	}
	return t
}

// fromNative is the opposite of nativeBits. The result is nil if there is no value.
func fromNative(bits uint64, t *types.Type) Value {
	t = withoutNil(t)
	if bits == 0 && (t.Kind == types.Array || t.Kind == types.Struct) {
		return nilValue
	}
	switch t.Kind {
	case types.Array:
		return Value{typ: t, ref: *(**Array)(unsafe.Pointer(&bits))}
	case types.Struct:
		return Value{typ: t, ref: *(**Struct)(unsafe.Pointer(&bits))}
	}
	return Value{typ: t, bits: bits}
}

// throwNative throws the exception for an error found by the generated code: see the
// package jit. The frame is that of the function called by Go, or the one that
// contains the loop.
func (in *Interpreter) throwNative(f *frame, code *jit.Code) {
	failure := in.machine.Failure(code)
	// The garbage collector may know an object only from the previous values of the
	// variables: they must not change until all the addresses are pointers again.
	inner, outer := valuesOf(failure.Variables), valuesOf(failure.Outer)
	in.machine.Release()
	for i, v := range failure.Outer {
		f.locals[v.Index] = outer[i]
	}
	for i, c := range failure.Calls {
		pos, callee := c.Node.Pos(), c.Callee.Origin.(*Function)
		if i == len(failure.Calls)-1 && failure.Node == nil {
			throwTooManyCalls(pos)
		}
		in.current.calls = append(in.current.calls, call{name: callee.displayName(), pos: pos})
		f = callee.code.newFrame(callee)
	}
	for i, v := range failure.Variables {
		f.locals[v.Index] = inner[i]
	}
	switch n := failure.Node.(type) {
	case ast.Stmt:
		in.translateStatement(n)(f)
	case ast.Expr:
		in.translate(n)(f)
	}
	panic("the generated code found an error that the interpreter did not")
}

func valuesOf(results []jit.Result) []Value {
	values := make([]Value, len(results))
	for i, r := range results {
		values[i] = fromNative(r.Bits, r.Type)
	}
	return values
}

// compiled returns an executor that calls the machine code of a function, or nil
// if it cannot be compiled: see the package jit.
func (in *Interpreter) compiled(function *Function) executor {
	machine := in.jitMachine()
	if machine == nil {
		return nil
	}
	code, instructions, err := machine.Compile(in.jitFunction(function), currentLimits().instructions)
	traceJIT(function.name, code, instructions, err)
	if err != nil {
		return nil
	}

	var interpreted executor // translated only if it is necessary
	return func(f *frame) outcome {
		for i, t := range code.Parameters {
			machine.SetArgument(i, nativeBits(&f.locals[i], t))
		}
		if in.verifier != nil {
			in.verifier.begin(f, nil)
		}
		// This call has already been counted by run.
		result := machine.Call(code, maxCallDepth-len(in.current.calls)+1)
		if result == jit.Finished && code.Result != nil {
			f.result = fromNative(machine.Result(0), code.Result)
		}
		if result != jit.Failed { // see throwNative
			machine.Release()
		}
		runtime.KeepAlive(f) // and the objects in it
		switch result {
		case jit.Finished:
			return outcome{kind: returned}
		case jit.Failed:
			in.throwNative(f, code)
		}
		if interpreted == nil {
			interpreted = in.translateBlock(function.code.literal.Body)
		}
		return interpreted(f)
	}
}

// hotLoop decides when a loop is worth compiling. Compiling takes some tens of
// microseconds, as much as interpreting about a thousand iterations, so the loops
// that have few are not compiled. The others switch to the generated code at the
// beginning of an iteration, even in the middle of an execution.
type hotLoop struct {
	in         *Interpreter
	statement  ast.Stmt
	left       int // the iterations to be interpreted before compiling
	executions int // since left had its initial value
	refused    bool
	code       *jit.Code
	array      *types.Type // the only type of array for which the code is valid
}

func (in *Interpreter) hotLoop(statement ast.Stmt) *hotLoop {
	return &hotLoop{in: in, statement: statement, left: currentLimits().iterations, refused: in.jitMachine() == nil}
}

// begin must be called when an execution of the loop begins. The result is false
// if the loop must only be interpreted.
func (l *hotLoop) begin() bool {
	l.executions++
	return !l.refused
}

// isHot must be called at the beginning of each iteration, until complete fails.
func (l *hotLoop) isHot() bool {
	l.left--
	return l.left < 0
}

// complete executes the iterations that remain with the generated code. If the
// result is false, nothing has happened, and they must be interpreted. The state is
// described by jit.Code: its first value is that of the array, if there is one.
func (l *hotLoop) complete(f *frame, state ...Value) bool {
	machine := l.in.machine
	if l.code == nil && !l.compile(f, state) {
		return false
	}
	if l.array != nil && !types.Identical(l.array, state[0].typ) {
		return false // the static type is any
	}
	for i := range state {
		machine.SetArgument(i, nativeBits(&state[i], state[i].typ))
	}
	for i, v := range l.code.Inputs {
		machine.SetArgument(len(state)+i, nativeBits(&f.locals[v.Index], v.Type))
	}
	if l.in.verifier != nil {
		l.in.verifier.begin(f, state)
	}
	result := machine.Call(l.code, maxCallDepth-len(l.in.current.calls))
	switch result {
	case jit.Finished:
		// As in throwNative, no variable must change before the end of the first loop.
		var buffer [8]Value // avoids an allocation in most cases
		values := buffer[:0]
		for i, v := range l.code.Outputs {
			values = append(values, fromNative(machine.Result(i), v.Type))
		}
		for i, v := range l.code.Outputs {
			f.locals[v.Index] = values[i]
		}
		machine.Release()
	case jit.GaveUp:
		machine.Release()
	case jit.Failed:
		l.in.throwNative(f, l.code)
	}
	runtime.KeepAlive(f) // and the objects in it
	runtime.KeepAlive(state)
	return result == jit.Finished
}

func (l *hotLoop) compile(f *frame, state []Value) bool {
	if limits := currentLimits(); limits.iterations/l.executions < limits.average {
		l.left, l.executions = limits.iterations, 0 // the next ones may be longer
		return false
	}
	if len(state) > 0 && state[0].kind() == types.Array {
		l.array = state[0].typ
	}
	loop := &jit.Loop{Statement: l.statement, Array: l.array, Function: l.in.jitFunction(f.function)}
	code, instructions, err := l.in.machine.CompileLoop(loop)
	traceJIT(fmt.Sprintf("loop at %v", l.statement.Pos()), code, instructions, err)
	l.code, l.refused = code, err != nil
	return err == nil
}

// jitFunction describes a function to the package jit.
func (in *Interpreter) jitFunction(function *Function) *jit.Function {
	f := &jit.Function{Origin: function}
	if function.code != nil { // nil for the top level of a module
		f.Literal = function.code.literal
	}
	f.Callee = func(location *ast.Location) *jit.Function {
		v := function.module.variables[location.Index]
		if v == nil || v.value.kind() != types.Function {
			return nil
		}
		// The type of a variable can be a function, and its value can change: only
		// those declared with fn are certain.
		called := v.value.asFunction()
		if called.code == nil || called.generic != nil || called.instance != nil || called.isMethod || !called.declared {
			return nil
		}
		return in.jitFunction(called)
	}
	f.Method = func(t *types.Type, name string) *jit.Function {
		method := in.methods[t][name]
		if t.Instance != nil || method == nil || method.code == nil {
			return nil
		}
		return in.jitFunction(method)
	}
	return f
}

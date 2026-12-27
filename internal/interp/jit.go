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

// jitMode is "off" to never compile functions to machine code, "trace" to print
// what happens to each one, and "dump" to also print the instructions.
var jitMode = os.Getenv("LOCH_JIT")

// arrayLayout describes Array to the generated code. An interface, such as ref,
// consists of two words: the type of the object, and its address.
var arrayLayout = jit.Layout{
	Numbers:   uint32(unsafe.Offsetof(Array{}.numbers)),
	Values:    uint32(unsafe.Offsetof(Array{}.values)),
	ValueSize: uint32(unsafe.Sizeof(Value{})),
	Reference: uint32(unsafe.Offsetof(Value{}.ref) + unsafe.Sizeof(uintptr(0))),
}

// jitMachine returns nil if nothing can be compiled.
func (in *Interpreter) jitMachine() *jit.Machine {
	if jitMode == "off" || in.session != nil {
		return nil
	}
	if in.machine == nil {
		machine, err := jit.NewMachine(maxCallDepth, arrayLayout)
		if err != nil {
			jitMode = "off"
			return nil
		}
		in.machine = machine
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

// nativeBits returns what the generated code needs of a value: the address of an
// array, or the data of a scalar.
func nativeBits(value *Value) uint64 {
	if array, ok := value.ref.(*Array); ok {
		return uint64(uintptr(unsafe.Pointer(array)))
	}
	return value.bits
}

// compiled returns an executor that calls the machine code of a function, or nil
// if it cannot be compiled: see the package jit.
func (in *Interpreter) compiled(function *Function) executor {
	machine := in.jitMachine()
	if machine == nil {
		return nil
	}
	code, instructions, err := machine.Compile(in.jitFunction(function))
	traceJIT(function.name, code, instructions, err)
	if err != nil {
		return nil
	}

	var interpreted executor // translated only if it is necessary
	return func(f *frame) outcome {
		for i := range code.Parameters {
			machine.SetArgument(i, nativeBits(&f.locals[i]))
		}
		// This call has already been counted by run.
		bits, ok := machine.Call(code, maxCallDepth-len(in.current.calls)+1)
		runtime.KeepAlive(f) // and the arrays in it
		if ok {
			f.result = Value{typ: code.Result, bits: bits}
			return outcome{kind: returned}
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
	executions int // since left was hotIterations
	refused    bool
	code       *jit.Code
	array      *types.Type // the only type of array for which the code is valid
}

const (
	hotIterations = 1000
	// minIterations is the average number of iterations below which entering the
	// generated code, which takes about as long as two or three interpreted
	// iterations, could cost more than it saves.
	minIterations = 8
)

func (in *Interpreter) hotLoop(statement ast.Stmt) *hotLoop {
	return &hotLoop{in: in, statement: statement, left: hotIterations, refused: in.jitMachine() == nil}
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
		machine.SetArgument(i, nativeBits(&state[i]))
	}
	for i, v := range l.code.Inputs {
		machine.SetArgument(len(state)+i, nativeBits(&f.locals[v.Index]))
	}
	_, ok := machine.Call(l.code, maxCallDepth-len(l.in.current.calls))
	runtime.KeepAlive(f) // and the arrays in it
	runtime.KeepAlive(state)
	if ok {
		for i, v := range l.code.Outputs {
			f.locals[v.Index] = Value{typ: v.Type, bits: machine.Result(i)}
		}
	}
	return ok
}

func (l *hotLoop) compile(f *frame, state []Value) bool {
	if hotIterations/l.executions < minIterations {
		l.left, l.executions = hotIterations, 0 // the next ones may be longer
		return false
	}
	if len(state) > 0 && state[0].kind() == types.Array {
		l.array = state[0].typ
	}
	loop := &jit.Loop{Statement: l.statement, Array: l.array, Callee: l.in.jitCallee(f.function)}
	code, instructions, err := l.in.machine.CompileLoop(loop)
	traceJIT(fmt.Sprintf("loop at %v", l.statement.Pos()), code, instructions, err)
	l.code, l.refused = code, err != nil
	return err == nil
}

func (in *Interpreter) jitFunction(function *Function) *jit.Function {
	return &jit.Function{Literal: function.code.literal, Callee: in.jitCallee(function)}
}

// jitCallee returns the function that finds those called by the given one.
func (in *Interpreter) jitCallee(function *Function) func(location *ast.Location) *jit.Function {
	return func(location *ast.Location) *jit.Function {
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
}

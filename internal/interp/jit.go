package interp

import (
	"fmt"
	"os"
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

// compiled returns an executor that calls the machine code of a function, or nil
// if it cannot be compiled: see the package jit.
func (in *Interpreter) compiled(function *Function) executor {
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
	machine := in.machine
	code, instructions, err := machine.Compile(in.jitFunction(function))
	if jitMode == "trace" || jitMode == "dump" {
		if err != nil {
			fmt.Fprintf(os.Stderr, "jit: %s: %v\n", function.name, err)
		} else {
			fmt.Fprintf(os.Stderr, "jit: %s: %d bytes\n", function.name, code.Size)
		}
		for _, instruction := range instructions {
			if jitMode == "dump" {
				fmt.Fprintf(os.Stderr, ".long 0x%08x\n", instruction)
			}
		}
	}
	if err != nil {
		return nil
	}

	var interpreted executor // translated only if it is necessary
	return func(f *frame) outcome {
		for i := range code.Parameters {
			// The frame keeps the arrays alive during the call.
			bits := f.locals[i].bits
			if array, ok := f.locals[i].ref.(*Array); ok {
				bits = uint64(uintptr(unsafe.Pointer(array)))
			}
			machine.SetArgument(i, bits)
		}
		// This call has already been counted by run.
		if bits, ok := machine.Call(code, maxCallDepth-len(in.current.calls)+1); ok {
			f.result = Value{typ: code.Result, bits: bits}
			return outcome{kind: returned}
		}
		if interpreted == nil {
			interpreted = in.translateBlock(function.code.literal.Body)
		}
		return interpreted(f)
	}
}

func (in *Interpreter) jitFunction(function *Function) *jit.Function {
	return &jit.Function{Literal: function.code.literal, Callee: func(location *ast.Location) *jit.Function {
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
	}}
}

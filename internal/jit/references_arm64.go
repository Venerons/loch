//go:build darwin || linux

package jit

import (
	"slices"
	"unsafe"

	"github.com/venerons/loch/internal/types"
)

// This file finds the references to objects in the registers and on the stack of the
// generated code, which the garbage collector does not know.
//
// The code can only be suspended at a call: that of the code that returns to Go, or
// those of the functions being executed, which wait for a result. For each call, the
// compiler describes where its function has references at that moment. The return
// addresses, which are on the stack, tell which calls are being executed.

// callPoint describes a call.
type callPoint struct {
	registers   []int // the variables that are references, as indexes of intRegisters
	temporaries []int // the same for the temporary values on the stack, from the last one
	saved       int   // how many of intRegisters the function saves when it begins
	outermost   bool  // the call is not in a function: the stack contains nothing else
}

// temporaryValue is a value in a temporary register.
type temporaryValue struct {
	register    register
	isReference bool
}

// callPoint describes a call at the current position. The temporary values are those
// that are put on the stack before it.
func (c *compiler) callPoint(temporaries []temporaryValue) callPoint {
	p := callPoint{saved: c.saved[0], outermost: c.function == nil || c.function.Literal == nil}
	for _, v := range slices.Concat(c.outside, c.scope) {
		if v.ready && isReference(v.Type) {
			p.registers = append(p.registers, slices.Index(intRegisters, v.register))
		}
	}
	for _, r := range c.arrays {
		p.registers = append(p.registers, slices.Index(intRegisters, r))
	}
	for i, v := range temporaries {
		if v.isReference {
			p.temporaries = append(p.temporaries, len(temporaries)-1-i)
		}
	}
	return p
}

// callAt emits a call, and records its description.
func (c *compiler) callAt(l *label, p callPoint) {
	c.call(l)
	c.points[len(c.code)] = p
}

// newTemporary describes a value of type t.
func newTemporary(r register, t *types.Type) temporaryValue {
	return temporaryValue{r, isReference(t)}
}

// The function suspend leaves on the stack, from the top, the float registers, those
// in intRegisters, the frame pointer and the return address. These are distances in
// words of 8 bytes.
var (
	suspendedInts  = len(floatRegisters)
	suspendedFrame = suspendedInts + len(intRegisters)
)

// pairOf returns the position of a register among those that the function save has
// put on the stack, before the given address. They are in pairs.
func pairOf(address, i int) int { return address - 2*(i/2+1) + i%2 }

// references finds the references while the code is suspended. The results are the
// words of the stack that contain them, which can also be 0, and all the others.
func (m *Machine) references() (found, others []*uint64) {
	stack := unsafe.Slice((*uint64)(unsafe.Pointer(&m.stack[0])), len(m.stack)/8)
	indexOf := func(address uintptr) int { return int(address-uintptr(unsafe.Pointer(&m.stack[0]))) / 8 }
	top := indexOf(m.context.nativeStack)
	isFound := make(map[int]bool)

	// Each function saves the registers that it uses, with the values of its callers.
	// We begin from the last one, which has them all, and go back to the first: at
	// each step, registers tells where those of a function are.
	frame := top + suspendedFrame
	registers := make([]int, len(intRegisters))
	for i := range registers {
		registers[i] = pairOf(frame, i)
	}
	for {
		// A frame begins with the frame pointer of the caller and the return address,
		// after which there are the temporary values of the caller.
		caller, returnAddress := uintptr(stack[frame]), uintptr(stack[frame+1])
		point, ok := m.points[returnAddress]
		if !ok {
			panic("the generated code contains an unknown call")
		}
		for _, i := range point.registers {
			isFound[registers[i]] = true
		}
		for _, i := range point.temporaries {
			isFound[frame+2+2*i] = true // each one takes two words
		}
		if point.outermost {
			break
		}
		frame = indexOf(caller)
		for i := range (point.saved + 1) / 2 * 2 {
			registers[i] = pairOf(frame, i)
		}
	}
	for i := top; i < len(stack); i++ {
		if isFound[i] {
			found = append(found, &stack[i])
		} else {
			others = append(others, &stack[i])
		}
	}
	return found, others
}

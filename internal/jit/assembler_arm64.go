//go:build darwin || linux

package jit

// register is a general register of the processor, X0 to X30. The number 31 is
// the stack pointer or a register that is always zero, depending on the
// instruction.
type register uint32

const (
	// X0 to X13 contain arguments, results and temporary values.
	lastTemporary register = 13
	depthLeft     register = 14 // how many other nested calls are possible
	fuel          register = 15 // see context.fuel
	scratch       register = 16 // for a single operation
	scratch2      register = 17
	// X18 is reserved by the operating system.
	// X19 to X25 and X27 contain the variables: see variableRegister.
	contextPointer register = 26
	// X28 is the current goroutine, which the signal handlers of Go need.
	framePointer register = 29
	linkRegister register = 30
	zero         register = 31
	stackPointer register = 31
)

// condition is the condition of a branch. Changing the lowest bit gives the
// opposite one.
type condition uint32

const (
	equal          condition = 0
	notEqual       condition = 1
	greaterOrEqual condition = 10
	less           condition = 11
	greater        condition = 12
	lessOrEqual    condition = 13
)

func (c condition) opposite() condition { return c ^ 1 }

// assembler collects instructions, each of 32 bits.
type assembler struct {
	code []uint32
}

// label is a position in the code, which can be used before it is known.
type label struct {
	position int   // -1 if it is not known
	uses     []int // the instructions to complete when it is known
}

func newLabel() *label { return &label{position: -1} }

func (a *assembler) emit(instruction uint32) { a.code = append(a.code, instruction) }

// bind puts a label at the current position.
func (a *assembler) bind(l *label) {
	l.position = len(a.code)
	for _, use := range l.uses {
		a.complete(use, l.position)
	}
	l.uses = nil
}

// branch emits an instruction whose target is a label.
func (a *assembler) branch(instruction uint32, l *label) {
	a.emit(instruction)
	if use := len(a.code) - 1; l.position >= 0 {
		a.complete(use, l.position)
	} else {
		l.uses = append(l.uses, use)
	}
}

// complete writes the distance between a branch and its target in the branch: 26
// bits for B and BL, 19 for the conditional ones.
func (a *assembler) complete(use, target int) {
	distance := uint32(target - use)
	if a.code[use]&0x7C000000 == 0x14000000 {
		a.code[use] |= distance & (1<<26 - 1)
	} else {
		a.code[use] |= distance & (1<<19 - 1) << 5
	}
}

func (a *assembler) jump(l *label)                   { a.branch(0x14000000, l) }           // B
func (a *assembler) call(l *label)                   { a.branch(0x94000000, l) }           // BL
func (a *assembler) jumpIf(c condition, l *label)    { a.branch(0x54000000|uint32(c), l) } // B.cond
func (a *assembler) jumpIfZero(r register, l *label) { a.branch(0xB4000000|uint32(r), l) } // CBZ
func (a *assembler) jumpIfNot0(r register, l *label) { a.branch(0xB5000000|uint32(r), l) } // CBNZ
func (a *assembler) ret()                            { a.emit(0xD65F03C0) }                // RET

// three emits an instruction such as ADD d, n, m.
func (a *assembler) three(instruction uint32, d, n, m register) {
	a.emit(instruction | uint32(m)<<16 | uint32(n)<<5 | uint32(d))
}

const (
	opAdd = 0x8B000000
	opSub = 0xCB000000
	opAnd = 0x8A000000
	opOr  = 0xAA000000
	opXor = 0xCA000000
	opMul = 0x9B007C00
	opDiv = 0x9AC00C00
)

func (a *assembler) compare(n, m register) { a.three(0xEB000000, zero, n, m) }

func (a *assembler) move(d, m register) {
	if d != m {
		a.three(opOr, d, zero, m)
	}
}

// remainder computes d = n - quotient*m.
func (a *assembler) remainder(d, n, m, quotient register) {
	a.three(0x9B008000|uint32(n)<<10, d, quotient, m)
}

// Instructions with a constant from 0 to maxImmediate. Unlike the others, they can
// also use the stack pointer, except compareConstant.

const maxImmediate = 1<<12 - 1

func (a *assembler) constant(instruction uint32, d, n register, value uint32) {
	a.emit(instruction | value<<10 | uint32(n)<<5 | uint32(d))
}

const (
	opAddConstant = 0x91000000
	opSubConstant = 0xD1000000
	opDecrement   = 0xF1000000 // SUBS, which also compares the result with 0
)

func (a *assembler) compareConstant(n register, value uint32) {
	a.constant(opDecrement, zero, n, value)
}

func (a *assembler) shiftLeft(d, n register, count uint32) {
	a.emit(0xD3400000 | (64-count)&63<<16 | (63-count)<<10 | uint32(n)<<5 | uint32(d))
}

func (a *assembler) shiftRight(d, n register, count uint32) {
	a.emit(0x9340FC00 | count<<16 | uint32(n)<<5 | uint32(d))
}

// load puts any constant in a register, 16 bits at a time.
func (a *assembler) load(d register, value uint64) {
	a.emit(0xD2800000 | uint32(value&0xFFFF)<<5 | uint32(d)) // MOVZ
	for part := uint32(1); part < 4; part++ {
		if bits := uint32(value >> (16 * part) & 0xFFFF); bits != 0 {
			a.emit(0xF2800000 | part<<21 | bits<<5 | uint32(d)) // MOVK
		}
	}
}

// set puts 1 in a register if the condition is true, and 0 otherwise.
func (a *assembler) set(d register, c condition) {
	a.emit(0x9A9F07E0 | uint32(c.opposite())<<12 | uint32(d))
}

// read and write access the memory at the given distance from a register.
func (a *assembler) read(d, base register, offset uint32) {
	a.emit(0xF9400000 | offset/8<<10 | uint32(base)<<5 | uint32(d))
}

func (a *assembler) write(s, base register, offset uint32) {
	a.emit(0xF9000000 | offset/8<<10 | uint32(base)<<5 | uint32(s))
}

// push and pop move two registers to and from the stack, whose pointer must always
// be a multiple of 16.
func (a *assembler) push(x, y register) {
	a.emit(0xA9BF0000 | uint32(y)<<10 | uint32(stackPointer)<<5 | uint32(x))
}

func (a *assembler) pop(x, y register) {
	a.emit(0xA8C10000 | uint32(y)<<10 | uint32(stackPointer)<<5 | uint32(x))
}

// address puts the address of a label that follows in a register.
func (a *assembler) address(d register, distance uint32) {
	a.emit(0x10000000 | distance<<5 | uint32(d)) // ADR, with the distance in instructions
}

//go:build darwin || linux

package jit

import "math"

// register is a general register of the processor, X0 to X30, or one for floats,
// from D0 to D31, whose numbers begin from firstFloat. The number 31 is the stack
// pointer or a register that is always zero, depending on the instruction.
type register uint32

const firstFloat register = 32

func (r register) isFloat() bool { return r >= firstFloat }

// bits returns the number of the register in its group, as instructions need it.
func (r register) bits() uint32 { return uint32(r) % 32 }

const (
	// X0 to X9 contain arguments, results and temporary values, and D0 to D9 too.
	lastTemporary          = 9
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
	floatScratch register = firstFloat + 30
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
	outOfRange     condition = 2 // greater or equal, if a negative int is a very large number
	lessOrEqual    condition = 13
	// For floats, less and lessOrEqual would be true if one of the operands is NaN.
	floatLess        condition = 4
	floatLessOrEqual condition = 9
	floatNotLess     condition = 5 // also true if one of the operands is NaN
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
	a.emit(instruction | m.bits()<<16 | n.bits()<<5 | d.bits())
}

// two emits an instruction with one operand, such as FNEG d, n.
func (a *assembler) two(instruction uint32, d, n register) {
	a.emit(instruction | n.bits()<<5 | d.bits())
}

const (
	opAdd = 0x8B000000
	opSub = 0xCB000000
	opAnd = 0x8A000000
	opOr  = 0xAA000000
	opXor = 0xCA000000
	opMul = 0x9B007C00
	opDiv = 0x9AC00C00

	opAddFloat = 0x1E602800
	opSubFloat = 0x1E603800
	opMulFloat = 0x1E600800
	opDivFloat = 0x1E601800

	opMoveFloat  = 0x1E604000 // between two float registers
	opNegFloat   = 0x1E614000
	opSqrtFloat  = 0x1E61C000
	opToBits     = 0x9E660000 // from a float register to a general one, as it is
	opFromBits   = 0x9E670000
	opIntToFloat = 0x9E620000 // SCVTF, which converts the number
	opFloatToInt = 0x9E780000 // FCVTZS, which gives the nearest int if there is none
)

func (a *assembler) compare(n, m register) {
	if n.isFloat() {
		a.emit(0x1E602000 | m.bits()<<16 | n.bits()<<5)
	} else {
		a.three(0xEB000000, zero, n, m)
	}
}

// move copies a register to another one. If they belong to different groups, the
// bits are the same but not the number that they represent.
func (a *assembler) move(d, m register) {
	switch {
	case d == m:
	case d.isFloat() && m.isFloat():
		a.two(opMoveFloat, d, m)
	case d.isFloat():
		a.two(opFromBits, d, m)
	case m.isFloat():
		a.two(opToBits, d, m)
	default:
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
	if d.isFloat() {
		a.emit(0xFD400000 | offset/8<<10 | uint32(base)<<5 | d.bits())
	} else {
		a.emit(0xF9400000 | offset/8<<10 | uint32(base)<<5 | uint32(d))
	}
}

func (a *assembler) write(s, base register, offset uint32) {
	if s.isFloat() {
		a.emit(0xFD000000 | offset/8<<10 | uint32(base)<<5 | s.bits())
	} else {
		a.emit(0xF9000000 | offset/8<<10 | uint32(base)<<5 | uint32(s))
	}
}

// readTwo reads two consecutive words.
func (a *assembler) readTwo(d, e, base register, offset uint32) {
	a.emit(0xA9400000 | offset/8<<15 | uint32(e)<<10 | uint32(base)<<5 | uint32(d))
}

// readIndexed reads the word with the given index, starting from a register.
func (a *assembler) readIndexed(d, base, index register) {
	if d.isFloat() {
		a.three(0xFC607800, d, base, index)
	} else {
		a.three(0xF8607800, d, base, index)
	}
}

// writeIndexed writes the word with the given index, starting from a register.
func (a *assembler) writeIndexed(s, base, index register) {
	if s.isFloat() {
		a.three(0xFC207800, s, base, index)
	} else {
		a.three(0xF8207800, s, base, index)
	}
}

// addShifted computes d = n + m<<count.
func (a *assembler) addShifted(d, n, m register, count uint32) {
	a.three(opAdd|count<<10, d, n, m)
}

// loadFloat puts a constant in a float register. The most common ones, such as 1, 2
// and 0.5, are part of the instruction: a sign, an exponent from -3 to 4 and 4 bits
// of fraction.
func (a *assembler) loadFloat(d register, value float64) {
	bits := math.Float64bits(value)
	sign, exponent, fraction := bits>>63, int(bits>>52&0x7FF)-1023, bits&(1<<52-1)
	if exponent >= -3 && exponent <= 4 && fraction&(1<<48-1) == 0 {
		encoded := uint32(sign<<7 | uint64((exponent-1)&7)<<4 | fraction>>48)
		a.emit(0x1E601000 | encoded<<13 | d.bits())
		return
	}
	if bits == 0 {
		a.move(d, zero)
		return
	}
	a.load(scratch, bits)
	a.move(d, scratch)
}

// push and pop move two registers of the same group to and from the stack, whose
// pointer must always be a multiple of 16.
func (a *assembler) push(x, y register) { a.pair(0xA9BF0000, 0x6DBF0000, x, y) }
func (a *assembler) pop(x, y register)  { a.pair(0xA8C10000, 0x6CC10000, x, y) }

func (a *assembler) pair(general, float uint32, x, y register) {
	instruction := general
	if x.isFloat() {
		instruction = float
	}
	a.emit(instruction | y.bits()<<10 | stackPointer.bits()<<5 | x.bits())
}

// address puts the address of a label that follows in a register.
func (a *assembler) address(d register, distance uint32) {
	a.emit(0x10000000 | distance<<5 | uint32(d)) // ADR, with the distance in instructions
}

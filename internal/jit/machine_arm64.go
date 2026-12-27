//go:build darwin || linux

package jit

import (
	"errors"
	"runtime"
	"slices"
	"syscall"
	"unsafe"
)

const (
	codeSize = 1 << 20

	// fuelPerTurn is the number of iterations and calls after which the generated
	// code returns to Go for a moment.
	fuelPerTurn = 1 << 16
)

// context is what the generated code and Go exchange. The assembly code and the
// constants below depend on the order of its fields.
type context struct {
	pc           uintptr // where to begin, or to resume
	goStack      uintptr // the stack pointers of the two sides
	nativeStack  uintptr
	framePointer uintptr // of Go
	returnTo     uintptr // the address after the call in the function enter
	status       uint64
	depth        uint64 // how many nested calls are still possible
	fuel         uint64
	values       [maxValues]uint64 // the arguments, then the results
	outer        [maxValues]uint64 // see Failure.Outer
	trace        uintptr           // where to write the next element of Machine.trace
}

const (
	contextPC          = 0
	contextGoStack     = 8
	contextNativeStack = 16
	contextReturnTo    = 32
	contextStatus      = 40
	contextDepth       = 48
	contextFuel        = 56
	contextValues      = 64
	contextOuter       = contextValues + 8*maxValues
	contextTrace       = contextOuter + 8*maxValues
)

// The values of context.status.
const (
	finished = iota
	gaveUp   // see the description of the package
	paused   // it must be resumed
	growing  // like paused, after enlarging the array in the first of context.values
	overflow // too many nested calls
	failed   // plus the index of an element of Code.failures
)

//go:noescape
func enter(c *context)

func synchronize(start, end uintptr)

// Machine contains the generated code and what is necessary to execute it. Only
// one goroutine at a time can use it.
type Machine struct {
	code    []byte // memory that can be either written or executed
	used    int
	stack   []byte
	context *context
	layout  Layout
	grow    func(array uint64)
	// trace contains the calls abandoned because of an error, from the innermost one:
	// they are indexes of Code.failures.
	trace  []uint64
	points map[uintptr]callPoint // by return address

	turn    uint64                                           // see fuelPerTurn
	inspect func(references, others []*uint64) (turn uint64) // see Verify
}

// NewMachine reserves the memory. The operating system only provides the part
// that is used. The function grow receives the address of an array, and makes room
// for at least another element.
func NewMachine(maxDepth int, layout Layout, grow func(array uint64)) (*Machine, error) {
	code, err := syscall.Mmap(-1, 0, codeSize, syscall.PROT_READ|syscall.PROT_WRITE, syscall.MAP_ANON|syscall.MAP_PRIVATE)
	if err != nil {
		return nil, err
	}
	stack, err := syscall.Mmap(-1, 0, (maxDepth+16)*maxFrameSize, syscall.PROT_READ|syscall.PROT_WRITE, syscall.MAP_ANON|syscall.MAP_PRIVATE)
	if err != nil {
		return nil, err
	}
	return &Machine{code: code, stack: stack, context: new(context), layout: layout, grow: grow, trace: make([]uint64, maxDepth+16),
		points: make(map[uintptr]callPoint), turn: fuelPerTurn}, nil
}

// install copies some instructions to the executable memory, and returns their
// address. The memory is never writable and executable at the same time.
func (m *Machine) install(instructions []uint32) (uintptr, error) {
	size := len(instructions) * 4
	if m.used+size > len(m.code) {
		return 0, errors.New("the memory for the generated code is full")
	}
	if err := syscall.Mprotect(m.code, syscall.PROT_READ|syscall.PROT_WRITE); err != nil {
		return 0, err
	}
	start := m.used
	copy(unsafe.Slice((*uint32)(unsafe.Pointer(&m.code[start])), len(instructions)), instructions)
	m.used += size
	if err := syscall.Mprotect(m.code, syscall.PROT_READ|syscall.PROT_EXEC); err != nil {
		return 0, err
	}
	address := uintptr(unsafe.Pointer(&m.code[start]))
	synchronize(address, address+uintptr(size))
	return address, nil
}

// Verify makes the generated code return to Go more often. Whenever it does, inspect
// receives the words that contain its registers and its stack: those that are
// references, according to the compiler, and all the others. It can change the latter,
// to find those that have been forgotten. It returns after how many iterations and
// calls the code must return to Go again, which is 1 at the beginning.
func (m *Machine) Verify(inspect func(references, others []*uint64) (turn uint64)) {
	m.turn, m.inspect = 1, inspect
}

// SetArgument sets an argument of the next call. For an array it is its address, and
// the caller must keep the array alive until the call returns.
func (m *Machine) SetArgument(i int, bits uint64) { m.context.values[i] = bits }

// Result returns a result of the last call.
func (m *Machine) Result(i int) uint64 { return m.context.values[i] }

// Failure describes the error that happened, if the last call failed.
func (m *Machine) Failure(code *Code) Failure {
	c := m.context
	results := func(variables []Variable, values []uint64) (list []Result) {
		for i, v := range variables {
			list = append(list, Result{v, values[i]})
		}
		return list
	}
	var f Failure
	count := (c.trace - uintptr(unsafe.Pointer(&m.trace[0]))) / 8
	for _, i := range slices.Backward(m.trace[:count]) {
		point := code.failures[i]
		f.Calls = append(f.Calls, FailedCall{point.node, point.callee})
		if len(f.Calls) == 1 {
			f.Outer = results(point.variables, c.outer[:])
		}
	}
	if c.status != overflow {
		point := code.failures[c.status-failed]
		f.Node, f.Variables = point.node, results(point.variables, c.values[:])
	}
	return f
}

// Call executes a function or a loop, which can make the given number of nested
// calls, including that of the function itself.
func (m *Machine) Call(code *Code, depth int) Outcome {
	c := m.context
	c.pc = code.entry
	c.nativeStack = uintptr(unsafe.Pointer(&m.stack[0])) + uintptr(len(m.stack))
	c.depth = uint64(depth)
	c.trace = uintptr(unsafe.Pointer(&m.trace[0]))
	for {
		c.fuel = m.turn
		enter(c)
		if m.inspect != nil && (c.status == paused || c.status == growing) {
			m.turn = m.inspect(m.references())
		}
		switch c.status {
		case finished:
			return Finished
		case gaveUp:
			return GaveUp
		case paused:
			// Go cannot interrupt the generated code, and until it returns the
			// garbage collector and the other goroutines may be waiting for it.
			runtime.Gosched()
		case growing:
			m.grow(c.values[0])
		default:
			return Failed
		}
	}
}

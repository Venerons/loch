//go:build darwin || linux

package jit

import (
	"errors"
	"runtime"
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
)

// The values of context.status.
const (
	finished = iota
	gaveUp   // see the description of the package
	paused   // it must be resumed
	failed   // plus the index of an element of Code.Failures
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
}

// NewMachine reserves the memory. The operating system only provides the part
// that is used.
func NewMachine(maxDepth int, layout Layout) (*Machine, error) {
	code, err := syscall.Mmap(-1, 0, codeSize, syscall.PROT_READ|syscall.PROT_WRITE, syscall.MAP_ANON|syscall.MAP_PRIVATE)
	if err != nil {
		return nil, err
	}
	stack, err := syscall.Mmap(-1, 0, (maxDepth+16)*maxFrameSize, syscall.PROT_READ|syscall.PROT_WRITE, syscall.MAP_ANON|syscall.MAP_PRIVATE)
	if err != nil {
		return nil, err
	}
	return &Machine{code: code, stack: stack, context: new(context), layout: layout}, nil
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

// SetArgument sets an argument of the next call. For an array it is its address, and
// the caller must keep the array alive until the call returns.
func (m *Machine) SetArgument(i int, bits uint64) { m.context.values[i] = bits }

// Result returns a result of the last call.
func (m *Machine) Result(i int) uint64 { return m.context.values[i] }

// Failure tells which error happened, if the last call failed.
func (m *Machine) Failure(code *Code) Failure { return code.Failures[m.context.status-failed] }

// Call executes a function or a loop, which can make the given number of nested
// calls, including that of the function itself.
func (m *Machine) Call(code *Code, depth int) Outcome {
	c := m.context
	c.pc = code.entry
	c.nativeStack = uintptr(unsafe.Pointer(&m.stack[0])) + uintptr(len(m.stack))
	c.depth = uint64(depth)
	for {
		c.fuel = fuelPerTurn
		enter(c)
		switch c.status {
		case finished:
			return Finished
		case gaveUp:
			return GaveUp
		case paused:
			// Go cannot interrupt the generated code, and until it returns the
			// garbage collector and the other goroutines may be waiting for it.
			runtime.Gosched()
		default:
			return Failed
		}
	}
}

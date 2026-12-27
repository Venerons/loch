package interp

import (
	"fmt"
	"unsafe"
)

// verifier verifies that the generated code knows where its references to objects are:
// see internal/jit/references_arm64.go. It is only used if Interpreter.JIT is "verify".
type verifier struct {
	frame *frame // of the function that has called the generated code
	state []Value
	// objects contains the addresses of all the objects that the code can use, which
	// are those that can be reached from the frame and the state. It is nil until it
	// is necessary.
	objects map[uint64]bool
	count   uint64 // of the calls to inspect

	// structs contains the addresses of those created for the code, by all the calls.
	structs map[uint64]bool
}

// forgotten replaces the references that the compiler has not declared. It is not a
// valid address, so the program stops if it uses one.
const forgotten = 0xBAD0

// begin must be called before each call to the generated code.
func (v *verifier) begin(f *frame, state []Value) { v.frame, v.state, v.objects = f, state, nil }

// inspect receives the words of the registers and of the stack: see Machine.Verify.
// The code returns to Go very often, but less and less in the programs that last long
// or have a large stack, which would otherwise never end.
func (v *verifier) inspect(references, others []*uint64) (turn uint64) {
	if v.objects == nil {
		v.objects = make(map[uint64]bool)
		v.visit(v.frame.locals)
		v.visit(v.state)
	}
	for _, word := range references {
		if *word != 0 && !v.isKnown(*word) {
			panic(fmt.Sprintf("the generated code takes %#x for a reference", *word))
		}
	}
	// The addresses that remain should be those of variables that no longer exist.
	for _, word := range others {
		if v.isKnown(*word) {
			*word = forgotten
		}
	}
	v.count++
	return 3 + v.count/1000 + uint64(len(others)/100)
}

func (v *verifier) isKnown(address uint64) bool { return v.objects[address] || v.structs[address] }

// created must be called when Go creates some structs for the generated code.
func (v *verifier) created(structs []unsafe.Pointer) {
	if v.structs == nil {
		v.structs = make(map[uint64]bool)
	}
	for _, address := range structs {
		v.structs[uint64(uintptr(address))] = true
	}
}

func (v *verifier) visit(values []Value) {
	for _, value := range values {
		switch object := value.ref.(type) {
		case *Array:
			if address := uint64(uintptr(unsafe.Pointer(object))); object != nil && !v.objects[address] {
				v.objects[address] = true
				v.visit(object.values)
			}
		case *Struct:
			if address := uint64(uintptr(unsafe.Pointer(object))); object != nil && !v.objects[address] {
				v.objects[address] = true
				v.visit(object.fields)
			}
		}
	}
}

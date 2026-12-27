//go:build !arm64 || !(darwin || linux)

package jit

import (
	"errors"
)

// Machine does nothing on the systems that are not supported.
type Machine struct{}

func NewMachine(int, Layout, Allocator) (*Machine, error) {
	return nil, errors.New("this system is not supported")
}

func (*Machine) Compile(*Function, int) (*Code, []uint32, error) {
	return nil, nil, unsupported("this system")
}
func (*Machine) CompileLoop(*Loop) (*Code, []uint32, error) {
	return nil, nil, unsupported("this system")
}
func (*Machine) Release()                {}
func (*Machine) Result(int) uint64       { return 0 }
func (*Machine) SetArgument(int, uint64) {}
func (*Machine) Call(*Code, int) Outcome { return GaveUp }
func (*Machine) Failure(*Code) Failure   { return Failure{} }

func (*Machine) Verify(func(references, others []*uint64) (turn uint64)) {}

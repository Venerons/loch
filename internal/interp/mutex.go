package interp

import (
	"slices"

	"github.com/venerons/loch/internal/token"
	"github.com/venerons/loch/internal/types"
)

// Mutex is the object that the values of type sync.Mutex refer to.
type Mutex struct {
	owner   *Task   // the task that has locked it, or nil
	waiting []*Task // those that want to lock it, in order of arrival
}

func (in *Interpreter) lock(pos token.Position, m *Mutex) {
	t := in.current
	switch m.owner {
	case nil:
		m.owner = t
		return
	case t:
		// It would wait for itself forever.
		throw(pos, types.LockError, "the mutex is already locked by this task")
	}
	m.waiting = append(m.waiting, t)
	defer func() {
		if m.owner != t { // the program has been terminated: see suspend
			m.waiting = slices.DeleteFunc(m.waiting, func(other *Task) bool { return other == t })
		}
	}()
	in.suspend(pos)
}

// unlock gives the mutex directly to the first task that is waiting. If it only
// woke it up, another task could lock the mutex first.
func (in *Interpreter) unlock(pos token.Position, m *Mutex) {
	switch m.owner {
	case in.current:
	case nil:
		throw(pos, types.LockError, "the mutex is not locked")
	default:
		throw(pos, types.LockError, "the mutex is locked by another task")
	}
	m.owner = nil
	if len(m.waiting) > 0 {
		m.owner = m.waiting[0]
		m.waiting = slices.Delete(m.waiting, 0, 1)
		in.wake(m.owner)
	}
}

func (in *Interpreter) mutexMember(x Value, name string) (value Value, found bool) {
	action := in.lock
	switch name {
	case "lock":
	case "unlock":
		action = in.unlock
	default:
		return nilValue, false
	}
	native := func(pos token.Position, _ []Value) []Value {
		action(pos, x.asMutex())
		return nil
	}
	return functionValue(&Function{name: name, typ: x.typ.Methods[name], native: native}), true
}

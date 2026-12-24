package interp

import (
	"slices"
	"time"

	"github.com/venerons/loch/internal/ast"
	"github.com/venerons/loch/internal/token"
	"github.com/venerons/loch/internal/types"
)

// Task is the object that task values refer to: a function call executed
// concurrently with the others. The main program is a task too, although no
// value refers to it.
type Task struct {
	number int    // 0 for the main program
	calls  []call // the functions being executed, from the outermost
	// base is the number of calls that precede the iterator being advanced, or 0:
	// see Interpreter.enter.
	base int
	// native is the last function implemented in Go that the task has called:
	// see Interpreter.resultType.
	native *Function

	ended   bool
	results []Value
	thrown  *Exception // if the function has ended with an exception
	// observed is true if wait has thrown the exception.
	observed bool
	waiters  []*Task // the tasks that have called wait, and may still be waiting

	// The fields that follow are used by the scheduler.

	resume     chan struct{}      // receives a value when it is the turn of the task
	waitingFor *Task              // set during a call to wait
	awaiting   *externalOperation // set during a call to await
	deadline   time.Time          // for the tasks in scheduler.sleeping
	blockedAt  token.Position     // the operation that has suspended the task
	// termination is set for the main program when the program must end.
	termination error
}

func newTask() *Task {
	return &Task{resume: make(chan struct{})}
}

// spawn starts a function call in a new task, which will run when the current
// one is suspended. If the task is detached, nobody can wait for it: an
// exception ends the program.
func (in *Interpreter) spawn(n *ast.Spawn, detached bool, f *frame) Value {
	function, arguments := in.prepareCall(n.Call, f)
	t := newTask()
	in.spawned++
	t.number = in.spawned
	in.unfinished[t] = true
	in.ready = append(in.ready, t)

	go func() {
		<-t.resume
		err := untilTermination(func() {
			t.thrown = in.attempt(func() {
				t.results = in.invoke(n.Call.Pos(), function, arguments)
			})
			if t.thrown != nil && detached {
				in.describe(t.thrown)
				panic(termination{t.thrown})
			}
		})
		in.end(t, err)
	}()

	typ := in.actual(n.Static)
	if typ == nil {
		typ = types.TaskOf(function.typ.Results...)
	}
	return Value{typ: typ, ref: t}
}

// end records that the current task has ended, and lets another one run. The
// error is not nil if the task has also ended the program.
func (in *Interpreter) end(t *Task, err error) {
	t.ended = true
	t.calls = nil
	delete(in.unfinished, t)
	for _, waiter := range t.waiters {
		if waiter.waitingFor == t {
			in.wake(waiter)
		}
	}
	t.waiters = nil

	switch {
	case err != nil:
		in.terminate(err)
	case t.thrown != nil:
		in.failed = append(in.failed, t)
	}
	in.resume(in.next())
}

// wait implements the method wait of tasks. The timeout is in seconds, and nil
// if there is none.
func (in *Interpreter) wait(pos token.Position, t *Task, timeout *float64) []Value {
	if !t.ended {
		current := in.current
		current.waitingFor = t
		if !slices.Contains(t.waiters, current) { // after a timeout, it is still there
			t.waiters = append(t.waiters, current)
		}
		if timeout != nil {
			in.wakeAfter(*timeout)
		}
		in.suspend(pos)
		if !t.ended {
			throw(pos, types.TimeoutError, "the task has not ended within %s seconds", types.FormatFloat(*timeout))
		}
	}
	if t.thrown != nil {
		t.observed = true
		panic(t.thrown)
	}
	return slices.Clone(t.results)
}

// unobserved returns the exceptions of the tasks that nobody has waited for, and
// forgets them.
func (in *Interpreter) unobserved() []error {
	var list []error
	for _, t := range in.failed {
		// The same exception may have ended several tasks, if some of them were
		// waiting for the others.
		if t.observed || slices.Contains(list, error(t.thrown)) {
			continue
		}
		if err := untilTermination(func() { in.describe(t.thrown) }); err != nil {
			list = append(list, err)
		}
		list = append(list, t.thrown)
	}
	in.failed = nil
	return list
}

func (in *Interpreter) taskMember(x Value, name string) (value Value, found bool) {
	if name != "wait" {
		return nilValue, false
	}
	return builtinMethod(x, name, func(pos token.Position, arguments []Value) []Value {
		switch len(arguments) {
		case 0:
			return in.wait(pos, x.asTask(), nil)
		case 1:
			timeout := arguments[0].asFloat()
			return in.wait(pos, x.asTask(), &timeout)
		}
		throw(pos, types.TypeError, "wait expects at most 1 arguments, not %d", len(arguments))
		return nil
	})
}

package interp

import (
	"fmt"
	"math"
	"slices"
	"strings"
	"time"

	"github.com/venerons/loch/internal/token"
)

// scheduler decides which task is executed (SPEC.md, "Cooperative scheduling").
//
// Each task has its own goroutine, because the interpreter calls itself
// recursively: the point reached by a task is the state of a Go stack. However,
// only one goroutine runs at a time, while the others wait for something on
// their channel Task.resume. A task runs until it calls suspend, which chooses
// the next one, wakes it up, and goes to sleep. It is like a relay race with a
// single baton, so the data of the interpreter needs no locks.
//
// The order in which tasks are executed only depends on the program, and on time
// if it uses it.
type scheduler struct {
	current *Task
	main    *Task // the main program, which runs in the goroutine of the caller

	ready      []*Task // those that can proceed, in the order in which they will
	sleeping   []*Task // those waiting for a point in time, the earliest first
	unfinished map[*Task]bool
	spawned    int // the number of tasks created so far

	// See await.
	pending   int                     // the number of tasks waiting for an external operation
	completed chan *externalOperation // the operations that have been completed
}

// externalOperation is something that happens outside the program, such as reading a
// file.
type externalOperation struct {
	task *Task // the one waiting for it
}

func newScheduler() scheduler {
	main := newTask()
	return scheduler{
		current: main, main: main, unfinished: map[*Task]bool{main: true},
		completed: make(chan *externalOperation),
	}
}

// suspend stops the current task until its next turn, and lets the others run in
// the meantime. Before calling it, the task must arrange for someone to wake it
// up. The position is the one of the operation that is waiting.
func (s *scheduler) suspend(pos token.Position) {
	t := s.current
	t.blockedAt = pos
	if next := s.next(); next != t {
		s.resume(next)
		<-t.resume
	}
	if err := t.termination; err != nil {
		t.termination = nil
		panic(termination{err})
	}
}

// resume wakes up a task, which becomes the current one. The caller must then
// stop, because only one goroutine can run.
func (s *scheduler) resume(t *Task) {
	s.current = t
	t.resume <- struct{}{}
}

// next chooses the task to be executed, and removes it from the queue. If no task
// can proceed, it waits for the completion of an external operation or for the
// point in time that the first of the sleeping tasks is waiting for.
func (s *scheduler) next() *Task {
	for {
		s.collect()
		now := time.Now()
		for len(s.sleeping) > 0 && !s.sleeping[0].deadline.After(now) {
			s.wake(s.sleeping[0])
		}
		if len(s.ready) > 0 {
			t := s.ready[0]
			s.ready[0] = nil // so that the garbage collector can free it
			s.ready = s.ready[1:]
			return t
		}
		var expired <-chan time.Time // nil if no task is sleeping: it never receives
		if len(s.sleeping) > 0 {
			expired = time.After(time.Until(s.sleeping[0].deadline))
		} else if s.pending == 0 {
			// No task can proceed, and nothing will ever change.
			s.terminate(s.deadlock())
			continue
		}
		select {
		case operation := <-s.completed:
			s.complete(operation)
		case <-expired:
		}
	}
}

// await executes a Go function that may take a long time, because it waits for
// something external to the program such as a disk or a terminal, and lets the
// other tasks run in the meantime.
//
// The function is executed in a goroutine of its own, at the same time as Loch
// code: it must not use the interpreter or any Loch object. When it returns, the
// goroutine waits until the scheduler receives the operation from the channel,
// which only happens when a task is looking for the next one to execute. So,
// also in this case, the data of the scheduler needs no locks.
func (s *scheduler) await(pos token.Position, function func()) {
	o := &externalOperation{task: s.current}
	o.task.awaiting = o
	s.pending++
	go func() {
		function()
		s.completed <- o
	}()
	s.suspend(pos)
}

// collect receives the operations that have been completed, without waiting for
// the others.
func (s *scheduler) collect() {
	for s.pending > 0 {
		select {
		case operation := <-s.completed:
			s.complete(operation)
		default:
			return
		}
	}
}

// complete wakes up the task that was waiting for an operation. It may have
// stopped waiting, if it is the main program of an interactive session, and the
// entry that started the operation has been terminated.
func (s *scheduler) complete(o *externalOperation) {
	if o.task.awaiting == o {
		s.wake(o.task)
	}
}

// wake puts a task that is waiting at the end of the queue of those that can
// proceed.
func (s *scheduler) wake(t *Task) {
	s.stopWaiting(t)
	s.ready = append(s.ready, t)
}

// stopWaiting cancels what a suspended task is waiting for: an external
// operation, or the end of another task, the expiration of a timeout, or both.
func (s *scheduler) stopWaiting(t *Task) {
	if t.awaiting != nil {
		t.awaiting = nil
		s.pending--
	}
	t.waitingFor = nil
	if i := slices.Index(s.sleeping, t); i >= 0 {
		s.sleeping = slices.Delete(s.sleeping, i, i+1)
	}
}

// wakeAfter arranges for the current task to be woken up when some seconds have
// passed.
func (s *scheduler) wakeAfter(seconds float64) {
	// The largest duration in Go is about 292 years.
	duration := time.Duration(math.MaxInt64)
	switch nanoseconds := seconds * float64(time.Second); {
	case !(nanoseconds > 0): // also if it is NaN
		duration = 0
	case nanoseconds < math.MaxInt64:
		duration = time.Duration(nanoseconds)
	}
	t := s.current
	t.deadline = time.Now().Add(duration)
	// After those with the same deadline, which have been waiting for longer.
	i := len(s.sleeping)
	for i > 0 && s.sleeping[i-1].deadline.After(t.deadline) {
		i--
	}
	s.sleeping = slices.Insert(s.sleeping, i, t)
}

// termination is the Go panic that ends the program because of an error that
// cannot be caught, or of a call to os.exit. Unlike an exception, it executes no deferred calls.
type termination struct {
	err error
}

// terminate ends the program with an error. Since it is the main program that
// must end, whichever task has found the error, it is the next to be executed:
// see suspend.
func (s *scheduler) terminate(err error) {
	s.stopWaiting(s.main)
	s.ready = slices.DeleteFunc(s.ready, func(t *Task) bool { return t == s.main })
	s.main.termination = err
	s.ready = slices.Insert(s.ready, 0, s.main)
}

// untilTermination executes an action, and returns the error that has ended the
// program, if any.
func untilTermination(action func()) (err error) {
	defer func() {
		if r := recover(); r != nil {
			t, ok := r.(termination)
			if !ok {
				panic(r) // a bug in the interpreter
			}
			err = t.err
		}
	}()
	action()
	return nil
}

// Deadlock is the error that ends a program when no task can proceed.
type Deadlock struct {
	pos   token.Position // where the main program is blocked
	trace string
}

func (d *Deadlock) Error() string       { return d.pos.String() + ": " + d.Description() }
func (d *Deadlock) Description() string { return "deadlock: no task can proceed" }

// StackTrace tells where the main program and each task are blocked.
func (d *Deadlock) StackTrace() string { return d.trace }

// maxBlockedTasks is the number of tasks described when there is a deadlock.
const maxBlockedTasks = 10

func (s *scheduler) deadlock() *Deadlock {
	var blocked []*Task
	for t := range s.unfinished {
		blocked = append(blocked, t)
	}
	// The main program is the first one.
	slices.SortFunc(blocked, func(a, b *Task) int { return a.number - b.number })

	var trace strings.Builder
	for i, t := range blocked {
		if i == maxBlockedTasks {
			fmt.Fprintf(&trace, "%d more tasks are blocked\n", len(blocked)-i)
			break
		}
		if t == s.main {
			trace.WriteString("the main program is blocked:\n")
		} else {
			trace.WriteString("a task is blocked:\n")
		}
		trace.WriteString(formatTrace(t.stackAt(t.blockedAt)))
	}
	return &Deadlock{pos: s.main.blockedAt, trace: trace.String()}
}

package interp

import (
	"math/rand/v2"
	"slices"

	"github.com/venerons/loch/internal/ast"
	"github.com/venerons/loch/internal/token"
	"github.com/venerons/loch/internal/types"
)

// Channel is the object that channel values refer to.
//
// At least one of the three lists is always empty: nobody waits to receive if
// there are values, and nobody waits to send if there is room in the buffer or
// someone who receives.
type Channel struct {
	capacity  int64
	buffer    []Value // the values sent and not received yet, up to the capacity
	closed    bool
	senders   []*waiting
	receivers []*waiting
}

// operation is a value to send, or to receive, on a channel.
type operation struct {
	channel *Channel
	isSend  bool
	value   Value // to send
}

// selection is a task waiting until one of some operations can be performed: a
// single one for the methods send and receive, any number for a select.
type selection struct {
	task       *Task
	operations []operation

	// The outcome, set by the task that has made an operation possible.
	chosen int // -1 while waiting
	value  Value
	ok     bool
}

// waiting is an operation of a selection, in one of the lists of its channel.
type waiting struct {
	*selection
	index int
}

// newChannel creates a channel. The capacity is nil if it is not given.
func newChannel(pos token.Position, t *types.Type, capacity *Value) Value {
	ch := &Channel{}
	if capacity != nil {
		ch.capacity = store(pos, *capacity, types.IntType, "the capacity of a channel").asInt()
		if ch.capacity < 0 {
			throw(pos, types.ChannelError, "the capacity %d is negative", ch.capacity)
		}
	}
	return Value{typ: t, ref: ch}
}

// canProceed reports whether an operation can be performed without waiting.
func (o operation) canProceed() bool {
	ch := o.channel
	if o.isSend {
		return ch.closed || len(ch.receivers) > 0 || int64(len(ch.buffer)) < ch.capacity
	}
	return ch.closed || len(ch.senders) > 0 || len(ch.buffer) > 0
}

// perform executes an operation that can proceed. When receiving, ok is false if
// the channel is closed and empty; when sending, if it is closed.
func (in *Interpreter) perform(o operation) (value Value, ok bool) {
	ch := o.channel
	if o.isSend {
		switch {
		case ch.closed:
			return nilValue, false
		case len(ch.receivers) > 0:
			in.complete(&ch.receivers, o.value, true)
		default:
			ch.buffer = append(ch.buffer, o.value)
		}
		return nilValue, true
	}

	// The first sender that is waiting, if there is one, has the value that
	// comes after those in the buffer, and now there is room for it.
	if len(ch.senders) > 0 {
		sender := ch.senders[0]
		ch.buffer = append(ch.buffer, sender.operations[sender.index].value)
		in.complete(&ch.senders, nilValue, true)
	}
	if len(ch.buffer) == 0 {
		return nilValue, false
	}
	value = ch.buffer[0]
	ch.buffer[0] = nilValue // so that the garbage collector can free it
	ch.buffer = ch.buffer[1:]
	return value, true
}

// complete gives an outcome to the first operation of a list, and wakes up the
// task that was waiting for it.
func (in *Interpreter) complete(list *[]*waiting, value Value, ok bool) {
	first := (*list)[0]
	(*list)[0] = nil
	*list = (*list)[1:]
	first.chosen, first.value, first.ok = first.index, value, ok
	if len(first.operations) > 1 {
		first.withdraw() // the other operations will not be performed
	}
	in.wake(first.task)
}

// withdraw removes the operations of a selection from the lists of the channels.
func (sel *selection) withdraw() {
	isOurs := func(w *waiting) bool { return w.selection == sel }
	for _, o := range sel.operations {
		o.channel.senders = slices.DeleteFunc(o.channel.senders, isOurs)
		o.channel.receivers = slices.DeleteFunc(o.channel.receivers, isOurs)
	}
}

// choose performs one of some operations, chosen at random among those that can
// proceed. If there are none, it waits or, if mayWait is false, it returns -1. It
// also returns the outcome of the operation: see perform.
func (in *Interpreter) choose(pos token.Position, operations []operation, mayWait bool) (chosen int, value Value, ok bool) {
	var possible []int
	for i, o := range operations {
		if o.canProceed() {
			possible = append(possible, i)
		}
	}
	if len(possible) > 0 {
		chosen = possible[rand.IntN(len(possible))]
		value, ok = in.perform(operations[chosen])
		return chosen, value, ok
	}
	if !mayWait {
		return -1, nilValue, false
	}

	sel := &selection{task: in.current, operations: operations, chosen: -1}
	for i, o := range operations {
		w := &waiting{sel, i}
		if o.isSend {
			o.channel.senders = append(o.channel.senders, w)
		} else {
			o.channel.receivers = append(o.channel.receivers, w)
		}
	}
	defer func() {
		if sel.chosen < 0 { // the program has been terminated: see suspend
			sel.withdraw()
		}
	}()
	in.suspend(pos)
	return sel.chosen, sel.value, sel.ok
}

func (in *Interpreter) send(pos token.Position, ch *Channel, value Value) {
	if _, _, ok := in.choose(pos, []operation{{channel: ch, isSend: true, value: value}}, true); !ok {
		throw(pos, types.ChannelError, "cannot send on a closed channel")
	}
}

// receive returns the next value. If the channel is closed, ok is false.
func (in *Interpreter) receive(pos token.Position, ch *Channel) (value Value, ok bool) {
	_, value, ok = in.choose(pos, []operation{{channel: ch}}, true)
	return value, ok
}

func (in *Interpreter) closeChannel(pos token.Position, ch *Channel) {
	if ch.closed {
		throw(pos, types.ChannelError, "the channel is already closed")
	}
	ch.closed = true
	for len(ch.receivers) > 0 {
		in.complete(&ch.receivers, nilValue, false)
	}
	for len(ch.senders) > 0 {
		in.complete(&ch.senders, nilValue, false)
	}
}

func (in *Interpreter) channelMember(x Value, name string) (value Value, found bool) {
	ch := x.asChannel()
	switch name {
	case "send":
		return builtinMethod(x, name, func(pos token.Position, arguments []Value) []Value {
			in.send(pos, ch, arguments[0])
			return nil
		})
	case "receive":
		return builtinMethod(x, name, func(pos token.Position, _ []Value) []Value {
			value, _ := in.receive(pos, ch)
			return []Value{value}
		})
	case "close":
		return builtinMethod(x, name, func(pos token.Position, _ []Value) []Value {
			in.closeChannel(pos, ch)
			return nil
		})
	}
	return nilValue, false
}

func (in *Interpreter) executeSelect(n *ast.Select, s *scope) outcome {
	var operations []operation
	var clauses []*ast.SelectCase // those of the operations
	var chosen *ast.SelectCase    // the default clause, unless there is a better one
	for _, clause := range n.Cases {
		if clause.Default {
			chosen = clause
			continue
		}
		channel := in.evaluate(clause.Channel, s)
		switch channel.kind() {
		case types.Channel:
		case types.Nil:
			throw(clause.Channel.Pos(), types.NilError, "a case of select requires a channel, not nil")
		default:
			throw(clause.Channel.Pos(), types.TypeError, "a case of select requires a channel, not %s", channel.typeName())
		}
		o := operation{channel: channel.asChannel()}
		if clause.Value != nil {
			o.isSend = true
			o.value = store(clause.Value.Pos(), in.evaluate(clause.Value, s), channel.typ.Element, "the channel")
		}
		operations = append(operations, o)
		clauses = append(clauses, clause)
	}

	index, value, ok := in.choose(n.Pos(), operations, chosen == nil)
	if index >= 0 {
		chosen = clauses[index]
		if operations[index].isSend && !ok {
			throw(chosen.Channel.Pos(), types.ChannelError, "cannot send on a closed channel")
		}
	}
	s = newScope(s)
	if chosen.Name != "" {
		in.declare(chosen.Name, in.actual(chosen.Variable), value, s)
	}
	return in.executeClause(chosen.Body, n.Label, s)
}

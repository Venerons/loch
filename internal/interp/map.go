package interp

import (
	"math"

	"github.com/venerons/loch/internal/types"
)

// Map is the object that map values, including dynamic objects, refer to. It is
// a hash map that remembers the order in which its keys were inserted.
//
// The entries form a circular doubly linked list, in insertion order, which
// begins and ends with root, a dummy entry. A Go map finds the entry of a key.
type Map struct {
	index map[Value]*mapEntry
	root  mapEntry
}

type mapEntry struct {
	key, value     Value
	previous, next *mapEntry
	deleted        bool
}

func newMap() *Map {
	m := &Map{index: make(map[Value]*mapEntry)}
	m.root.previous = &m.root
	m.root.next = &m.root
	return m
}

// indexKey returns the value that represents a key in the index. Numbers that
// are equal must be the same key even if their types differ, so all those with
// an integer value are represented as int. The same goes for strings of declared
// types.
func indexKey(key Value) Value {
	switch key.kind() {
	case types.Int, types.Byte:
		return intValue(key.asInt())
	case types.Float:
		f := key.asFloat()
		if f == math.Trunc(f) && f >= -(1<<63) && f < 1<<63 {
			return intValue(int64(f))
		}
	case types.String:
		return stringValue(key.asString())
	}
	return key
}

func (m *Map) length() int { return len(m.index) }

func (m *Map) get(key Value) (value Value, found bool) {
	if entry, ok := m.index[indexKey(key)]; ok {
		return entry.value, true
	}
	return nilValue, false
}

func (m *Map) set(key, value Value) {
	k := indexKey(key)
	if entry, ok := m.index[k]; ok {
		entry.value = value
		return
	}
	last := m.root.previous
	entry := &mapEntry{key: key, value: value, previous: last, next: &m.root}
	last.next = entry
	m.root.previous = entry
	m.index[k] = entry
}

func (m *Map) delete(key Value) {
	k := indexKey(key)
	entry, ok := m.index[k]
	if !ok {
		return
	}
	entry.previous.next = entry.next
	entry.next.previous = entry.previous
	entry.deleted = true // but it keeps its links: see after
	delete(m.index, k)
}

func (m *Map) clear() {
	for entry := m.first(); entry != nil; entry = m.after(entry) {
		m.delete(entry.key)
	}
}

// first returns the first entry of the map, or nil if the map is empty.
func (m *Map) first() *mapEntry {
	return m.after(&m.root)
}

// after returns the entry that follows the given one, or nil at the end.
//
// The program may modify the map while iterating over it, so the given entry
// may have been deleted in the meantime. In this case, go back to the nearest
// entry before it that is still in the map: what follows it is what followed
// the deleted entry. The search always ends, because root is never deleted.
func (m *Map) after(entry *mapEntry) *mapEntry {
	for entry.deleted {
		entry = entry.previous
	}
	if entry.next == &m.root {
		return nil
	}
	return entry.next
}

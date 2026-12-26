package interp

import (
	"math"

	"github.com/venerons/loch/internal/types"
)

// Map is the object that map values, including dynamic objects, refer to. It is
// a hash map that remembers the order in which its keys were inserted.
//
// The entries form a circular doubly linked list, in insertion order, which
// begins and ends with root, a dummy entry. Go maps find the entry of a key.
// Those for strings and integers, which are most of the keys, are separate,
// because Go computes the hash of a string or of an int64 much faster than that
// of a Value. Each of the three is nil until it has an entry.
type Map struct {
	texts    map[string]*mapEntry
	integers map[int64]*mapEntry
	others   map[Value]*mapEntry
	root     mapEntry
}

type mapEntry struct {
	key, value     Value
	previous, next *mapEntry
	deleted        bool
}

func newMap() *Map {
	m := &Map{}
	m.root.previous = &m.root
	m.root.next = &m.root
	return m
}

// indexKey returns the value that represents a key in the Go maps. Numbers that
// are equal must be the same key even if their types differ, so a float with an
// integer value is represented as an int. The types of strings and integers do
// not matter, since only their data is used to find them.
func indexKey(key Value) Value {
	if key.kind() == types.Float {
		f := key.asFloat()
		if f == math.Trunc(f) && f >= -(1<<63) && f < 1<<63 {
			return intValue(int64(f))
		}
	}
	return key
}

func (m *Map) length() int { return len(m.texts) + len(m.integers) + len(m.others) }

// find returns the entry of a key, or nil if there is none.
func (m *Map) find(key Value) *mapEntry {
	switch k := indexKey(key); k.kind() {
	case types.String:
		return m.texts[k.asString()]
	case types.Int, types.Byte:
		return m.integers[k.asInt()]
	default:
		return m.others[k]
	}
}

func (m *Map) get(key Value) (value Value, found bool) {
	if entry := m.find(key); entry != nil {
		return entry.value, true
	}
	return nilValue, false
}

func (m *Map) set(key, value Value) {
	if entry := m.find(key); entry != nil {
		entry.value = value
		return
	}
	last := m.root.previous
	entry := &mapEntry{key: key, value: value, previous: last, next: &m.root}
	last.next = entry
	m.root.previous = entry
	switch k := indexKey(key); k.kind() {
	case types.String:
		insert(&m.texts, k.asString(), entry)
	case types.Int, types.Byte:
		insert(&m.integers, k.asInt(), entry)
	default:
		insert(&m.others, k, entry)
	}
}

// insert adds an entry to one of the Go maps, which is created if necessary.
func insert[K comparable](entries *map[K]*mapEntry, key K, entry *mapEntry) {
	if *entries == nil {
		*entries = make(map[K]*mapEntry)
	}
	(*entries)[key] = entry
}

func (m *Map) delete(key Value) {
	entry := m.find(key)
	if entry == nil {
		return
	}
	entry.previous.next = entry.next
	entry.next.previous = entry.previous
	entry.deleted = true // but it keeps its links: see after
	switch k := indexKey(key); k.kind() {
	case types.String:
		delete(m.texts, k.asString())
	case types.Int, types.Byte:
		delete(m.integers, k.asInt())
	default:
		delete(m.others, k)
	}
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

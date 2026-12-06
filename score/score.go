// Package score is what a host sends the engine, described once: the reader
// every host shares, and the writer that goes the other way.
//
// A host speaks in plain values: a map[string]any, a []any, an int64, a
// float64, a string, a bool, or nil. Each kind of host has a door that turns
// what it holds into those, and none of the doors is here: let-go's values
// (package letgo), a JavaScript object (package jsbind), or text, which Read
// takes as EDN. A JSON object decoded into the same values would do as well,
// since a name may be written :reed or "reed" and a key the same.
//
// What the values mean is described in a table for each kind of thing (the
// grid's is in theme.go): a key, how its value is read, and how it is
// written. The reader and the writer both walk the table, so a key cannot be
// read by one host and not another, or written and not read back.
//
// Nothing here runs while audio renders. A host reads, and hands the engine
// the finished value.
package score

import (
	"errors"
	"fmt"
	"sort"
	"strings"
)

// Keyword is a name written :reed. A reader takes a Keyword or a string where
// it wants a name; the writer writes names as Keywords, so that EDN shows
// them as lg does.
type Keyword string

// Symbol is a bare word in EDN, as def in (def title {...}). No reader takes
// one: it is here so that a caller can look past a form's head.
type Symbol string

// Pairs is a map with its keys in an order, which a map[string]any has not.
// The writers hand it back, so that a grid is written lead first; a reader
// takes it as it takes a map.
type Pairs []Pair

// Pair is one key of a Pairs and its value.
type Pair struct {
	Key   string
	Value any
}

// field is one key of a kind of thing: how its value is read into a T, and
// how a T's is written. write answers nil for a value that goes unwritten,
// as a key left out is read.
type field[T any] struct {
	key   string
	read  func(dst *T, v any) error
	write func(src *T) any
}

// readFields reads a map into dst by the table. A key the table lacks is an
// error: a misspelled lane would otherwise play as a rest. Keys are read in
// the table's order, so a map wrong twice over says the same thing each time.
func readFields[T any](what string, v any, fields []field[T], dst *T) error {
	m, ok := asMap(v)
	if !ok {
		return errors.New("not a map")
	}
	known := make(map[string]bool, len(fields))
	for _, f := range fields {
		known[f.key] = true
		if x := m[f.key]; x != nil {
			if err := f.read(dst, x); err != nil {
				return err
			}
		}
	}
	var unknown []string
	for k := range m {
		if !known[k] {
			unknown = append(unknown, ":"+k)
		}
	}
	if len(unknown) > 0 {
		sort.Strings(unknown)
		keys := make([]string, len(fields))
		for i, f := range fields {
			keys[i] = ":" + f.key
		}
		return fmt.Errorf("%s is not a key of %s (%s)", strings.Join(unknown, ", "), what, strings.Join(keys, " "))
	}
	return nil
}

// writeFields writes src by the table, in the table's order.
func writeFields[T any](fields []field[T], src *T) Pairs {
	var out Pairs
	for _, f := range fields {
		if v := f.write(src); v != nil {
			out = append(out, Pair{f.key, v})
		}
	}
	return out
}

func asMap(v any) (map[string]any, bool) {
	switch m := v.(type) {
	case map[string]any:
		return m, true
	case Pairs:
		out := make(map[string]any, len(m))
		for _, p := range m {
			out[p.Key] = p.Value
		}
		return out, true
	}
	return nil, false
}

// name reads a name, written :reed or "reed".
func name(v any) (string, bool) {
	switch s := v.(type) {
	case Keyword:
		return string(s), true
	case string:
		return s, true
	}
	return "", false
}

// integer reads a whole number. A float that is one counts: JavaScript has
// no other kind of number.
func integer(v any) (int, bool) {
	switch n := v.(type) {
	case int64:
		return int(n), true
	case int:
		return n, true
	case float64:
		if n == float64(int(n)) {
			return int(n), true
		}
	}
	return 0, false
}

// show writes a value into an error as a host would have written it.
func show(v any) string { return Write(v) }

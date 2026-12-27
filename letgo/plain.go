package letgo

import (
	"fmt"

	"github.com/nooga/let-go/pkg/vm"

	"github.com/mparrett/undertone/score"
)

// plain is an lg value as the plain values package score reads: this
// binding's door into the reader every host shares. A map's keys become
// strings, written :lead or "lead"; a vector becomes a slice; a keyword stays
// a name. Anything else lg has (a function, a lazy seq) is passed through as
// it is, for the reader to refuse by name.
func plain(v vm.Value) any {
	switch t := v.(type) {
	case nil, *vm.Nil:
		return nil
	case vm.Boolean:
		return bool(t)
	case vm.Int:
		return int64(t)
	case vm.Float:
		return float64(t)
	case vm.String:
		return string(t)
	case vm.Keyword:
		return score.Keyword(t)
	case vm.Symbol:
		return score.Symbol(t)
	case *vm.PersistentMap:
		out := make(map[string]any, t.RawCount())
		s := t.Seq()
		for i := 0; i < t.RawCount(); i++ {
			e, ok := s.First().(vm.MapEntry)
			if !ok {
				break
			}
			switch k := e.Key.(type) {
			case vm.Keyword:
				out[string(k)] = plain(e.Value)
			case vm.String:
				out[string(k)] = plain(e.Value)
			default:
				// no key of the reader's is written this way, so it is
				// reported as one it does not know
				out[k.String()] = plain(e.Value)
			}
			s = s.More()
		}
		return out
	}
	if vec, ok := asVec(v); ok {
		out := make([]any, len(vec))
		for i, e := range vec {
			out[i] = plain(e)
		}
		return out
	}
	return v
}

// unplain is a plain value as lg holds it: the way back out of the door, for
// what the reader answers with. A name is a keyword, a map's keys are too.
func unplain(v any) vm.Value {
	switch t := v.(type) {
	case nil:
		return vm.NIL
	case vm.Value:
		return t
	case bool:
		return vm.Boolean(t)
	case int64:
		return vm.Int(t)
	case int:
		return vm.Int(t)
	case float64:
		return vm.Float(t)
	case string:
		return vm.String(t)
	case score.Keyword:
		return vm.Keyword(t)
	case score.Symbol:
		return vm.Symbol(t)
	case score.Pairs:
		kvs := make([]vm.Value, 0, 2*len(t))
		for _, p := range t {
			kvs = append(kvs, vm.Keyword(p.Key), unplain(p.Value))
		}
		return vm.NewPersistentMap(kvs)
	case map[string]any:
		kvs := make([]vm.Value, 0, 2*len(t))
		for k, e := range t {
			kvs = append(kvs, vm.Keyword(k), unplain(e))
		}
		return vm.NewPersistentMap(kvs)
	case []any:
		out := make([]vm.Value, len(t))
		for i, e := range t {
			out[i] = unplain(e)
		}
		return vm.NewArrayVector(out)
	}
	panic(fmt.Sprintf("letgo: no lg value for a %T", v))
}

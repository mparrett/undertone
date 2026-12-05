package letgo

import (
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

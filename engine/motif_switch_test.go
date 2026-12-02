package engine

import "testing"

// Spike: the arc's parts may be switched mid-pattern (the grid page's arc
// button sends SetParametersNow), while the state planned at the last
// boundary still says what was on. Every switch between off, phrasing,
// memory and both must play on; phrasing to memory once took a nil Phrasing
// into the layer drops.
func TestArcSwitchedMidPattern(t *testing.T) {
	tm, ok := TemperamentFor("dungeon")
	if !ok {
		t.Fatal("the dungeon has no temperament")
	}
	with := func(phrasing, memory bool) Params {
		p, _ := DeriveMood("dungeon", 7, 1, 0.3)
		// a mood's temperament plays by default: say which parts do
		p.NoPhrasing, p.NoMemory = !phrasing, !memory
		if phrasing {
			p.Phrasing = &tm.Phrasing
		}
		if memory {
			p.Memory = &tm.Memory
		}
		return p
	}
	modes := []struct {
		name             string
		phrasing, memory bool
	}{{"off", false, false}, {"phrasing", true, false}, {"memory", false, true}, {"both", true, true}}
	for _, from := range modes {
		for _, to := range modes {
			t.Run(from.name+" to "+to.name, func(t *testing.T) {
				s := NewSynth(with(from.phrasing, from.memory))
				playedRMS(s, 5) // into a later pattern, partway through it
				s.SetParametersNow(with(to.phrasing, to.memory))
				playedRMS(s, 12)
			})
		}
	}
}

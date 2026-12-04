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
				s.SetParameters(with(to.phrasing, to.memory), AtOnce)
				playedRMS(s, 12)
			})
		}
	}
}

// A SetParametersNow that turns memory off and also changes phrasing's
// values takes the new phrasing at once: only what was switched waits for
// the boundary.
func TestNowTakesPhrasingValuesThoughMemoryToggles(t *testing.T) {
	p, _ := DeriveMood("overworld", 3, 1, 0.2)
	if p.MoodPhrasing == nil || p.MoodMemory == nil {
		t.Skip("overworld has no temperament to switch")
	}
	s := NewSynth(p)
	pattern := float64(rows*s.samplesPerRow) / SampleRate
	playedRMS(s, 2.4*pattern)
	ph := *p.MoodPhrasing
	ph.Ease = 0.75
	p.Phrasing, p.NoMemory = &ph, true
	s.SetParameters(p, AtOnce)
	playedRMS(s, 0.2*pattern)
	if got := s.motif.ph.Ease; got != 0.75 {
		t.Errorf("phrasing's ease is %v after the change, want 0.75 at once", got)
	}
	if !s.motif.mem {
		t.Errorf("memory went off mid-pattern, want it to wait for the boundary")
	}
	playedRMS(s, pattern)
	if s.motif.mem {
		t.Errorf("memory is still on a pattern after it was turned off")
	}
}

package engine

import (
	"fmt"
	"slices"
	"testing"
)

// Spike: Feel under the arc. Feel shapes how a theme's own lead and bass are
// struck (when, and how hard); the arc shapes the bed. With Feel raised, the
// authored notes should land on the same frames at the same gains whatever
// part of the arc is on, and still differ from Feel at 0. Moving Feel
// mid-pattern with the arc on must play on.
func TestFeelUnderTheArcSpike(t *testing.T) {
	tm, ok := TemperamentFor("dungeon")
	if !ok {
		t.Fatal("the dungeon has no temperament")
	}
	with := func(feel float64, phrasing, memory bool) Params {
		p, _ := DeriveMood("dungeon", 7, 1, 0.3)
		p.Feel = feel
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
	theme := func() *Theme {
		a, b := Grid{Generated: BedLayers}, Grid{Generated: BedLayers}
		for i := 0; i < Steps; i += 2 {
			a.Lead[i], b.Lead[i] = 1+i/4, 5-i/4
		}
		for i := 0; i < Steps; i += 4 {
			a.Bass[i], b.Bass[i] = 1, 3
		}
		return &Theme{Grids: []Grid{a, b}, Then: ThenLoop}
	}
	// the authored lead and bass, each as its frame and gain
	lanes := func(p Params, change func(s *Synth)) []string {
		s := NewSynth(p)
		s.PlayTheme(theme())
		var out []string
		var cursor uint64
		for sec := 0; sec < 60; sec++ {
			if sec == 21 && change != nil {
				change(s)
			}
			playedRMS(s, 1)
			var evs []NoteEvent
			evs, cursor, _ = s.NoteEvents(cursor, nil)
			for _, e := range evs {
				if e.Kind == NoteOn && (e.Layer == 3 || e.Layer == 7) {
					out = append(out, fmt.Sprintf("%d.%02d %s %d @%d g%.4f", e.Pattern, e.Row, LayerNames()[e.Layer], e.Note, e.Frame, e.Gain))
				}
			}
		}
		return out
	}
	flat := lanes(with(0, false, false), nil)
	felt := lanes(with(0.8, false, false), nil)
	if slices.Equal(flat, felt) {
		t.Fatal("Feel at 0.8 plays the theme as Feel at 0 does: nothing to compare")
	}
	for _, m := range []struct {
		name             string
		phrasing, memory bool
	}{{"phrasing", true, false}, {"memory", false, true}, {"both", true, true}} {
		got := lanes(with(0.8, m.phrasing, m.memory), nil)
		n := 0
		for n < len(felt) && n < len(got) && felt[n] == got[n] {
			n++
		}
		if !slices.Equal(felt, got) {
			t.Errorf("arc %s: the felt notes differ from the arc off, first at %d of %d: off %v, on %v", m.name, n, len(felt), at(felt, n), at(got, n))
		} else {
			t.Logf("arc %s: %d felt notes, each on the same frame at the same gain as with the arc off", m.name, len(got))
		}
		// Feel moved mid-pattern, up and back down, with this part of the arc on
		lanes(with(0, m.phrasing, m.memory), func(s *Synth) { s.SetParameters(with(0.9, m.phrasing, m.memory), AtOnce) })
		lanes(with(0.9, m.phrasing, m.memory), func(s *Synth) { s.SetParameters(with(0, m.phrasing, m.memory), AtOnce) })
	}
}

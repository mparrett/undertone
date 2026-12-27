package engine

import (
	"fmt"
	"slices"
	"testing"
)

// The arc over a grid's own lanes (Grid.Arc). A grid going
// round is a fixed generator, so the arc can treat its lanes as it treats the
// generator's layers: off, every authored note plays in every section; on, a
// section that drops the lead's layer takes the grid's lead out with it, and
// what does play is a note the grid wrote, in its place.
func TestArcOverAGridsLanesSpike(t *testing.T) {
	tm, ok := TemperamentFor("dungeon")
	if !ok {
		t.Fatal("the dungeon has no temperament")
	}
	if !slices.Contains(tm.Phrasing.Drop, LayerLead) {
		t.Skip("the dungeon's arc no longer drops the lead: pick a mood whose does")
	}
	// the lead's notes, each as its place in the pattern and its pitch class,
	// and how many sounded in each section
	play := func(lanes bool) (notes []string, bySection map[string]int) {
		p, _ := DeriveMood("dungeon", 7, 1, 0.3)
		p.NoMemory = true
		ph := tm.Phrasing
		p.Phrasing = &ph
		s := NewSynth(p)
		g := Grid{Generated: BedLayers}
		if lanes {
			g.Arc, g.Varies = GridLanes, LayerLead
		}
		for i := 0; i < Steps; i += 2 {
			g.Lead[i] = 1 + i/2
		}
		for i := 0; i < Steps; i += 4 {
			g.Bass[i] = 1
		}
		s.SetGrid(&g)
		bySection = map[string]int{}
		var cursor uint64
		for sec := 0; sec < 240; sec++ {
			playedRMS(s, 1)
			section := s.MotifTrace().Section
			var evs []NoteEvent
			evs, cursor, _ = s.NoteEvents(cursor, nil)
			for _, e := range evs {
				if e.Kind == NoteOn && e.Layer == 3 {
					notes = append(notes, fmt.Sprintf("row %02d pc %d", e.Row, e.Note%12))
					bySection[section]++
				}
			}
		}
		return notes, bySection
	}
	plain, plainBy := play(false)
	arced, arcedBy := play(true)
	t.Logf("lead notes in 240s: %d with the arc on the bed alone %v, %d with it on the lanes %v", len(plain), plainBy, len(arced), arcedBy)
	if len(arced) >= len(plain) {
		t.Errorf("the arc took no lead notes out: %d plain, %d on the lanes", len(plain), len(arced))
	}
	// whatever the lift, each note heard is one the grid wrote, on its row
	written := map[string]bool{}
	for _, n := range plain {
		written[n] = true
	}
	for _, n := range arced {
		if !written[n] {
			t.Errorf("the arc on the lanes played %s, which the grid does not hold", n)
			break
		}
	}
}

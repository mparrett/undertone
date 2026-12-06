package engine

import (
	"fmt"
	"slices"
	"testing"
)

// The generator's flams keep their grace notes under a grid that leaves the
// drums to it, and a flam in the grid's own lane, which does not play, has
// none: the look-ahead that strikes a grace reads whoever is drumming.
func TestGeneratedDrumsKeepTheirFlams(t *testing.T) {
	p, _ := DeriveMood("village", 7, 1, 0.5)
	// no groove of the library's flams, so the test brings one: on a
	// pattern's first 16th, which is the look-ahead across a boundary, and
	// on one within it
	grooveLib["flamtable"] = groove{"g.......g"}
	t.Cleanup(func() { delete(grooveLib, "flamtable") })
	p.Groove = "flamtable"
	graces := func(g *Grid) (out []string) {
		s := NewSynth(p)
		s.SetGrid(g)
		var cursor uint64
		for range 8 {
			playedRMS(s, float64(rows*s.samplesPerRow)/SampleRate)
			var evs []NoteEvent
			evs, cursor, _ = s.NoteEvents(cursor, nil)
			for _, e := range evs {
				if e.Kind == DrumGrace {
					out = append(out, fmt.Sprintf("%d:%d", e.Pattern, e.Row))
				}
			}
		}
		return out
	}
	want := graces(nil)
	if len(want) == 0 {
		t.Fatalf("groove %q struck no grace in 8 patterns: the test checked nothing", p.Groove)
	}
	g := Grid{Generated: BedLayers | LayerDrums}
	g.Drums[1] = "....g..."
	if got := graces(&g); !slices.Equal(got, want) {
		t.Errorf("graces under the grid at %v, want the generator's %v", got, want)
	}
}

// finished is the pattern a grid leaves over the generator's first, every
// row finished as the sequencer finishes it.
func finished(p Params, g Grid) (pats [nTracks][rows]trackRow, drums [nDrums][rows]drumHit) {
	s := NewSynth(p)
	s.pats, s.drums = buildPatterns(p, 0), buildDrums(p, 0)
	s.SetGrid(&g)
	for row := range rows {
		s.finishRow(s.pat, row)
	}
	return s.pats, s.drums
}

// A grid that names the drums in Generated writes its tune and leaves the
// drumming to the generator: the generator's hits play, and the grid's own
// drum lanes, which would have replaced them, are ignored.
func TestAGridLeavesItsDrumsToTheGenerator(t *testing.T) {
	p, _ := DeriveMood("village", 7, 1, 0.5)
	gen := buildDrums(p, 0)
	if gen == ([nDrums][rows]drumHit{}) {
		t.Fatal("the generator drew no drums: the test checked nothing")
	}
	g := Grid{Generated: BedLayers}
	g.Lead[0], g.Drums[0] = 3, "X.X.X.X."
	_, own := finished(p, g)
	if own == gen {
		t.Fatal("the grid's own drum lane played the generator's hits: the test checked nothing")
	}
	g.Generated |= LayerDrums
	pats, drums := finished(p, g)
	if drums != gen {
		t.Errorf("with the drums left to the generator, the hits are not the generator's")
	}
	if got, want := pats[trackLead][0].note, gridLeadRow(&p, 3, 0).note; got != want {
		t.Errorf("the written lead did not play beside the generator's drums: note %d, want %d", got, want)
	}
}

// A bed may be partial: the layers named play, at the bed's level, and the
// rest of the bed is silent.
func TestAGridKeepsPartOfTheBed(t *testing.T) {
	p, _ := DeriveMood("overworld", 7, 1, 0.2)
	gen := buildPatterns(p, 0)
	if gen[0][0].note == 0 || gen[2][0].note == 0 {
		t.Fatal("no drone or no pad on the first row: the test checked nothing")
	}
	pats, _ := finished(p, Grid{Generated: LayerPad | LayerAir})
	if pats[0][0].note != 0 || pats[trackFifth][0].note != 0 {
		t.Errorf("the drone or the fifth played though the grid kept only pad and air")
	}
	if got, want := pats[2][0], gen[2][0]; got.note != want.note || got.gain != want.gain*gridBedScale {
		t.Errorf("the pad is note %d at %v, want the generator's %d at the bed's level %v", got.note, got.gain, want.note, want.gain*gridBedScale)
	}
}

// Arc and Varies are apart. A lead memory may vary and the arc may not level
// is never taken out by a section, and still leaves what was written; one the
// arc may level and memory may not vary goes out with its layer, and every
// note heard is one the grid wrote.
func TestArcAndVariesAreApart(t *testing.T) {
	tm, ok := TemperamentFor("dungeon")
	if !ok {
		t.Fatal("the dungeon has no temperament")
	}
	if !slices.Contains(tm.Phrasing.Drop, LayerLead) {
		t.Skip("the dungeon's arc no longer drops the lead: pick a mood whose does")
	}
	const patterns = 60
	// each pattern's lead notes, as its place in the pattern and pitch class
	play := func(arc, varies Layers) (byPattern [patterns][]string) {
		p, _ := DeriveMood("dungeon", 7, 1, 0.3)
		ph, restless := tm.Phrasing, NewMemory(0.9)
		p.Phrasing, p.Memory = &ph, &restless
		s := NewSynth(p)
		g := Grid{Generated: BedLayers, Arc: arc, Varies: varies}
		for i := 0; i < Steps; i += 2 {
			g.Lead[i] = 1 + i/2
		}
		s.SetGrid(&g)
		var cursor uint64
		for range patterns {
			playedRMS(s, float64(rows*s.samplesPerRow)/SampleRate)
			var evs []NoteEvent
			evs, cursor, _ = s.NoteEvents(cursor, nil)
			for _, e := range evs {
				if e.Kind == NoteOn && e.Layer == 3 && e.Pattern < patterns {
					byPattern[e.Pattern] = append(byPattern[e.Pattern], fmt.Sprintf("row %02d pc %d", e.Row, e.Note%12))
				}
			}
		}
		return byPattern
	}
	// empty is how many whole patterns had no lead; strange how many notes
	// the grid does not hold
	read := func(byPattern [patterns][]string, written map[string]bool) (empty, strange int) {
		for _, notes := range byPattern[1 : patterns-1] { // the ends may be part patterns
			if len(notes) == 0 {
				empty++
			}
			for _, n := range notes {
				if !written[n] {
					strange++
				}
			}
		}
		return
	}
	written := map[string]bool{}
	for _, n := range play(0, 0)[1] {
		written[n] = true
	}
	if empty, strange := read(play(LayerLead, LayerLead), written); empty == 0 || strange == 0 {
		t.Fatalf("with both, the arc emptied %d patterns and memory played %d notes of its own: the test checked nothing", empty, strange)
	}
	if empty, strange := read(play(0, LayerLead), written); empty != 0 || strange == 0 {
		t.Errorf("varied and not levelled: %d patterns had no lead (want none), and %d notes were memory's (want some)", empty, strange)
	}
	if empty, strange := read(play(LayerLead, 0), written); empty == 0 || strange != 0 {
		t.Errorf("levelled and not varied: %d patterns had no lead (want some), and %d notes were not the grid's (want none)", empty, strange)
	}
}

// A grid's LeadOctave moves its lead lane an octave, one at most either way,
// and memory's version of the lead stays in the register the grid chose.
func TestAGridsLeadOctave(t *testing.T) {
	p, _ := DeriveMood("overworld", 7, 1, 0.2)
	base, _ := GridBases(p)
	g := Grid{Generated: BedLayers}
	g.Lead[0] = 3
	for octave, want := range map[int]int{0: 0, 1: 12, -1: -12, 5: 12, -5: -12} {
		g.LeadOctave = octave
		pats, _ := finished(p, g)
		if got := pats[trackLead][0].note - degreeNote(p, base, 3); got != want {
			t.Errorf("LeadOctave %d moved the lead %d semitones, want %d", octave, got, want)
		}
	}
	restless := NewMemory(0.9)
	p.NoPhrasing, p.Memory = true, &restless
	g = Grid{Generated: BedLayers, Varies: LayerLead, LeadOctave: 1}
	for i := 0; i < Steps; i += 2 {
		g.Lead[i] = 1 + i/2
	}
	s := NewSynth(p)
	s.SetGrid(&g)
	var cursor uint64
	lo, hi, lines := 999, 0, map[string]bool{}
	for range 30 {
		playedRMS(s, float64(rows*s.samplesPerRow)/SampleRate)
		var evs []NoteEvent
		evs, cursor, _ = s.NoteEvents(cursor, nil)
		var line string
		for _, e := range evs {
			if e.Kind == NoteOn && e.Layer == 3 {
				lo, hi = min(lo, e.Note), max(hi, e.Note)
				line += fmt.Sprintf("%d:%d ", e.Row, e.Note)
			}
		}
		lines[line] = true
	}
	if len(lines) < 3 {
		t.Fatalf("memory played %d different lines in 30 patterns: the test checked nothing", len(lines))
	}
	if top := degreeNote(p, base, Degrees); lo < base+12 || hi > top+12 {
		t.Errorf("the varied lead ran %d..%d, outside the grid's degrees an octave up, %d..%d", lo, hi, base+12, top+12)
	}
}

// A section's lift and a grid's octave do not stack past one octave from the
// lane: a lead written an octave down is not lifted down again, onto the bass
// lane's notes, though one written in place still takes the lift.
func TestAGridsOctaveBoundsTheArcsLift(t *testing.T) {
	tm, ok := TemperamentFor("dungeon")
	if !ok {
		t.Fatal("the dungeon has no temperament")
	}
	lowest := func(octave int) int {
		p, _ := DeriveMood("dungeon", 7, 1, 0.3)
		ph := tm.Phrasing
		for i := range ph.Shade {
			ph.Shade[i].Lift = -1
		}
		ph.Drop = nil // every section plays the lead, so every one lifts it
		p.Phrasing, p.NoMemory = &ph, true
		s := NewSynth(p)
		g := Grid{Generated: BedLayers, Arc: LayerLead, LeadOctave: octave}
		for i := 0; i < Steps; i += 2 {
			g.Lead[i] = 1 + i/2
		}
		s.SetGrid(&g)
		var cursor uint64
		lo := 999
		for range 20 {
			playedRMS(s, float64(rows*s.samplesPerRow)/SampleRate)
			var evs []NoteEvent
			evs, cursor, _ = s.NoteEvents(cursor, nil)
			for _, e := range evs {
				if e.Kind == NoteOn && e.Layer == 3 {
					lo = min(lo, e.Note)
				}
			}
		}
		base, _ := GridBases(p)
		return lo - base
	}
	if lo := lowest(0); lo != -12 {
		t.Fatalf("written in place, the lead's lowest note is %d from the lane's, want the lift's -12: the test checked nothing", lo)
	}
	if lo := lowest(-1); lo != -12 {
		t.Errorf("written an octave down, the lead's lowest note is %d from the lane's, want -12", lo)
	}
	if lo := lowest(1); lo != 0 {
		t.Errorf("written an octave up and lifted one down, the lead's lowest note is %d from the lane's, want 0", lo)
	}
}

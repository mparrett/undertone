package engine

import (
	"fmt"
	"math"
	"sort"
	"testing"
)

// Memory varies a lead a grid wrote, where the grid lets it be shaped: some
// passes differ from the written line, every note stays within the grid's
// eight degrees, and the grid's other lanes play as written. Without Varies,
// or without memory, every pass is the written line.
func TestMemoryVariesAShapedLead(t *testing.T) {
	g := Grid{Generated: BedLayers}
	for i := 0; i < Steps; i += 2 {
		g.Lead[i] = 1 + i/2
	}
	for i := 0; i < Steps; i += 4 {
		g.Bass[i] = 1 + i/4
	}
	// each pattern's lead and bass, as "row:note" in order
	play := func(shaped Layers, mem *Memory) (lead, bass []string, lo, hi int, p Params) {
		p, _ = DeriveMood("overworld", 7, 1, 0.2)
		p.NoPhrasing, p.NoMemory, p.Memory = true, mem == nil, mem
		s := NewSynth(p)
		g := g
		g.Arc, g.Varies = shaped, shaped
		s.SetGrid(&g)
		var cursor uint64
		lo, hi = 999, 0
		for range 40 {
			playedRMS(s, float64(rows*s.samplesPerRow)/SampleRate)
			var evs []NoteEvent
			evs, cursor, _ = s.NoteEvents(cursor, nil)
			var l, b string
			for _, e := range evs {
				switch e.Layer {
				case 3:
					l += fmt.Sprintf("%d:%d ", e.Row, e.Note)
					lo, hi = min(lo, e.Note), max(hi, e.Note)
				case 7:
					b += fmt.Sprintf("%d:%d ", e.Row, e.Note)
				}
			}
			lead, bass = append(lead, l), append(bass, b)
		}
		return lead, bass, lo, hi, p
	}
	distinct := func(passes []string) int {
		seen := map[string]bool{}
		for _, x := range passes[1 : len(passes)-1] { // the ends may be part patterns
			seen[x] = true
		}
		return len(seen)
	}
	restless := NewMemory(0.9)
	written, writtenBass, _, _, p := play(0, &restless)
	if n := distinct(written); n != 1 {
		t.Errorf("unshaped, the lead played %d different passes, want the written one every time", n)
	}
	if lead, _, _, _, _ := play(LayerLead, nil); distinct(lead) != 1 || lead[1] != written[1] {
		t.Errorf("shaped but with no memory, the lead left what was written")
	}
	lead, bass, lo, hi, _ := play(LayerLead, &restless)
	if n := distinct(lead); n < 3 {
		t.Errorf("shaped, with a restless memory, the lead played %d different passes in 38", n)
	}
	if lead[1] != written[1] {
		t.Errorf("the first full pass is not the written line: %q, written %q", lead[1], written[1])
	}
	base, _ := GridBases(p)
	if top := degreeNote(p, base, Degrees); lo < base || hi > top {
		t.Errorf("the varied lead ran %d..%d, outside the grid's degrees %d..%d", lo, hi, base, top)
	}
	for i := 1; i < len(bass)-1; i++ {
		if bass[i] != writtenBass[i] {
			t.Errorf("pass %d: the bass changed though only the lead is shaped: %q, written %q", i, bass[i], writtenBass[i])
			break
		}
	}
}

// An edit to a shaped lead is heard as written: memory starts over from the
// new line instead of going on varying the old one.
func TestMemoryStartsOverFromAnEditedLead(t *testing.T) {
	p, _ := DeriveMood("overworld", 7, 1, 0.2)
	restless := NewMemory(0.9)
	p.NoPhrasing, p.Memory = true, &restless
	s := NewSynth(p)
	g := Grid{Generated: BedLayers, Arc: LayerLead, Varies: LayerLead}
	for i := 0; i < Steps; i += 2 {
		g.Lead[i] = 1 + i/2
	}
	s.SetGrid(&g)
	pattern := float64(rows*s.samplesPerRow) / SampleRate
	playedRMS(s, 20*pattern)
	edit := Grid{Generated: BedLayers, Arc: LayerLead, Varies: LayerLead}
	edit.Lead[0], edit.Lead[4], edit.Lead[8] = 8, 8, 8
	s.SetGrid(&edit)
	playedRMS(s, 1.5*pattern) // into the next pattern, past any note of the old line
	_, cursor, _ := s.NoteEvents(0, nil)
	playedRMS(s, 3*pattern)
	evs, _, _ := s.NoteEvents(cursor, nil)
	base, _ := GridBases(p)
	want, heard := degreeNote(p, base, 8), 0
	for _, e := range evs {
		if e.Layer != 3 {
			continue
		}
		heard++
		if e.Note != want || e.Row%4 != 0 || e.Row > 8 {
			// a later pass may vary it, but only by a small edit to this line
			if e.Note < base || e.Note > want {
				t.Errorf("after the edit the lead played note %d on row %d, outside the grid", e.Note, e.Row)
			}
		}
	}
	if heard == 0 {
		t.Fatal("no lead note after the edit")
	}
	if first := evs[0]; first.Layer == 3 && first.Note != want {
		t.Errorf("the first lead note after the edit is %d, want the edited line's %d", first.Note, want)
	}
}

// An AtOnce change in the first pattern after a shaped lead is edited
// redoes the pattern, and must decide as the boundary did: the new line.
func TestEditedLeadSurvivesAMidPatternChange(t *testing.T) {
	// several seeds: what memory does with a pattern is a draw
	for seed := uint64(1); seed <= 8; seed++ {
		editedLeadSurvives(t, seed)
	}
}

func editedLeadSurvives(t *testing.T, seed uint64) {
	p, _ := DeriveMood("overworld", seed, 1, 0.2)
	restless := NewMemory(0.9)
	p.NoPhrasing, p.Memory = true, &restless
	s := NewSynth(p)
	g := Grid{Generated: BedLayers, Arc: LayerLead, Varies: LayerLead}
	for i := 0; i < Steps; i += 2 {
		g.Lead[i] = 1 + i/2
	}
	s.SetGrid(&g)
	pattern := float64(rows*s.samplesPerRow) / SampleRate
	playedRMS(s, 20.5*pattern)
	edit := Grid{Generated: BedLayers, Arc: LayerLead, Varies: LayerLead}
	edit.Lead[0], edit.Lead[4], edit.Lead[8], edit.Lead[12] = 8, 8, 8, 8
	s.SetGrid(&edit)
	playedRMS(s, 0.7*pattern) // a little into the first pattern built from the edit
	// a real change, so the pattern is redone
	p, _ = DeriveMood("overworld", seed, 1, 0.5)
	p.NoPhrasing, p.Memory = true, &restless
	s.SetParameters(p, AtOnce)
	playedRMS(s, 0.05*pattern)
	_, cursor, _ := s.NoteEvents(0, nil)
	playedRMS(s, 0.7*pattern) // the rest of that pattern
	evs, _, _ := s.NoteEvents(cursor, nil)
	base, _ := GridBases(p)
	want, heard := degreeNote(p, base, 8), 0
	for _, e := range evs {
		if e.Layer != 3 || e.Pattern != 21 {
			continue
		}
		heard++
		if e.Note != want || e.Row%4 != 0 {
			t.Errorf("seed %d: after the mid-pattern change the lead played note %d on row %d, want the edited line's %d on a row of four", seed, e.Note, e.Row, want)
		}
	}
	if heard == 0 {
		t.Fatal("no lead note in the rest of the pattern: the test checked nothing")
	}
}

// Taking the grid away mid-pattern hands the lead back to the generator from
// the next row, as SetGrid promises, though memory had put its version of the
// grid's lead in every row of the pattern.
func TestShapedLeadEndsWithItsGrid(t *testing.T) {
	p, _ := DeriveMood("overworld", 7, 1, 0.2)
	restless := NewMemory(0.9)
	p.NoPhrasing, p.Memory = true, &restless
	p.LeadDensity = 1 // the generator plays a lead note on every row
	s := NewSynth(p)
	g := Grid{Generated: BedLayers, Arc: LayerLead, Varies: LayerLead}
	for i := range g.Lead {
		g.Lead[i] = 1 + i%8
	}
	s.SetGrid(&g)
	pattern := float64(rows*s.samplesPerRow) / SampleRate
	playedRMS(s, 4.3*pattern)
	s.SetGrid(nil)
	playedRMS(s, 0.1*pattern)
	_, cursor, _ := s.NoteEvents(0, nil)
	playedRMS(s, 0.5*pattern)
	evs, _, _ := s.NoteEvents(cursor, nil)
	written, heard := float32(gridLeadRow(&p, 1, 0).gain), 0
	for _, e := range evs {
		if e.Layer != 3 || e.Pattern != 4 {
			continue
		}
		heard++
		if float32(e.Gain) == written {
			t.Errorf("row %d of the pattern the grid left still plays the grid's lead (note %d)", e.Row, e.Note)
		}
	}
	if heard == 0 {
		t.Fatal("no lead note after the grid went: the test checked nothing")
	}
}

// arcStep is what the arc did at one pattern of arcUnderTheme.
type arcStep struct {
	grid   int
	sec    section
	lead   string
	varied bool // the lead played is not the one the grid wrote
}

// arcUnderTheme plays a looping theme of n grids, each with a lead of its
// own that memory may shape, and reports what the arc did at each pattern.
func arcUnderTheme(n, patterns int, set func(*Params)) []arcStep {
	p, _ := DeriveMood("overworld", 7, 1, 0.2)
	set(&p)
	th := &Theme{Then: ThenLoop}
	for g := range n {
		gr := Grid{Generated: BedLayers, Arc: LayerLead, Varies: LayerLead}
		for i := 0; i < Steps; i += 2 {
			gr.Lead[i] = 1 + (i/2+g)%Degrees
		}
		th.Grids = append(th.Grids, gr)
	}
	s := NewSynth(p)
	s.PlayTheme(th)
	var out []arcStep
	buf := make([]byte, 4*64)
	for last := -1; len(out) < patterns; {
		s.Read(buf)
		if s.stepPat == last || s.theme == nil {
			continue
		}
		last = s.stepPat
		m := &s.motif
		out = append(out, arcStep{s.themeAt, m.sec, m.lastLead, m.leads[m.line] != th.Grids[s.themeAt].leadLine()})
	}
	return out
}

// Under a theme that loops, the arc turns where the written music does: a
// section gives way to the next only as a pass begins.
func TestSectionsWaitForAPassToBegin(t *testing.T) {
	steps := arcUnderTheme(3, 60, func(p *Params) {})
	changes := 0
	for i := 1; i < len(steps); i++ {
		if steps[i].sec == steps[i-1].sec {
			continue
		}
		changes++
		if steps[i].grid != 0 {
			t.Errorf("pattern %d: %v gave way to %v at grid %d of the pass", i, steps[i-1].sec, steps[i].sec, steps[i].grid)
		}
	}
	if changes < 3 {
		t.Fatalf("the arc changed section %d times in %d patterns: nothing to test", changes, len(steps))
	}
}

// Memory keeps a written lead by its grid, so each grid of a chain is stated
// once and varied from there, whatever the chord cycle's length is against
// the chain's. Five grids never line up with a cycle of two to four.
func TestMemoryKeepsAWrittenLeadByItsGrid(t *testing.T) {
	restless := NewMemory(0.9)
	steps := arcUnderTheme(5, 50, func(p *Params) { p.NoPhrasing, p.Memory = true, &restless })
	fresh, varied := [5]int{}, [5]int{}
	for _, st := range steps {
		if st.lead == "fresh" {
			fresh[st.grid]++
		}
		if st.varied {
			varied[st.grid]++
		}
	}
	for g := range 5 {
		if fresh[g] != 1 {
			t.Errorf("grid %d's lead was stated afresh %d times, want once", g, fresh[g])
		}
		if varied[g] == 0 {
			t.Errorf("grid %d's lead was never varied in %d passes", g, len(steps)/5)
		}
	}
}

// A grid that does not let its lead be shaped leaves memory's lines for the
// generator where they were, a slot each: with the grid gone, every slot of
// the cycle has a lead to play.
func TestAnUnshapedGridLeavesTheGeneratorsLines(t *testing.T) {
	p, _ := DeriveMood("overworld", 7, 1, 0.2)
	mem := NewMemory(0.2)
	p.NoPhrasing, p.Memory = true, &mem
	s := NewSynth(p)
	g := Grid{Generated: BedLayers}
	g.Lead[0] = 1
	s.SetGrid(&g)
	pattern := float64(rows*s.samplesPerRow) / SampleRate
	playedRMS(s, 8*pattern)
	s.SetGrid(nil)
	playedRMS(s, 1.5*pattern) // past the pattern the grid left part-way
	m := &s.motif
	for range 2 * maxProg {
		playedRMS(s, pattern)
		if m.line != m.slot {
			t.Fatalf("the generator's lead is kept at line %d, not its slot %d", m.line, m.slot)
		}
		if m.leads[m.line].count() == 0 {
			t.Errorf("slot %d of %d has no lead once the grid is gone", m.slot, m.nProg)
		}
	}
}

// A looping theme that EndTheme ends part-way through a pass still gets its
// fill: the pattern it ends with counts as the pass's last.
func TestWritingEndsWithEndTheme(t *testing.T) {
	if w := (writing{loops: true, at: 1, n: 4}); w.passEnds() {
		t.Error("the second grid of four ended a pass")
	}
	if w := (writing{loops: true, at: 1, n: 4, ends: true}); !w.passEnds() {
		t.Error("the pattern EndTheme ends the theme with did not end a pass")
	}
}

// leadsOnReturns plays a grid that wrote the lead from the arc's first
// pattern, takes it away after gone patterns, and reports the pattern each
// return began at and the patterns of a return that played no lead note.
func leadsOnReturns(gone float64) (began, silent []int) {
	p, _ := DeriveMood("overworld", 7, 1, 0.2)
	p.LeadDensity = 1 // the generator plays a lead note on every row
	s := NewSynth(p)
	g := Grid{Generated: BedLayers, Arc: LayerLead, Varies: LayerLead}
	for i := range g.Lead {
		g.Lead[i] = 1 + i%8
	}
	s.SetGrid(&g)
	pattern := float64(rows*s.samplesPerRow) / SampleRate
	playedRMS(s, gone*pattern)
	s.SetGrid(nil)
	var cursor uint64
	returns, notes, was := map[int]bool{}, map[int]int{}, secHold
	// read part way into each pattern, where its section is settled
	playedRMS(s, (1.5-(gone-math.Floor(gone)))*pattern)
	for range 48 {
		if s.motif.sec == secReturn {
			returns[s.stepPat] = true
			if was != secReturn {
				began = append(began, s.stepPat)
			}
		}
		was = s.motif.sec
		playedRMS(s, pattern)
		var evs []NoteEvent
		evs, cursor, _ = s.NoteEvents(cursor, nil)
		for _, e := range evs {
			if e.Layer == 3 {
				notes[e.Pattern]++
			}
		}
	}
	for pat := range returns {
		if notes[pat] == 0 && returns[pat+1] { // the last one's notes may not be read yet
			silent = append(silent, pat)
		}
	}
	sort.Ints(silent)
	return began, silent
}

// A lead a grid wrote from the arc's first pattern is nobody's home, and
// neither is any line of a slot first stated under it. Once the grid has
// gone, a return comes home to the generator's lines that took their place,
// not to silence: in every slot, and when the grid goes in the pattern just
// before the return. Until the arc opened at the hold, the build's end had
// saved a home for the grid's own line.
func TestReturnAfterAShapedGridHasALead(t *testing.T) {
	began, silent := leadsOnReturns(2.3)
	if len(began) < 2 {
		t.Fatalf("the arc returned %d times: the test checked too little", len(began))
	}
	if len(silent) > 0 {
		t.Errorf("no lead note in patterns %v of a return (returns began at %v)", silent, began)
	}
	// the grid goes in the last pattern before the first return
	late, silent := leadsOnReturns(float64(began[0]) - 0.7)
	if len(late) < 2 || late[0] != began[0] {
		t.Fatalf("with the grid kept until the return, returns began at %v, not %v", late, began)
	}
	if len(silent) > 0 {
		t.Errorf("the grid gone just before the return: no lead note in patterns %v (returns began at %v)", silent, late)
	}
}

package engine

import (
	"fmt"
	"testing"
)

// Memory varies a lead a grid wrote, where the grid lets it be shaped: some
// passes differ from the written line, every note stays within the grid's
// eight degrees, and the grid's other lanes play as written. Without Shaped,
// or without memory, every pass is the written line.
func TestMemoryVariesAShapedLead(t *testing.T) {
	g := Grid{Bed: true}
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
		g.Shaped = shaped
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
	g := Grid{Bed: true, Shaped: LayerLead}
	for i := 0; i < Steps; i += 2 {
		g.Lead[i] = 1 + i/2
	}
	s.SetGrid(&g)
	pattern := float64(rows*s.samplesPerRow) / SampleRate
	playedRMS(s, 20*pattern)
	edit := Grid{Bed: true, Shaped: LayerLead}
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

package engine

import "testing"

// A theme with no bed that ends mid-pattern hands the rest of the pattern
// back, and the drone comes in where it would have been held. It must come
// in on the chord the pattern was built on: with memory that is the cycle's,
// which is not always the generator's own draw, and the lead and pulse still
// playing were drawn on it.
func TestHandBackSoundsTheBedOnThePatternsChord(t *testing.T) {
	told := 0
	for seed := uint64(1); seed <= 40; seed++ {
		p, _ := DeriveMood("village", seed, 2, 0)
		if p.MoodMemory == nil || p.DroneGain <= 0.01 {
			t.Fatal("the mood has no memory or no drone: the test proves nothing")
		}
		s := NewSynth(p)
		// a few patterns in, so the cycle has moved off its first chord
		render(s, (2*rows+5)*s.samplesPerRow+77)
		s.PlayTheme(themeOf(4, ThenGenerate))
		render(s, nowBlock)
		r0 := s.pat * rows
		if !stepTo(s, r0+3) {
			t.Fatalf("seed %d: never reached row 3 of the theme", seed)
		}
		s.EndTheme(4, ThemeRows)
		if !stepTo(s, r0+8) {
			t.Fatalf("seed %d: never reached the hand-back", seed)
		}
		m := &s.motif
		if !m.started || !m.mem {
			t.Fatalf("seed %d: memory is not running", seed)
		}
		built, _ := drawPattern(m.sp, s.pat, m.drawChord())
		own := buildPatterns(s.params, s.pat)
		want := clampNote(built[0][0].note)
		if clampNote(own[0][0].note) != want {
			told++ // the generator's own draw is another chord: a case that tells
		}
		if v := s.voices[0]; !v.active || v.note != want {
			t.Errorf("seed %d: the drone came back on note %d (active %v), want the pattern's %d", seed, v.note, v.active, want)
		}
	}
	if told == 0 {
		t.Fatal("no seed had the cycle's chord differ from the generator's: the test proves nothing")
	}
}

// What a hand-back brings back is the pattern as it was built, not a second
// build: memory decides a pad by who wrote the lead, and that has changed by
// the time a theme ends.
func TestGeneratedIsThePatternAsBuilt(t *testing.T) {
	for seed := uint64(1); seed <= 12; seed++ {
		p, _ := DeriveMood("village", seed, 2, 0)
		s := NewSynth(p)
		render(s, (3*rows+5)*s.samplesPerRow+77)
		if !s.motif.started {
			t.Fatal("the arc is not running")
		}
		gen := s.generated(s.pat)
		for _, tr := range bedTracks {
			// rows yet to step: finishRow has not put the arc's levels on them
			for r := s.row; r < rows; r++ {
				if got, want := gen[tr][r], s.pats[tr][r]; got.note != want.note || got.gateRows != want.gateRows {
					t.Fatalf("seed %d track %d row %d: generated %+v, playing %+v", seed, tr, r, got, want)
				}
			}
		}
	}
}

// A section may close the filters all the way from fully open: its Open is
// an offset on the mood's, so it keeps its meaning out to 2 either way.
func TestPhrasingOpenKeepsItsRange(t *testing.T) {
	p, _ := DeriveMood("dungeon", 1, 0, 1)
	ph := *p.MoodPhrasing
	ph.Shade[secBreak].Open = -1.8
	p.Phrasing = &ph
	if got := p.sanitized().Phrasing.Shade[secBreak].Open; got != -1.8 {
		t.Fatalf("an Open of -1.8 was cut to %v", got)
	}
}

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

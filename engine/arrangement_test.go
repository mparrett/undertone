package engine

import "testing"

// An arrangement replaces the slots it names and keeps the rest: over the
// same mood, seed and level, flooded-ruins plays dungeon's fifth and lead
// note for note, breathes its drone on the key's root at rows 0 and 8, holds
// one pad tone through the pattern, pitches its air to the chord late in the
// pattern, and beats its pulse on 0, 5 and 11.
func TestFloodedRuinsReplacesItsSlots(t *testing.T) {
	base, _ := DeriveMood("dungeon", 7, 3, 0.5)
	base.NoMemory, base.NoPhrasing = true, true // the generator's own patterns
	flood := base
	flood.Arrangement = "flooded-ruins"
	if base.PadDensity <= 0 || base.AirGain <= 0 || base.PulseGain <= 0.01 {
		t.Fatal("the mood leaves a replaced layer silent: the test proves nothing")
	}
	held := false
	for pat := range 8 {
		a, b := buildPatterns(base, pat), buildPatterns(flood, pat)
		for _, tr := range []int{trackFifth, trackLead} {
			if !sameRows(a[tr], b[tr]) {
				t.Errorf("pattern %d: track %d differs, though the arrangement keeps it", pat, tr)
			}
		}
		d := b[0]
		if d[0].note != flood.Root-12 || d[8].note != flood.Root-12 || d[0].gateRows != 7 {
			t.Errorf("pattern %d: the drone does not breathe on the key's root: %+v / %+v", pat, d[0], d[8])
		}
		if d[12].note != 0 {
			t.Errorf("pattern %d: the drone throbs at row 12 below half tension", pat)
		}
		for row := 1; row < rows; row++ {
			if b[2][row].note != 0 {
				t.Errorf("pattern %d: the held pad strikes again at row %d", pat, row)
			}
		}
		if p := b[2][0]; p.note != 0 {
			held = true
			if p.gateRows != rows {
				t.Errorf("pattern %d: the pad holds %d rows, want %d", pat, p.gateRows, rows)
			}
		}
		air := b[4]
		if air[0].note != 0 || air[4].note == 0 || air[4].gateRows != 12 {
			t.Errorf("pattern %d: the air is not a late note at row 4 ringing 12 rows: %+v / %+v", pat, air[0], air[4])
		}
		chord := chordAt(flood, drawnChord(flood, pat))
		if air[4].note != chord+12 {
			t.Errorf("pattern %d: the air plays %d, want the chord an octave up (%d)", pat, air[4].note, chord+12)
		}
		for _, row := range []int{0, 5, 11} {
			if b[trackPulse][row].note == 0 {
				t.Errorf("pattern %d: no heartbeat at row %d", pat, row)
			}
		}
		if b[trackPulse][8].note != 0 && b[trackPulse][8].gain == a[trackPulse][8].gain {
			t.Errorf("pattern %d: the pulse still beats dungeon's row 8", pat)
		}
	}
	if !held {
		t.Error("the pad never sounded in 8 patterns")
	}
}

func drawnChord(p Params, pat int) int {
	_, l := drawPattern(p, pat, -1)
	return l.chord
}

// A held pad has one strike. Voicing plays only the strikes a layer has, so
// a second one could never sound; but memory counts strikes when it varies
// the pad, so it and the arc's shade must not turn one on either.
func TestHeldPadStaysOneStrike(t *testing.T) {
	p, _ := DeriveMood("dungeon", 3, 4, 0.3)
	p.Arrangement = "flooded-ruins"
	p.PadDensity = 1 // memory's vary wants the most strikes
	s := NewSynth(p)
	for s.pat < 24 {
		render(s, s.samplesPerRow)
		for row := 1; row < rows; row++ {
			if s.pats[2][row].note != 0 {
				t.Fatalf("pattern %d: the held pad strikes at row %d", s.pat, row)
			}
		}
		for k, pad := range s.motif.pads {
			if pad.on[1] {
				t.Fatalf("pattern %d: memory's pad for slot %d has a second strike", s.pat, k)
			}
		}
	}
}

func TestArrangementDrawDoesNotAllocate(t *testing.T) {
	p, _ := DeriveMood("dungeon", 3, 4, 0.8)
	p.Arrangement = "flooded-ruins"
	pat := 0
	if n := testing.AllocsPerRun(50, func() { drawPattern(p, pat, -1); pat++ }); n != 0 {
		t.Errorf("drawPattern allocates %v times with an arrangement, want 0", n)
	}
}

// sameRows compares two tracks by note, gain, gate and patch identity.
func sameRows(a, b [rows]trackRow) bool {
	for i := range a {
		x, y := a[i], b[i]
		if x.note != y.note || x.gain != y.gain || x.gateRows != y.gateRows || patchName(x.patch) != patchName(y.patch) {
			return false
		}
	}
	return true
}

// Switching arrangement with memory on starts memory afresh at the next
// pattern: its remembered pads carry the old table's strikes, which would
// otherwise keep playing, both ways.
func TestArrangementSwitchResetsMemory(t *testing.T) {
	for _, c := range []struct{ from, to string }{{"", "flooded-ruins"}, {"flooded-ruins", ""}} {
		p, _ := DeriveMood("dungeon", 3, 4, 0.3)
		p.PadDensity = 1
		p.Arrangement = c.from
		s := NewSynth(p)
		for s.pat < 6 {
			render(s, s.samplesPerRow)
		}
		p.Arrangement = c.to
		s.SetParameters(p, AtNextPattern)
		for s.pat < 7 {
			render(s, s.samplesPerRow)
		}
		late, held := false, false
		for s.pat < 18 {
			render(s, s.samplesPerRow)
			for row := 1; row < rows; row++ {
				late = late || s.pats[2][row].note != 0
			}
			held = held || s.pats[2][0].gateRows == rows
		}
		if c.to == "flooded-ruins" && late {
			t.Errorf("%q to %q: the pad still strikes after row 0", c.from, c.to)
		}
		if c.to == "" && held {
			t.Errorf("%q to %q: the pad still holds 16 rows", c.from, c.to)
		}
	}
}

// Without memory, a new arrangement leaves the arc where it was: the restart
// exists only to clear remembered lines.
func TestArrangementSwitchKeepsArcWithoutMemory(t *testing.T) {
	p, _ := DeriveMood("dungeon", 3, 4, 0.3)
	p.NoMemory = true
	s := NewSynth(p)
	for s.pat < 6 {
		render(s, s.samplesPerRow)
	}
	cyc := s.motif.cyc
	p.Arrangement = "flooded-ruins"
	s.SetParameters(p, AtNextPattern)
	for s.pat < 7 {
		render(s, s.samplesPerRow)
	}
	if s.motif.cyc <= cyc {
		t.Errorf("the arc started over: cycle %d before the switch, %d after", cyc, s.motif.cyc)
	}
}

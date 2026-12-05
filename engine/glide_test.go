package engine

import (
	"bytes"
	"reflect"
	"testing"
)

// glideEnds is a calm dungeon and the same dungeon tense: every setting
// tension moves differs between them, the tempo and the fifth's interval
// among them.
func glideEnds() (calm, tense Params) {
	return DeriveDungeon(7, 2, 0), DeriveDungeon(7, 2, 1)
}

// A glide moves the levels every row, the chances and the tempo only where
// a pattern begins, and the settings that are one thing or another once, at
// the first boundary. At the first boundary past its frames the parameters
// are the target's exactly.
func TestGlideMovesEachKindOfSettingItsOwnWay(t *testing.T) {
	calm, tense := glideEnds()
	s := NewSynth(calm)
	render(s, 1) // playing, so the glide starts at a known frame
	const seconds = 20.0
	s.GlideParameters(tense, seconds)
	total := glideFrames(seconds)
	var lastPulse float64
	var sawSwitch, sawOldFifth bool
	var switchedAt, tempoAt int64 // the frames the fifth's interval and the tempo first moved by
	type boundary struct {
		pat int
		bpm float64
	}
	var tempos []boundary
	for s.nframe < int64(total)+int64(nowBlock) {
		pat, bpm := s.pat, s.params.BPM
		render(s, nowBlock)
		f := float64(s.nframe) / float64(total)
		if s.glide.c == nil {
			break
		}
		if p := s.params.PulseGain; p < lastPulse {
			t.Fatalf("at %.2f the pulse fell from %v to %v on its way up", f, lastPulse, p)
		} else {
			lastPulse = p
		}
		if s.params.BPM != bpm {
			if s.pat == pat && s.row != 1 {
				t.Fatalf("at %.2f the tempo moved inside a pattern, at row %d", f, s.row)
			}
			if len(tempos) == 0 {
				tempoAt = s.nframe
			}
			tempos = append(tempos, boundary{s.pat, s.params.BPM})
		}
		switch s.params.FifthOffset {
		case calm.FifthOffset:
			if sawSwitch {
				t.Fatalf("at %.2f the fifth's interval went back to where it began", f)
			}
			sawOldFifth = true
		case tense.FifthOffset:
			if !sawSwitch {
				switchedAt = s.nframe
			}
			sawSwitch = true
		default:
			t.Fatalf("the fifth's interval is %d, which is neither end's", s.params.FifthOffset)
		}
	}
	if !sawSwitch {
		t.Error("the fifth's interval never changed on the way")
	}
	if !sawOldFifth {
		t.Error("the fifth's interval changed as the glide began: the test saw no wait for a boundary")
	}
	// the tempo moves only at a boundary, so the two moving together is the
	// fifth's interval changing at the first one
	if switchedAt != tempoAt {
		t.Errorf("the fifth's interval changed by frame %d and the tempo first moved by %d; want both at the first pattern boundary", switchedAt, tempoAt)
	}
	if len(tempos) < 2 {
		t.Errorf("the tempo moved %d times over %v s; want a step at each pattern", len(tempos), seconds)
	}
	for i := 1; i < len(tempos); i++ {
		if tempos[i].bpm <= tempos[i-1].bpm {
			t.Errorf("the tempo stepped from %v to %v on its way up", tempos[i-1].bpm, tempos[i].bpm)
		}
	}
	render(s, s.samplesPerRow+nowBlock) // the levels are set as a row steps
	if s.params.Grit != tense.Grit {
		t.Errorf("past its frames the levels are not the target's: grit %v, want %v", s.params.Grit, tense.Grit)
	}
	render(s, rows*s.samplesPerRow) // it ends at the first pattern boundary past its frames
	if s.glide.c != nil {
		t.Fatal("the glide is still running a pattern past its frames")
	}
	if !reflect.DeepEqual(s.params, tense.owned()) {
		t.Errorf("at its end the parameters are not the target's:\n got %+v\nwant %+v", s.params, tense.owned())
	}
	if s.cur.Load().p.Root != tense.Root || s.applied != s.cur.Load().seq {
		t.Error("at its end the change playing is not the glide's")
	}
}

// Part-way, the levels are the two ends' in the glide's proportion.
func TestGlideLevelsArePartWay(t *testing.T) {
	calm, tense := glideEnds()
	s := NewSynth(calm)
	render(s, 1)
	const seconds = 10.0
	s.GlideParameters(tense, seconds)
	render(s, glideFrames(seconds)/4)
	render(s, s.rowLeft+nowBlock) // to just past a row, where the levels are set
	f := float64(s.nframe-1) / float64(glideFrames(seconds))
	// the levels were set at the block after the row stepped, a little earlier
	if got, lo, hi := s.params.Grit, f-0.02, f+0.001; got < lo || got > hi {
		t.Errorf("a quarter of the way, grit is %v; want about %v (tension's own measure)", got, f)
	}
	want := calm.FifthGain + (tense.FifthGain-calm.FifthGain)*s.params.Grit
	if got := s.params.FifthGain; got < want-1e-9 || got > want+1e-9 {
		t.Errorf("the fifth's level is %v; want %v, as far along as grit", got, want)
	}
}

// A newer change replaces a glide on its way, whichever kind it is, and a
// second glide starts from the parameters the first had reached.
func TestANewerChangeReplacesAGlide(t *testing.T) {
	calm, tense := glideEnds()
	for _, tc := range []struct {
		name  string
		newer func(s *Synth)
		frame int // how long to play on before looking
	}{
		{"at once", func(s *Synth) { s.SetParameters(calm, AtOnce) }, 2 * nowBlock},
		{"at the next pattern", func(s *Synth) { s.SetParameters(calm, AtNextPattern) }, 0},
	} {
		s := NewSynth(calm)
		render(s, 1)
		s.GlideParameters(tense, 30)
		render(s, 3*SampleRate)
		tc.newer(s)
		n := tc.frame
		if n == 0 {
			n = rows * s.samplesPerRow // a whole pattern, so its boundary has passed
		}
		render(s, n)
		if s.glide.c != nil {
			t.Errorf("%s: the glide runs on under a newer change", tc.name)
		}
		if !reflect.DeepEqual(s.params, calm.owned()) {
			t.Errorf("%s: the parameters are not the newer change's: grit %v, bpm %v", tc.name, s.params.Grit, s.params.BPM)
		}
		render(s, 3*SampleRate)
		if s.params.Grit != calm.Grit {
			t.Errorf("%s: the replaced glide went on moving the levels: grit %v", tc.name, s.params.Grit)
		}
	}
	// a second glide, back down, starts where the first had got to
	s := NewSynth(calm)
	render(s, 1)
	s.GlideParameters(tense, 20)
	render(s, 8*SampleRate)
	reached := s.params.Grit
	s.GlideParameters(calm, 20)
	render(s, 2*nowBlock)
	if s.glide.from.Grit != reached || s.glide.c.p.Grit != calm.Grit {
		t.Errorf("the second glide runs from grit %v to %v; want from %v, where the first had got, to %v", s.glide.from.Grit, s.glide.c.p.Grit, reached, calm.Grit)
	}
	render(s, 4*SampleRate)
	if g := s.params.Grit; g >= reached || g <= calm.Grit {
		t.Errorf("four seconds into the way back, grit is %v; want between %v and %v", g, calm.Grit, reached)
	}
}

// A change staged for the boundary before a glide was asked for does not
// land over it: the glide is the newer.
func TestAnOlderBoundaryChangeDoesNotLandOverAGlide(t *testing.T) {
	calm, tense := glideEnds()
	other := DeriveOverworld(3, 2, 0)
	s := NewSynth(calm)
	render(s, 1)
	s.SetParameters(other, AtNextPattern)
	s.GlideParameters(tense, 40)
	render(s, (rows+1)*s.samplesPerRow)
	if s.glide.c == nil || s.params.Root == other.Root && other.Root != calm.Root {
		t.Errorf("the older change landed over the glide: glide running %v, root %d", s.glide.c != nil, s.params.Root)
	}
}

// No seconds is a change at once, and a glide renders the same every time.
func TestGlideOfNoLengthAndItsRender(t *testing.T) {
	calm, tense := glideEnds()
	a, b := NewSynth(calm), NewSynth(calm)
	render(a, 1)
	render(b, 1)
	a.GlideParameters(tense, 0)
	b.SetParameters(tense, AtOnce)
	if !bytes.Equal(render(a, 2*SampleRate), render(b, 2*SampleRate)) {
		t.Error("a glide of no length is not the change at once")
	}
	take := func() []byte {
		s := NewSynth(calm)
		render(s, SampleRate/2)
		s.GlideParameters(tense, 6)
		return render(s, 9*SampleRate)
	}
	one, two := take(), take()
	if !bytes.Equal(one, two) {
		t.Error("the same glide rendered twice differs")
	}
	s := NewSynth(calm)
	render(s, SampleRate/2)
	s.SetParameters(tense, AtOnce)
	if bytes.Equal(one, render(s, 9*SampleRate)) {
		t.Error("a glide renders as the change at once does: it did nothing over time")
	}
}

// A glide to the parameters already playing is heard as nothing: drawing the
// pattern again every row, as a glide does, moves no note, in a mood with a
// temperament and under a theme's grid as well.
func TestAGlideToTheSameParametersChangesNothing(t *testing.T) {
	g := Grid{Lead: [Steps]int{1, 0, 3, 0, 5, 0, 3, 0, 1, 0, 3, 0, 5, 0, 8, 0}, Generated: BedLayers, Arc: GridLanes, Varies: LayerLead}
	for _, mood := range []string{"dungeon", "rust", "village"} {
		for _, theme := range []*Theme{nil, {Grids: []Grid{g}, Then: ThenLoop}} {
			p, ok := DeriveMood(mood, 7, 2, 0.4)
			if !ok {
				t.Fatalf("no mood %s", mood)
			}
			take := func(glide bool) []byte {
				s := NewSynth(p)
				if theme != nil {
					s.PlayTheme(theme)
				}
				out := render(s, SampleRate)
				if glide {
					s.GlideParameters(p, 12)
				}
				return append(out, render(s, 20*SampleRate)...)
			}
			if !bytes.Equal(take(false), take(true)) {
				t.Errorf("%s, theme %v: a glide to the same parameters changed the render", mood, theme != nil)
			}
		}
	}
}

// A caller that replaces its glide every second, as a driver following a
// falling tension does, still gets the settings that cannot glide: each
// lands at the next pattern boundary, whichever glide is running by then.
func TestGlidesReplacedBeforeTheyEndStillChangeWhatCannotGlide(t *testing.T) {
	s := NewSynth(DeriveDungeon(7, 2, 1))
	render(s, 1)
	calm := DeriveDungeon(7, 2, 0)
	for i := 1; i <= 20; i++ {
		// each a little calmer than the last, and none given time to finish
		s.GlideParameters(DeriveDungeon(7, 2, 1-float64(i)/20), 30)
		render(s, SampleRate)
	}
	if s.glide.c == nil {
		t.Fatal("no glide is running: the test's glides were long enough to overlap")
	}
	if s.params.FifthOffset != calm.FifthOffset {
		t.Errorf("after twenty seconds of falling glides the fifth's interval is %d; want the calm %d", s.params.FifthOffset, calm.FifthOffset)
	}
}

// A glide shorter than what is left of its pattern moves the levels in its
// time and nothing else until the pattern ends: the key and the tempo change
// where a pattern begins.
func TestAShortGlideChangesTheKeyAndTempoAtTheBoundary(t *testing.T) {
	calm := DeriveDungeon(7, 2, 0)
	other := DeriveOverworld(3, 2, 1)
	if other.Root == calm.Root || other.BPM == calm.BPM {
		t.Fatal("the test's two moods share a key or a tempo")
	}
	s := NewSynth(calm)
	render(s, 2*s.samplesPerRow)
	s.GlideParameters(other, 0.5)
	render(s, 2*SampleRate) // the glide's half second and three more, well inside the pattern
	if s.pat != 0 {
		t.Fatalf("the test ran into pattern %d", s.pat)
	}
	if s.params.Root != calm.Root || s.params.BPM != calm.BPM {
		t.Errorf("mid-pattern the root is %d and the tempo %v; want the first mood's %d and %v until the boundary", s.params.Root, s.params.BPM, calm.Root, calm.BPM)
	}
	if s.params.DroneGain != other.DroneGain {
		t.Errorf("past its half second the drone's level is %v; want the target's %v", s.params.DroneGain, other.DroneGain)
	}
	render(s, rows*s.samplesPerRow)
	if s.glide.c != nil || !reflect.DeepEqual(s.params, other.owned()) {
		t.Errorf("a pattern on, the glide is running %v and the root is %d; want it ended on the target", s.glide.c != nil, s.params.Root)
	}
}

// A change waiting for the boundary when a glide begins will never land, so
// it stops being reported as pending and one-shots stop being pitched to it.
func TestAGlideTakesTheOlderWaitingChangeOutOfItsMailbox(t *testing.T) {
	calm, tense := glideEnds()
	s := NewSynth(calm)
	render(s, 2*s.samplesPerRow)
	s.SetParameters(DeriveOverworld(3, 2, 0), AtNextPattern)
	s.GlideParameters(tense, 40)
	render(s, 2*nowBlock)
	if s.staged() != nil {
		t.Error("the change the glide replaced is still staged")
	}
	if got := s.effective().p.Root; got != calm.Root {
		t.Errorf("a one-shot would be pitched to root %d; want %d, the key still playing", got, calm.Root)
	}
	// one asked for after the glide is newer, and stays
	s.SetParameters(calm, AtNextPattern)
	render(s, 2*nowBlock)
	if s.staged() == nil {
		t.Error("a change asked for after the glide was dropped with the older one")
	}
}

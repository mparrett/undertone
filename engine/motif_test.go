package engine

import (
	"bytes"
	"io"
	"math"
	"runtime"
	"slices"
	"testing"
)

// patternChord repeats buildPatterns' first draw; the lines read back from a
// fresh pattern and written again must give the same notes.
func TestPatternChordMatches(t *testing.T) {
	for _, mood := range MoodNames() {
		for _, seed := range []uint64{0, 1, 7, 42, 1<<63 + 5} {
			for _, tension := range []float64{0, 0.5, 1} {
				p, _ := DeriveMood(mood, seed, 3, tension)
				p = p.sanitized()
				// trims, a game's and a mood's, so the levels below are checked
				// with them: no built-in mood sets its own yet
				p.LeadDB, p.MoodLeadDB, p.PadDB, p.MoodPadDB = 2, -5, -1, 3
				for pat := range 40 {
					fresh := buildPatterns(p, pat)
					on, onLines := drawPattern(p, pat, chordDraw(p, pat))
					onLines.voice(&p, &on)
					for tr := range nTracks {
						for i := range rows {
							if on[tr][i].note != fresh[tr][i].note || on[tr][i].gain != fresh[tr][i].gain {
								t.Fatalf("%s seed %d pattern %d: drawPattern on its own chord differs", mood, seed, pat)
							}
						}
					}
					// a fresh slot: memory takes the lines as drawn and voices them
					got, l := drawPattern(p, pat, -1)
					var m motifState
					m.nProg, m.chord, m.fresh, m.mem = 1, chordDraw(p, pat), true, true
					p.Memory = &Memory{}
					m.lens[secHold] = 100
					m.sec = secHold
					m.reshape(&p, pat, &l, nil)
					l.voice(&p, &got)
					p.Memory = nil
					for _, tr := range []int{2, 3} {
						for i := range rows {
							if fresh[tr][i].note != got[tr][i].note {
								t.Fatalf("%s seed %d tension %v pattern %d track %d row %d: fresh %d, read back %d",
									mood, seed, tension, pat, tr, i, fresh[tr][i].note, got[tr][i].note)
							}
							// and at the generator's level, trims included
							if fresh[tr][i].gain != got[tr][i].gain {
								t.Fatalf("%s seed %d pattern %d track %d row %d: gain %v, read back %v",
									mood, seed, pat, tr, i, fresh[tr][i].gain, got[tr][i].gain)
							}
						}
					}
				}
			}
		}
	}
}

func renderFor(p Params, seconds float64) []byte {
	s := NewSynth(p)
	var b bytes.Buffer
	io.CopyN(&b, s, int64(seconds*SampleRate)*4)
	return b.Bytes()
}

func TestMotifSeeded(t *testing.T) {
	tm, _ := TemperamentFor("rust")
	p, _ := bareMood("rust", 7, 3, 0.5)
	// an arc that opens at the hold plays as the mood does without one until
	// its first change, so the build stands in for that here
	tm.Phrasing.Build = true
	p.Phrasing, p.Memory = &tm.Phrasing, &tm.Memory
	a, b := renderFor(p, 10), renderFor(p, 10)
	if !bytes.Equal(a, b) {
		t.Fatal("the same seed rendered two ways with a temperament")
	}
	p.Phrasing, p.Memory = nil, nil
	if bytes.Equal(a, renderFor(p, 10)) {
		t.Fatal("a temperament changed nothing")
	}
}

// The arc visits every section it planned, and a lead line stays in the
// generator's range whatever the mutations do to it.
// motifPattern is one boundary of the arc without a Synth.
func motifPattern(m *motifState, p *Params, pat int) ([nTracks][rows]trackRow, [nDrums][rows]drumHit) {
	m.advance(p, pat, writing{})
	sp := *p
	if m.phr {
		sp = m.shaded(*p)
	}
	chord := -1
	if m.mem {
		chord = m.chord
	}
	pats, l := drawPattern(sp, pat, chord)
	drums := buildDrums(sp, pat)
	m.reshape(&sp, pat, &l, nil)
	l.voice(&sp, &pats)
	for row := range rows {
		m.arcRow(&sp, row, 0, 0, &pats, &drums)
	}
	return pats, drums
}

// The arc visits every section it planned, a lead line stays in the
// generator's range whatever the mutations do to it, and a return plays the
// home cycle's chords and lines in order.
func TestMotifArcAndBounds(t *testing.T) {
	for _, mood := range []string{"dungeon", "rust"} {
		tm, _ := TemperamentFor(mood)
		tm.Phrasing.Build = true
		p, _ := DeriveMood(mood, 11, 2, 0.3)
		p.Phrasing, p.Memory = &tm.Phrasing, &tm.Memory
		p = p.sanitized()
		var m motifState
		seen := map[string]bool{}
		n := len(p.Scale)
		returns := 0
		for pat := range 300 {
			motifPattern(&m, &p, pat)
			seen[m.sec.String()] = true
			l := m.leads[m.slot]
			for i := range rows {
				if d := int(l.deg[i]); l.on[i] && (d < 3 || d > 2*n+3) {
					t.Fatalf("%s: lead degree %d out of range", mood, d)
				}
			}
			if m.sec == secReturn && m.secPos < m.homeNProg {
				returns++
				if m.slot != m.secPos || m.prog != m.homeProg || m.chord != int(m.homeProg[m.slot]) {
					t.Fatalf("%s pattern %d: return slot %d chord %d, want slot %d of %v", mood, pat, m.slot, m.chord, m.secPos, m.homeProg)
				}
				if m.homeHave[m.slot] && m.leads[m.slot] != m.homeLeads[m.slot] {
					t.Fatalf("%s pattern %d: the return changed the home line", mood, pat)
				}
			}
		}
		for _, sec := range []string{"build", "hold", "thin", "break", "return"} {
			if !seen[sec] {
				t.Errorf("%s: the arc never reached %s", mood, sec)
			}
		}
		if returns == 0 {
			t.Errorf("%s: no return", mood)
		}
	}
}

// High tension holds off the break and keeps the drums in; a rising one holds
// off the break too; and phrases shorten as tension rises.
func TestMotifTension(t *testing.T) {
	tm, _ := TemperamentFor("rust")
	phraseLen := func(tension float64) float64 {
		p, _ := DeriveMood("rust", 3, 2, tension)
		p.Phrasing, p.Memory = &tm.Phrasing, &tm.Memory
		p = p.sanitized()
		var m motifState
		for pat := range 400 {
			_, drums := motifPattern(&m, &p, pat)
			if tension > 0.6 && m.sec == secBreak {
				t.Fatalf("tension %v: a break at pattern %d", tension, pat)
			}
			if tension > 0.6 {
				want := buildDrums(m.shaded(p), pat)
				for d := range drums {
					for i := range rows - 4 { // a fill may rewrite the last rows
						if drums[d][i].on != want[d][i].on {
							t.Fatalf("tension %v pattern %d (%s): drum %d row %d at %v, want %v",
								tension, pat, m.sec, d, i, drums[d][i].on, want[d][i].on)
						}
					}
				}
			}
		}
		return 400 / float64(m.phrase+1)
	}
	if lo, hi := phraseLen(0.1), phraseLen(0.9); hi >= lo*0.8 {
		t.Errorf("phrases at tension 0.9 average %.1f patterns, at 0.1 %.1f: want shorter", hi, lo)
	}

	// a ramp: tension rising every pattern never breaks; the same tension
	// held does
	breaks := func(slope float64) int {
		var m motifState
		n := 0
		for pat := range 70 {
			p, _ := DeriveMood("rust", 3, 2, 0.02+slope*float64(pat))
			p.Phrasing, p.Memory = &tm.Phrasing, &tm.Memory
			p = p.sanitized()
			motifPattern(&m, &p, pat)
			if m.sec == secBreak {
				n++
			}
		}
		return n
	}
	if n := breaks(0.008); n != 0 {
		t.Errorf("%d break patterns while tension rises", n)
	}
	if breaks(0) == 0 {
		t.Error("no break at a held tension: the ramp check proves nothing")
	}
}

// Phrasing and the drums' fills follow the game's tension, not the pulse's
// level: a mood may curve pulse-gain of its own (MoodSpec.Pulse), and the
// same tension then plays the same arc and the same drums at any pulse.
func TestPulseLevelLeavesTheArc(t *testing.T) {
	tm, _ := TemperamentFor("rust")
	run := func(pulse float64) (secs []section, drums [][nDrums][rows]drumHit) {
		p, _ := DeriveMood("rust", 3, 2, 0)
		p.Phrasing, p.Memory = &tm.Phrasing, &tm.Memory
		p.PulseGain = pulse
		p = p.sanitized()
		var m motifState
		for pat := range 200 {
			_, d := motifPattern(&m, &p, pat)
			secs, drums = append(secs, m.sec), append(drums, d)
		}
		return secs, drums
	}
	quiet, quietDrums := run(0)
	loud, loudDrums := run(1)
	if !slices.Contains(quiet, secBreak) {
		t.Fatal("no break at tension 0: the check proves nothing")
	}
	for pat := range quiet {
		if quiet[pat] != loud[pat] {
			t.Fatalf("pattern %d: %s at pulse 0, %s at pulse 1, the same tension", pat, quiet[pat], loud[pat])
		}
		if quietDrums[pat] != loudDrums[pat] {
			t.Fatalf("pattern %d: the drums differ between pulse 0 and 1 at the same tension", pat)
		}
	}
}

// The drums' fills, rolls and flams the same: tension's, at any pulse.
func TestPulseLevelLeavesTheDrums(t *testing.T) {
	differ := false
	for _, mood := range MoodNames() {
		p, _ := DeriveMood(mood, 7, 3, 0.2)
		q := p
		p.PulseGain, q.PulseGain = 0, 1
		for pat := range 64 {
			if buildDrums(p.sanitized(), pat) != buildDrums(q.sanitized(), pat) {
				t.Fatalf("%s pattern %d: the drums differ between pulse 0 and 1 at the same tension", mood, pat)
			}
			p.Tension = 0.9
			differ = differ || buildDrums(p.sanitized(), pat) != buildDrums(q.sanitized(), pat)
			p.Tension = 0.2
		}
	}
	if !differ {
		t.Error("tension moves no drum in any mood: the check proves nothing")
	}
}

func TestMotifDoesNotAllocate(t *testing.T) {
	old := runtime.MemProfileRate
	runtime.MemProfileRate = 1
	defer func() { runtime.MemProfileRate = old }()
	var synths []*Synth
	for _, mood := range []string{"dungeon", "rust"} {
		tm, _ := TemperamentFor(mood)
		p, _ := DeriveMood(mood, 7, 4, 0.6)
		p.Phrasing, p.Memory = &tm.Phrasing, &tm.Memory
		synths = append(synths, NewSynth(p))
	}
	buf := make([]byte, benchSlice*4)
	before := readAllocs()
	for _, s := range synths {
		for range 5 * rows * s.samplesPerRow / benchSlice {
			s.Read(buf)
		}
	}
	if n := readAllocs() - before; n != 0 {
		t.Errorf("%d allocations inside Synth.Read with a temperament, want 0", n)
	}
}

// The boundary's own cost, beside what a pattern costs to render.
func BenchmarkMotifBoundary(b *testing.B) {
	tm, _ := TemperamentFor("rust")
	p, _ := DeriveMood("rust", 7, 3, 0.5)
	p.Phrasing, p.Memory = &tm.Phrasing, &tm.Memory
	p = p.sanitized()
	var m motifState
	b.ReportAllocs()
	for i := range b.N {
		motifPattern(&m, &p, i)
	}
}

// The identity phrasing, nil or the zero value, without memory, renders bit
// for bit as the generator alone: the motif code doesn't run.
func TestIdentityPhrasingIsBitExact(t *testing.T) {
	for _, mood := range []string{"dungeon", "rust", "village"} {
		p, _ := bareMood(mood, 7, 2, 0.4)
		off := renderFor(p, 30)
		p.Phrasing = &Phrasing{}
		if !bytes.Equal(off, renderFor(p, 30)) {
			t.Errorf("%s: the zero Phrasing changed the render", mood)
		}
		tm, _ := TemperamentFor(mood)
		ph := tm.Phrasing
		ph.PhraseMax = 0 // the identity, whatever else is set
		p.Phrasing = &ph
		if !bytes.Equal(off, renderFor(p, 30)) {
			t.Errorf("%s: a Phrasing with PhraseMax 0 changed the render", mood)
		}
	}
}

// The trace answers with or without phrasing: under the identity it is
// phrase 0, held, however long the music runs.
func TestIdentityTrace(t *testing.T) {
	tm, _ := TemperamentFor("rust")
	for _, mem := range []*Memory{nil, &tm.Memory} {
		p, _ := bareMood("rust", 7, 2, 0.3)
		p.Memory = mem
		s := NewSynth(p)
		buf := make([]byte, 4096)
		for range int(90 * SampleRate / 1024) {
			s.Read(buf)
			if m := s.MotifTrace(); m.Section != "hold" || m.Phrase != 0 {
				t.Fatalf("memory %v: trace %+v, want phrase 0 in a hold", mem != nil, m)
			}
		}
	}
}

// Phrasing without memory arranges and colours the generator's own pattern:
// every pitched note it plays is the one the generator draws on the shaded
// params, or silence where the arc took a layer out; only the pad's second
// strike may be added. The chord is the generator's.
func TestPhrasingKeepsChordsAndLines(t *testing.T) {
	for _, mood := range []string{"dungeon", "rust", "village"} {
		tm, _ := TemperamentFor(mood)
		p, _ := bareMood(mood, 7, 2, 0.3)
		p.Phrasing = &tm.Phrasing
		p = p.sanitized()
		var m motifState
		kept, dropped := 0, 0
		for pat := range 200 {
			got, _ := motifPattern(&m, &p, pat)
			if m.chord != chordDraw(p, pat) {
				t.Fatalf("%s pattern %d: chord %d, the generator draws %d", mood, pat, m.chord, chordDraw(p, pat))
			}
			want := buildPatterns(m.shaded(p), pat)
			for tr := range nTracks {
				for i := range rows {
					g, w := got[tr][i].note, want[tr][i].note
					if tr == trackLead && w != 0 {
						w += 12 * m.to.Lift // the section's register, which the arc gives the row
					}
					switch {
					case g == w && g != 0:
						kept++
					case g == 0 && w != 0:
						dropped++
					case g == w:
					case tr == 2 && i == 8 && w == 0 && m.to.Pad > 0:
					default:
						t.Fatalf("%s pattern %d (%s) track %d row %d: note %d, the generator's %d", mood, pat, m.sec, tr, i, g, w)
					}
				}
			}
		}
		if kept == 0 || dropped == 0 {
			t.Errorf("%s: %d notes kept, %d dropped: want both", mood, kept, dropped)
		}
	}
}

// Memory under the identity phrasing develops its lines in one endless hold:
// lines change, but nothing of the arc runs. The drums, which only the arc
// touches, play as without memory, and the chords keep to the cycle.
func TestMemoryUnderIdentity(t *testing.T) {
	for _, mood := range []string{"dungeon", "rust"} {
		tm, _ := TemperamentFor(mood)
		p, _ := bareMood(mood, 7, 2, 0.3)
		p.Memory = &tm.Memory
		p = p.sanitized()
		var m motifState
		changed := 0
		for pat := range 200 {
			_, drums := motifPattern(&m, &p, pat)
			if m.sec != secHold || m.phrase != 0 || m.fill || m.to != (Shade{}) {
				t.Fatalf("%s pattern %d: section %s phrase %d fill %v colour %+v", mood, pat, m.sec, m.phrase, m.fill, m.to)
			}
			if drums != buildDrums(p, pat) {
				t.Fatalf("%s pattern %d: memory alone changed the drums", mood, pat)
			}
			if m.chord != int(m.prog[m.slot]) {
				t.Fatalf("%s pattern %d: chord %d off the cycle", mood, pat, m.chord)
			}
			if m.lastLead != "repeat" && m.lastLead != "fresh" {
				changed++
			}
		}
		if changed == 0 {
			t.Errorf("%s: no line changed in 200 patterns", mood)
		}
	}
}

// Phrasing without memory sizes its sections from the phrase's length alone:
// the chord cycle it draws is never played, so it must not stretch a return
// or a hold. Every phrase's thin, hold and return add up to its length, with
// the return the plain minimum.
func TestPhrasingIgnoresTheCycle(t *testing.T) {
	longer := 0
	for _, mood := range MoodNames() {
		tm, ok := TemperamentFor(mood)
		if !ok {
			continue
		}
		for seed := range uint64(40) {
			p, _ := DeriveMood(mood, seed, 2, 0.3)
			p.Phrasing = &tm.Phrasing
			p = p.sanitized()
			m := motifState{phr: true}
			for ph := range 4 {
				m.phrase = ph
				m.plan(&p, ph*20, ph == 0)
				n := m.lens[secHold] + m.lens[secThin] + m.lens[secReturn]
				if m.lens[secReturn] != max(2, n/5) || m.lens[secThin] != max(1, n/5) {
					t.Fatalf("%s seed %d phrase %d: return %d, thin %d in %d patterns; want %d and %d",
						mood, seed, ph, m.lens[secReturn], m.lens[secThin], n, max(2, n/5), max(1, n/5))
				}
				if m.homeNProg > max(2, n/5) {
					longer++ // a case the cycle would have stretched
				}
			}
		}
	}
	if longer == 0 {
		t.Error("no phrase drew a cycle longer than its return: the test proves nothing")
	}
}

// knobRun plays rust with full phrasing and a restless memory under the given
// knobs, and reports what its lines did. Restlessness is high so every kind
// of change turns up in a few hundred patterns.
func knobRun(t *testing.T, set func(*Memory)) (redraws, small, returnChanges, newCycles int) {
	t.Helper()
	tm, _ := TemperamentFor("rust")
	mem := NewMemory(0.9)
	set(&mem)
	p, _ := DeriveMood("rust", 7, 2, 0.3)
	p.Phrasing, p.Memory = &tm.Phrasing, &mem
	p = p.sanitized()
	var m motifState
	phrase, home := 0, [maxProg]int8{}
	for pat := range 600 {
		motifPattern(&m, &p, pat)
		if pat == 0 || m.phrase != phrase {
			if pat > 0 && m.homeProg != home {
				newCycles++
			}
			phrase, home = m.phrase, m.homeProg
		}
		for _, l := range []string{m.lastLead, m.lastPad} {
			switch l {
			case "redraw":
				redraws++
			case "shift", "drop", "add", "rotate", "invert", "octave", "revoice":
				small++
			}
			if m.sec == secReturn && l != "home" && l != "fresh" {
				returnChanges++
			}
		}
	}
	return
}

// Each memory knob does what it says, and only that: Leap splits redraws
// from small changes, ReturnDrift lets a return move off home, CycleChurn
// brings new chord cycles.
func TestMemoryKnobs(t *testing.T) {
	if r, s, _, _ := knobRun(t, func(m *Memory) { m.Leap = 0 }); r != 0 || s == 0 {
		t.Errorf("Leap 0: %d redraws, %d small changes; want none and some", r, s)
	}
	if r, s, _, _ := knobRun(t, func(m *Memory) { m.Leap = 1 }); r == 0 || s != 0 {
		t.Errorf("Leap 1: %d redraws, %d small changes; want some and none", r, s)
	}
	if _, _, rc, _ := knobRun(t, func(m *Memory) { m.ReturnDrift = 0 }); rc != 0 {
		t.Errorf("ReturnDrift 0: a return changed its lines %d times", rc)
	}
	if _, _, rc, _ := knobRun(t, func(m *Memory) { m.ReturnDrift = 1 }); rc == 0 {
		t.Error("ReturnDrift 1: no return changed its lines")
	}
	if _, _, _, nc := knobRun(t, func(m *Memory) { m.CycleChurn = 0 }); nc != 0 {
		t.Errorf("CycleChurn 0: %d new cycles", nc)
	}
	if _, _, _, nc := knobRun(t, func(m *Memory) { m.CycleChurn = 1 }); nc == 0 {
		t.Error("CycleChurn 1: no new cycle")
	}
}

// bareMood is DeriveMood with the mood's temperament turned off, as every
// mood played before it was on by default: for tests of the generator, or of
// one part set directly with nothing of the mood's behind it.
func bareMood(name string, seed uint64, level int, tension float64) (Params, bool) {
	p, ok := DeriveMood(name, seed, level, tension)
	return bare(p), ok
}

// bare is p with the mood's temperament turned off.
func bare(p Params) Params {
	p.NoPhrasing, p.NoMemory = true, true
	return p
}

// A derive hands on the mood's temperament, which plays unless the host
// turns it off: on, exactly as if set directly; off, exactly as a mood with
// none; and a temperament set directly wins over the mood's.
func TestMoodTemperamentDefault(t *testing.T) {
	const n = 20 * SampleRate
	p, _ := DeriveMood("rust", 7, 2, 0.3)
	if p.MoodPhrasing == nil || p.MoodMemory == nil {
		t.Fatal("rust derives without its temperament")
	}
	tm, _ := TemperamentFor("rust")
	// opening at the hold, the mood plays as it does without a temperament
	// for longer than this renders: a build is heard from the first row
	built := *p.MoodPhrasing
	built.Build, tm.Phrasing.Build = true, true
	p.MoodPhrasing = &built
	bare := p
	bare.MoodPhrasing, bare.MoodMemory = nil, nil
	none := render(NewSynth(bare), n)
	turnedOff := p
	turnedOff.NoPhrasing, turnedOff.NoMemory = true, true
	if !slices.Equal(render(NewSynth(turnedOff), n), none) {
		t.Fatal("a temperament turned off still played")
	}
	on := p
	direct := bare
	direct.Phrasing, direct.Memory = &tm.Phrasing, &tm.Memory
	got := render(NewSynth(on), n)
	if slices.Equal(got, none) {
		t.Fatal("a derived mood played without its temperament")
	}
	if !slices.Equal(got, render(NewSynth(direct), n)) {
		t.Fatal("the mood's temperament plays other than when set directly")
	}
	// a direct Memory (here a frozen one) wins over the mood's
	frozen := NewMemory(0)
	on.Memory = &frozen
	if s := on.sanitized(); s.Memory != &frozen || s.Phrasing != p.MoodPhrasing {
		t.Fatal("a direct Memory did not win, or the mood's phrasing went with it")
	}
}

// A host may take phrasing or memory away mid-pattern with an AtOnce change;
// the motif keeps what the last boundary saw until the next, so the rest of
// the pattern must play without what was taken, not dereference it.
func TestTakenAwayMidPattern(t *testing.T) {
	for _, off := range []string{"memory", "phrasing", "both"} {
		p, _ := DeriveMood("rust", 7, 2, 0.3)
		q := p
		q.NoMemory = off != "phrasing"
		q.NoPhrasing = off != "memory"
		// at every second of two minutes, so some land in each section
		s := NewSynth(p)
		for range 120 {
			render(s, SampleRate)
			s.SetParameters(q, AtOnce)
			render(s, SampleRate/4)
			s.SetParameters(p, AtOnce)
		}
	}
}

// Presets are in range and in the order their docs give: memory from still
// to restless, phrasing from long to short.
func TestPresets(t *testing.T) {
	seen := map[string]bool{}
	prev := -1.0
	for _, mp := range MemoryPresets() {
		m := mp.Memory
		for _, x := range []float64{m.Restlessness, m.Leap, m.ReturnDrift, m.CycleChurn} {
			if x < 0 || x > 1 {
				t.Errorf("%s: a knob out of 0..1: %+v", mp.Name, m)
			}
		}
		if m.Restlessness <= prev {
			t.Errorf("%s: restlessness %v not above the one before", mp.Name, m.Restlessness)
		}
		prev = m.Restlessness
		if seen[mp.Name] {
			t.Errorf("%s twice", mp.Name)
		}
		seen[mp.Name] = true
	}
	prevMax := math.MaxInt
	for _, pp := range PhrasingPresets() {
		if pp.PhraseMin < 5 || pp.PhraseMin > pp.PhraseMax || pp.BreakChance < 0 || pp.BreakChance > 1 {
			t.Errorf("%s: lengths %d-%d, break %v", pp.Name, pp.PhraseMin, pp.PhraseMax, pp.BreakChance)
		}
		if pp.PhraseMax >= prevMax {
			t.Errorf("%s: not shorter than the one before", pp.Name)
		}
		prevMax = pp.PhraseMax
		if seen[pp.Name] {
			t.Errorf("%s twice", pp.Name)
		}
		seen[pp.Name] = true
		tm, _ := TemperamentFor("rust")
		got := pp.Apply(tm.Phrasing)
		if !slices.Equal(got.Drop, tm.Phrasing.Drop) || got.Shade != tm.Phrasing.Shade {
			t.Errorf("%s: Apply changed the mood's drops or colour", pp.Name)
		}
	}
}

// A strike voices only the chord tones its step allows: two {:strike 1}
// steps are the root each time, whatever the section's colour or memory
// does to the line.
func TestPadStrikeKeepsItsTones(t *testing.T) {
	root := padLine{n: 2, tones: [2]int8{1, 1}, on: [2]bool{true, false}}
	shaded := root
	padShade(&shaded, Shade{Pad: 1})
	if !shaded.on[1] || shaded.voice[1] != 0 {
		t.Errorf("both strikes: %+v, want the second struck on the root", shaded)
	}
	p := Params{PadDensity: 0.75}
	for seed := range uint64(200) {
		m := motifState{me: Memory{Leap: 0}}
		m.pads[m.slot] = root
		r := rng{s: seed + 1}
		for range 8 {
			m.decidePad(&p, &root, &r, 1)
			if v := m.pads[m.slot].voice; v != [2]int8{} {
				t.Fatalf("seed %d: memory voiced %v on {:strike 1} strikes, want the root", seed, v)
			}
		}
	}
}

// A fresh arc opens at the hold, every layer in, unless its phrasing asks for
// a build: a host that starts the music hears it at once. A game measured a
// mood's first 10 s about 13 dB down under the build every arc used to open
// with (2026-12-08).
func TestMotifOpensAtTheHold(t *testing.T) {
	for _, mood := range MoodNames() {
		tm, ok := TemperamentFor(mood)
		if !ok {
			continue
		}
		if tm.Phrasing.Build {
			t.Errorf("%s: a built-in mood opens with a build", mood)
		}
		for _, build := range []bool{false, true} {
			ph := tm.Phrasing
			ph.Build = build
			p, _ := DeriveMood(mood, 11, 2, 0.3)
			p.Phrasing, p.Memory = &ph, &tm.Memory
			p = p.sanitized()
			var m motifState
			built := false
			for pat := range 60 {
				motifPattern(&m, &p, pat)
				if pat == 0 && (m.sec == secBuild) != build {
					t.Errorf("%s, build %v: the arc opened at %s", mood, build, m.sec)
				}
				if pat == 0 && !build {
					for _, l := range ph.Drop {
						if g := m.arcLevel(&p, l); g != 1 {
							t.Errorf("%s: a layer the arc may drop opened at %g", mood, g)
						}
					}
				}
				built = built || (pat > 0 && m.sec == secBuild && m.secPos == 0)
			}
			if built {
				t.Errorf("%s, build %v: a later phrase built", mood, build)
			}
		}
	}
}

// A phrasing that comes to ask for a build while the music plays gets one:
// the arc starts afresh. Taking the request back leaves the arc alone.
func TestMotifBuildAskedForMidMusic(t *testing.T) {
	tm, _ := TemperamentFor("dungeon")
	ph := tm.Phrasing
	p, _ := DeriveMood("dungeon", 11, 2, 0.3)
	p.Phrasing, p.Memory = &ph, &tm.Memory
	p = p.sanitized()
	var m motifState
	for pat := range 3 {
		motifPattern(&m, &p, pat)
	}
	if m.sec != secHold {
		t.Fatalf("three patterns in, the arc is at %s", m.sec)
	}
	built := ph
	built.Build = true
	p.Phrasing = &built
	motifPattern(&m, &p, 3)
	if m.sec != secBuild || m.secPos != 0 {
		t.Fatalf("asked for a build, the arc is at %s, pattern %d of it", m.sec, m.secPos)
	}
	p.Phrasing = &ph
	motifPattern(&m, &p, 4)
	if m.sec != secBuild || m.secPos != 1 {
		t.Errorf("the request taken back, the arc is at %s, pattern %d of it", m.sec, m.secPos)
	}
}

// The same through the synth, where an AtOnce change is taken mid-pattern
// before the boundary sees it: the request must still be new there.
func TestSynthBuildAskedForMidPattern(t *testing.T) {
	p, _ := DeriveMood("dungeon", 11, 2, 0.3)
	s := NewSynth(p)
	pattern := float64(rows*s.samplesPerRow) / SampleRate
	playedRMS(s, 2.4*pattern)
	if sec := s.MotifTrace().Section; sec != secHold.String() {
		t.Fatalf("two patterns in, the arc is at %s", sec)
	}
	built := *p.MoodPhrasing
	built.Build = true
	p.MoodPhrasing = &built
	s.SetParameters(p, AtOnce)
	playedRMS(s, pattern)
	if sec := s.MotifTrace().Section; sec != secBuild.String() {
		t.Errorf("a pattern after a build was asked for at once, the arc is at %s", sec)
	}
}

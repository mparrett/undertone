package engine

import (
	"bytes"
	"encoding/binary"
	"math"
	"slices"
	"testing"
)

// A mood staged with SetParametersNow is heard within one block of the call,
// mid-pattern or just after a pattern's last row has stepped, and the drone
// has moved to the new mood's patch once the fades are done.
func TestMoodChangeHeardWithinABlock(t *testing.T) {
	dungeon, _ := DeriveMood("dungeon", 7, 2, 0)
	rust, _ := DeriveMood("rust", 7, 2, 0)
	for _, c := range []struct {
		name string
		rows int // rows stepped before the change
	}{{"mid-pattern", 5}, {"after the last row", rows}} {
		a, b := NewSynth(dungeon), NewSynth(dungeon)
		lead := (c.rows-1)*a.samplesPerRow + 1 // just past the row's step
		render(a, lead)
		render(b, lead)
		a.SetParameters(rust, AtOnce)
		switched, kept := render(a, nowBlock), render(b, nowBlock)
		if bytes.Equal(switched, kept) {
			t.Errorf("%s: no change heard within %d frames", c.name, nowBlock)
		}
		render(a, 2*fadeFrames+1)
		if v := &a.voices[0]; !samePatch(v.patch, rust.Palette.Drone) || v.gain != v.gainTo {
			t.Errorf("%s: after the fades the drone is not rust's at full gain", c.name)
		}
	}
}

// The switch fades instead of cutting: the largest sample-to-sample step
// across it stays near the largest either mood takes playing steadily.
func TestMoodChangeDoesNotClick(t *testing.T) {
	dungeon, _ := DeriveMood("dungeon", 7, 2, 0)
	rust, _ := DeriveMood("rust", 7, 2, 0)
	steady := max(steadyStep(dungeon), steadyStep(rust))
	s := NewSynth(dungeon)
	render(s, 5*s.samplesPerRow)
	s.SetParameters(rust, AtOnce)
	if got := maxStep(render(s, nowBlock+4*fadeFrames)); got > 2*steady {
		t.Errorf("largest step across the switch is %d, against %d steady", got, steady)
	}
}

// Re-staging the params already playing redraws the same notes, so it
// changes nothing: an editor may send the same params on every keystroke.
func TestRestagingSameParamsChangesNothing(t *testing.T) {
	p, _ := DeriveMood("village", 3, 4, 0.5)
	a, b := NewSynth(p), NewSynth(p)
	for range 40 {
		a.SetParameters(p, AtOnce)
		if !bytes.Equal(render(a, 3001), render(b, 3001)) {
			t.Fatal("re-staging the same params changed the render")
		}
	}
}

// steadyStep is the largest sample-to-sample step p takes in its first
// seconds: saws step sharply every cycle, so this differs by mood.
func steadyStep(p Params) int {
	return maxStep(render(NewSynth(p), 6*SampleRate))
}

func maxStep(pcm []byte) int {
	best, prev := 0, int(int16(binary.LittleEndian.Uint16(pcm)))
	for i := 4; i < len(pcm); i += 4 {
		x := int(int16(binary.LittleEndian.Uint16(pcm[i:])))
		best = max(best, abs(x-prev))
		prev = x
	}
	return best
}

func abs(x int) int {
	if x < 0 {
		return -x
	}
	return x
}

// A note waiting on a fade still starts when the old note dies first, as a
// release tail can partway through the fade.
func TestPendingNoteSurvivesTheOldNoteDying(t *testing.T) {
	var v Voice
	v.trigger(pulse, 40, 1, 0.5, 1)
	v.gate = false
	probe := v
	probe.units = slices.Clone(v.units)
	left := 0
	for ; probe.active; left++ {
		var l, r float64
		probe.run(&l, &r, &sends{})
	}
	run := func(n int) {
		for range n {
			if v.active {
				var l, r float64
				v.run(&l, &r, &sends{})
			}
		}
	}
	run(left - 5)
	v.retrigger(trackRow{45, 0.6, 16, drone}, 16, 2)
	run(2 * fadeFrames)
	if !v.active || !samePatch(v.patch, drone) || v.gain != 0.6 {
		t.Errorf("the pending drone did not start: active %v, gain %v", v.active, v.gain)
	}
}

// A switch whose fade straddles a row step keeps fading: the row's new note
// joins the fade, where a plain trigger would step the voice's gain.
func TestSwitchAcrossARowKeepsFading(t *testing.T) {
	dungeon, _ := bareMood("dungeon", 7, 2, 0)
	rust, _ := bareMood("rust", 7, 2, 0)
	s := NewSynth(dungeon)
	edge := rows * s.samplesPerRow // the next pattern's first row, with its drone
	lead := (edge - 100) / nowBlock * nowBlock
	render(s, lead)
	s.SetParameters(rust, AtOnce)
	var was [nTracks]float64
	for i := range s.voices {
		was[i] = s.voices[i].gain
	}
	for range 2*(edge-lead) + 4*fadeFrames {
		render(s, 1)
		for i := range s.voices {
			v := &s.voices[i]
			if d := v.gain - was[i]; v.active && math.Abs(d) > 1.0/fadeFrames {
				t.Fatalf("track %d's gain stepped by %v in one frame", i, d)
			}
			was[i] = v.gain
		}
	}
}

// A voice carries its state into a new note only when the patch is the one
// it is sounding; a different patch starts from rest (#54).
func TestTriggerIsLegatoOnlyOnTheSamePatch(t *testing.T) {
	for _, c := range []struct {
		name   string
		next   Patch
		legato bool
	}{{"same patch", drone, true}, {"another patch of the same length", veil, false}} {
		var v Voice
		v.trigger(drone, 45, 16, 0.5, 1)
		for range SampleRate / 2 {
			var l, r float64
			v.run(&l, &r, &sends{})
		}
		v.trigger(c.next, 45, 16, 0.5, 1)
		if carried := v.units[0].env > 0 || v.units[1].phase > 0; carried != c.legato {
			t.Errorf("%s: carried state = %v, want %v", c.name, carried, c.legato)
		}
	}
}

// A SetParameters mood change at a pattern boundary moves a sounding voice
// to its new patch through a fade, not by cutting the old patch off.
func TestNewPatchAtAPatternFadesIn(t *testing.T) {
	dungeon, _ := DeriveMood("dungeon", 7, 2, 0)
	rust, _ := DeriveMood("rust", 7, 2, 0)
	s := NewSynth(dungeon)
	render(s, rows*s.samplesPerRow-100)
	s.SetParameters(rust, AtNextPattern)
	render(s, 101) // just past the next pattern's first row
	v := &s.voices[0]
	if s.row != 1 || !samePatch(v.pend.patch, rust.Palette.Drone) || !samePatch(v.patch, dungeon.Palette.Drone) {
		t.Errorf("at row %d the drone sounds the new patch %v with %v pending; want the old one fading out first",
			s.row, samePatch(v.patch, rust.Palette.Drone), v.pend.note != 0)
	}
}

// A new patch over a voice that has decayed to nothing starts at once,
// without waiting out a fade there is nothing left to hear.
func TestRetriggerOverASilentTailStartsAtOnce(t *testing.T) {
	var v Voice
	v.trigger(pulse, 40, 1, 0.5, 1)
	v.gate = false
	for v.level() >= 1e-3 {
		var l, r float64
		v.run(&l, &r, &sends{})
	}
	if !v.active {
		t.Fatal("the tail ended before it went quiet; the test needs a voice still active")
	}
	v.retrigger(trackRow{45, 0.6, 16, drone}, 16, 2)
	if !samePatch(v.patch, drone) || v.pend.note != 0 {
		t.Error("a new patch over a silent tail waited for a fade")
	}
}

// A change staged for the boundary does not land after a newer
// SetParametersNow and undo it: a game that eases tension down at the
// boundary and jumps it up at once would otherwise hear the jump revert.
func TestSetParametersNowDropsAStagedChange(t *testing.T) {
	calm, _ := DeriveMood("dungeon", 7, 2, 0)
	eased, _ := DeriveMood("dungeon", 7, 2, 0.2)
	tense, _ := DeriveMood("dungeon", 7, 2, 1)
	s := NewSynth(calm)
	render(s, 5*s.samplesPerRow)
	s.SetParameters(eased, AtNextPattern)
	s.SetParameters(tense, AtOnce)
	render(s, rows*s.samplesPerRow+nowBlock) // past the next boundary
	if s.params.BPM != tense.sanitized().BPM || s.params.Grit != tense.sanitized().Grit {
		t.Errorf("after the boundary: bpm %v grit %v, want the newer call's %v %v",
			s.params.BPM, s.params.Grit, tense.BPM, tense.Grit)
	}
}

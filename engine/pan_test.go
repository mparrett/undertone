package engine

import (
	"math"
	"slices"
	"testing"
)

// panTake is one dry hit at pan under law, alone, so each channel is the
// voice times its law's gain for that channel and nothing else.
func panTake(pan float64, law, def PanLaw) Take {
	return Take{
		Params:  silentParams,
		PanLaw:  def,
		Shots:   []Shot{{Name: "hit", Note: 40, HasNote: true, Gain: 0.3, Pan: pan, PanLaw: law, Seed: 7, Dry: 1, DryVerb: 1}},
		Seconds: 0.4,
	}
}

func energy(pcm []int16) (l, r float64) {
	for i := 0; i+1 < len(pcm); i += 2 {
		l += float64(pcm[i]) * float64(pcm[i])
		r += float64(pcm[i+1]) * float64(pcm[i+1])
	}
	return l, r
}

// Every law gives the same power at every pan, and equal power gives it
// at the power linear has at centre.
func TestPanLawGains(t *testing.T) {
	for p := 0.0; p <= 1; p += 0.05 {
		l, r := PanEqualPower.gains(p)
		if got := l*l + r*r; math.Abs(got-0.5) > 1e-12 {
			t.Errorf("equal power at pan %.2f: power %v, want 0.5", p, got)
		}
		if l, r := PanLinear.gains(p); l != 1-p || r != p {
			t.Errorf("linear at pan %.2f: %v/%v, want %v/%v", p, l, r, 1-p, p)
		}
	}
	if l, r := PanEqualPower.gains(0.5); l != 0.5 || r != 0.5 {
		t.Errorf("equal power at centre: %v/%v, want exactly 0.5/0.5 as linear", l, r)
	}
}

// A synth renders as it always did unless a law is asked for: no call,
// PanDefault and PanLinear are one render, and one hash.
func TestLinearIsTheDefault(t *testing.T) {
	want := panTake(0.2, PanDefault, PanDefault)
	for _, tk := range []Take{panTake(0.2, PanLinear, PanDefault), panTake(0.2, PanDefault, PanLinear), panTake(0.2, PanDefault, numPanLaws+3)} {
		if !slices.Equal(tk.Render(), want.Render()) {
			t.Errorf("shot law %v, default %v renders unlike no law at all", tk.Shots[0].PanLaw, tk.PanLaw)
		}
	}
	if panTake(0.2, PanDefault, PanLinear).Hash() != want.Hash() {
		t.Error("a take set to linear hashes unlike one that sets nothing")
	}
	if panTake(0.2, PanDefault, PanEqualPower).Hash() == want.Hash() {
		t.Error("a take set to equal power hashes as a linear one")
	}
	var s Synth
	if s.DefaultPanLaw() != PanLinear {
		t.Errorf("a new synth's law is %v, want linear", s.DefaultPanLaw())
	}
}

// A centred shot sounds the same under either law, sample for sample.
func TestCentreIsTheSameUnderEitherLaw(t *testing.T) {
	if !slices.Equal(panTake(0.5, PanEqualPower, PanDefault).Render(), panTake(0.5, PanLinear, PanDefault).Render()) {
		t.Error("a centred shot renders differently under equal power")
	}
}

// Under equal power a shot carries the same power wherever it is panned;
// under linear an edge carries twice centre's (3 dB).
func TestEqualPowerHoldsLoudnessAcrossPan(t *testing.T) {
	cl, cr := energy(panTake(0.5, PanEqualPower, PanDefault).Render())
	centre := cl + cr
	for _, p := range []float64{0, 0.15, 0.3, 0.7, 1} {
		l, r := energy(panTake(p, PanEqualPower, PanDefault).Render())
		if db := 10 * math.Log10((l+r)/centre); math.Abs(db) > 0.05 {
			t.Errorf("equal power at pan %v: %.3f dB from centre, want 0", p, db)
		}
	}
	l, r := energy(panTake(0, PanLinear, PanDefault).Render())
	if db := 10 * math.Log10((l+r)/centre); math.Abs(db-3.01) > 0.05 {
		t.Errorf("linear at the edge: %.3f dB over centre, want 3.01", db)
	}
}

// A shot's own law beats the synth's default, and a shot that names none
// takes the default.
func TestShotLawBeatsTheDefault(t *testing.T) {
	linear := panTake(0.1, PanLinear, PanDefault).Render()
	equal := panTake(0.1, PanEqualPower, PanDefault).Render()
	if slices.Equal(linear, equal) {
		t.Fatal("the two laws render alike at pan 0.1: the test can tell nothing apart")
	}
	if !slices.Equal(panTake(0.1, PanLinear, PanEqualPower).Render(), linear) {
		t.Error("a shot naming linear on an equal-power synth did not play linear")
	}
	if !slices.Equal(panTake(0.1, PanDefault, PanEqualPower).Render(), equal) {
		t.Error("a shot naming no law on an equal-power synth did not play equal power")
	}
}

// A shot waiting on its delay keeps the law it was triggered under.
func TestDelayedShotKeepsItsLaw(t *testing.T) {
	render := func(change bool) []int16 {
		s := NewSynth(silentParams)
		s.SetDefaultPanLaw(PanEqualPower)
		s.TriggerShot(Shot{Name: "hit", Note: 40, HasNote: true, Gain: 0.3, Pan: 0.1, DelayMS: 50, Seed: 7, Dry: 1, DryVerb: 1})
		if change {
			s.SetDefaultPanLaw(PanLinear)
		}
		b := make([]byte, 4*SampleRate/2)
		_, _ = s.Read(b)
		out := make([]int16, len(b)/2)
		for i := range out {
			out[i] = int16(uint16(b[2*i]) | uint16(b[2*i+1])<<8)
		}
		return out
	}
	if !slices.Equal(render(true), render(false)) {
		t.Error("changing the default moved a shot already triggered")
	}
}

func TestParsePanLaw(t *testing.T) {
	for _, law := range []PanLaw{PanDefault, PanLinear, PanEqualPower} {
		if got, ok := ParsePanLaw(law.String()); !ok || got != law {
			t.Errorf("%v read back as %v, %v", law, got, ok)
		}
	}
	if _, ok := ParsePanLaw("equal"); ok {
		t.Error(`"equal" read as a law`)
	}
}

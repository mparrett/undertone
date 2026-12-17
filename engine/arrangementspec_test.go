package engine

import (
	"bytes"
	"reflect"
	"strings"
	"sync"
	"testing"
)

// Every built-in arrangement reads back as a spec that builds the same
// table: the spec can say everything the shipped ones do.
func TestArrangementSpecRoundTrip(t *testing.T) {
	for _, name := range ArrangementNames() {
		if _, ok := builtinArrangements[name]; !ok {
			continue
		}
		s, ok := ArrangementSpecByName(name)
		if !ok {
			t.Fatalf("%s: no spec", name)
		}
		s.Name = name + "-copy" // built-in names are refused
		got, err := s.build()
		if err != nil {
			t.Fatalf("%s: %v\n%s", name, err, s.EDN())
		}
		if !reflect.DeepEqual(*got, *builtinArrangements[name]) {
			t.Errorf("%s: the spec builds a different table\n%s", name, s.EDN())
		}
	}
}

// A registered copy of flooded-ruins plays it sample for sample: the name
// keys nothing the synth draws.
func TestRegisteredArrangementPlaysLikeBuiltin(t *testing.T) {
	s, _ := ArrangementSpecByName("flooded-ruins")
	s.Name = "test-flooded-copy"
	if err := RegisterArrangement(s); err != nil {
		t.Fatal(err)
	}
	play := func(name string) []byte {
		p, _ := DeriveMood("dungeon", 3, 4, 0.6)
		p.Arrangement = name
		sy := NewSynth(p)
		return render(sy, sy.samplesPerRow*rows*6)
	}
	a, b := play("flooded-ruins"), play("test-flooded-copy")
	if !bytes.Equal(a, b) {
		t.Fatal("the registered copy plays differently from flooded-ruins")
	}
	if bytes.Equal(a, play("")) {
		t.Fatal("flooded-ruins plays the built-in six: the test hears nothing")
	}
	if got, ok := ArrangementLayers("test-flooded-copy"); !ok || len(got) != 4 {
		t.Errorf("ArrangementLayers: %v, %v; want flooded-ruins' four", got, ok)
	}
}

func TestArrangementSpecRefused(t *testing.T) {
	step := StepSpec{Row: 0, Gate: 16, Gain: 1, Pitch: PitchSpec{From: "root", Semis: -12}}
	drone := func(st StepSpec) *LayerSpec { return &LayerSpec{Steps: []StepSpec{st}} }
	with := func(f func(*StepSpec)) *LayerSpec { st := step; f(&st); return drone(st) }
	strike := StepSpec{Row: 0, Gate: 16, Pitch: PitchSpec{From: "strike", Tones: 3}}
	for _, c := range []struct {
		s    ArrangementSpec
		want string
	}{
		{ArrangementSpec{Drone: drone(step)}, "needs a name"},
		{ArrangementSpec{Name: "flooded-ruins", Drone: drone(step)}, "built-in"},
		{ArrangementSpec{Name: "none", Drone: drone(step)}, `"none"`},
		{ArrangementSpec{Name: "x", Drone: with(func(s *StepSpec) { s.Chance = 0.5 })}, "not Drawn"},
		{ArrangementSpec{Name: "x"}, "at least one"},
		{ArrangementSpec{Name: "x", Drone: &LayerSpec{}}, "1 to 32 steps"},
		{ArrangementSpec{Name: "x", Drone: with(func(s *StepSpec) { s.Row = 16 })}, ":row 16"},
		{ArrangementSpec{Name: "x", Drone: with(func(s *StepSpec) { s.Gate = 0 })}, ":gate 0"},
		{ArrangementSpec{Name: "x", Drone: with(func(s *StepSpec) { s.Gain = 0 })}, ":gain 0"},
		{ArrangementSpec{Name: "x", Drone: with(func(s *StepSpec) { s.Drawn, s.Chance = true, 1.5 })}, ":chance 1.5"},
		{ArrangementSpec{Name: "x", Drone: with(func(s *StepSpec) { s.Drawn, s.ChanceKnob = true, "danger" })}, "not a knob"},
		{ArrangementSpec{Name: "x", Drone: with(func(s *StepSpec) { s.Pitch.From = "moon" })}, "want a pitch"},
		{ArrangementSpec{Name: "x", Drone: with(func(s *StepSpec) { s.Pitch = PitchSpec{From: "note", Note: 200} })}, ":note 200"},
		{ArrangementSpec{Name: "x", Drone: with(func(s *StepSpec) { s.Pitch.Semis = 60 })}, "60 semitones"},
		{ArrangementSpec{Name: "x", Drone: drone(strike)}, "only the pad strikes"},
		{ArrangementSpec{Name: "x", Drone: &LayerSpec{Level: "volume", Steps: []StepSpec{step}}}, ":level"},
		{ArrangementSpec{Name: "x", Drone: &LayerSpec{Patch: "bass", Steps: []StepSpec{step}}}, ":patch"},
		{ArrangementSpec{Name: "x", Pad: drone(step)}, "strike chord tones"},
		{ArrangementSpec{Name: "x", Pad: &LayerSpec{Patch: "drone", Steps: []StepSpec{strike}}}, "the pad takes no"},
		{ArrangementSpec{Name: "x", Pad: &LayerSpec{Steps: []StepSpec{strike, strike}}}, "rows of their own"},
		{ArrangementSpec{Name: "x", Pad: &LayerSpec{Steps: []StepSpec{strike, strike, strike}}}, "at most twice"},
		{ArrangementSpec{Name: "x", Pad: &LayerSpec{Steps: []StepSpec{{Row: 0, Gate: 8, Gain: 1, Pitch: PitchSpec{From: "strike", Tones: 3}}}}}, "no :gain"},
		{ArrangementSpec{Name: "x", Pad: &LayerSpec{Steps: []StepSpec{{Row: 0, Gate: 8, Pitch: PitchSpec{From: "strike", Tones: 4}}}}}, ":strike 4"},
	} {
		err := RegisterArrangement(c.s)
		if err == nil || !strings.Contains(err.Error(), c.want) {
			t.Errorf("%s: got %v, want an error with %q", c.s.EDN(), err, c.want)
		}
	}
}

// Registering while a synth draws: the audio thread reads the registry with
// no lock, so this is for -race.
func TestRegisterArrangementWhilePlaying(t *testing.T) {
	s, _ := ArrangementSpecByName("flooded-ruins")
	s.Name = "test-flooded-live"
	if err := RegisterArrangement(s); err != nil {
		t.Fatal(err)
	}
	p, _ := DeriveMood("dungeon", 3, 4, 0.6)
	p.Arrangement = s.Name
	sy := NewSynth(p)
	var wg sync.WaitGroup
	wg.Add(1)
	go func() {
		defer wg.Done()
		for i := range 50 {
			s.Pulse.Steps[0].Gain = 0.5 + float64(i%5)/10
			if err := RegisterArrangement(s); err != nil {
				t.Error(err)
				return
			}
		}
	}()
	render(sy, sy.samplesPerRow*rows*4)
	wg.Wait()
	// a spec read back is the registrant's no more: changing it changes
	// nothing registered
	got, _ := ArrangementSpecByName(s.Name)
	got.Pulse.Steps[0].Gain = 3
	again, _ := ArrangementSpecByName(s.Name)
	if again.Pulse.Steps[0].Gain == 3 {
		t.Error("ArrangementSpecByName handed out the registered spec itself")
	}
}

// A layer at the pulse's level falls silent with the pulse, as the built-in
// pulse does, though the level itself never falls below 0.35.
func TestArrangementPulseLevelSilences(t *testing.T) {
	s := ArrangementSpec{Name: "x", Drone: &LayerSpec{Level: "pulse-level",
		Steps: []StepSpec{{Row: 0, Gate: 4, Gain: 1, Pitch: PitchSpec{From: "root"}}}}}
	a, err := s.build()
	if err != nil {
		t.Fatal(err)
	}
	if p := (Params{PulseGain: 0}); a.ls[0].on.pass(&p) {
		t.Error("a drone at the pulse's level plays with the pulse silent")
	}
	if p := (Params{PulseGain: 0.5}); !a.ls[0].on.pass(&p) {
		t.Error("a drone at the pulse's level is silent with the pulse playing")
	}
}

// A step written with a chance of 0 draws and never plays; one written with
// none plays every time.
func TestArrangementChanceZeroNeverPlays(t *testing.T) {
	s := ArrangementSpec{Name: "x", Drone: &LayerSpec{
		Steps: []StepSpec{{Row: 4, Gate: 1, Gain: 1, Drawn: true, Pitch: PitchSpec{From: "root"}}}}}
	a, err := s.build()
	if err != nil {
		t.Fatal(err)
	}
	if st := a.ls[0].steps[0]; !st.draws || st.chance != (value{}) {
		t.Errorf("a chance of 0 builds draws=%v chance=%+v; want a draw that never passes", st.draws, st.chance)
	}
	if !strings.Contains(s.EDN(), ":chance 0") {
		t.Errorf("the EDN drops the chance of 0:\n%s", s.EDN())
	}
}

// A degree pitch plays the scale counted from the chord's root, as the
// lead's line does; several degrees draw one per pattern from among them.
func TestArrangementDegreePitch(t *testing.T) {
	deg := func(ds ...int) StepSpec {
		return StepSpec{Row: 0, Gate: 4, Gain: 1, Pitch: PitchSpec{From: "degree", Degrees: ds, Semis: -12}}
	}
	p, _ := DeriveMood("dungeon", 3, 4, 0.6)
	s := ArrangementSpec{Name: "x", Air: &LayerSpec{Every: 1, Steps: []StepSpec{deg(2), {Row: 8, Gate: 4, Gain: 1, Pitch: PitchSpec{From: "degree", Degrees: []int{0, 2, 4}}}}}}
	a, err := s.build()
	if err != nil {
		t.Fatal(err)
	}
	seen := map[int]bool{}
	for pat := range 24 {
		var out [nTracks][rows]trackRow
		var l lines
		r := rng{p.Seed | 1}
		chord := chordAt(p, pat%4)
		drawLayers(a, &p, &r, pat, chord, &out, &l)
		if got, want := out[4][0].note, chord+scaleTone(p.Scale, 2)-12; got != want {
			t.Fatalf("pattern %d: row 0 plays %d, want the chord's third an octave down, %d", pat, got, want)
		}
		off := out[4][8].note - chord
		ok := false
		for _, d := range []int{0, 2, 4} {
			if off == scaleTone(p.Scale, d) {
				ok, seen[d] = true, true
			}
		}
		if !ok {
			t.Fatalf("pattern %d: row 8 plays %d over the chord, none of degrees 0 2 4", pat, off)
		}
	}
	if len(seen) < 2 {
		t.Errorf("24 patterns drew only degrees %v of 0 2 4", seen)
	}
	edn := s.EDN()
	if !strings.Contains(edn, "{:degree 2 :octave -1}") || !strings.Contains(edn, "{:degree [0 2 4]}") {
		t.Errorf("EDN:\n%s", edn)
	}
	for _, c := range []struct {
		st   StepSpec
		want string
	}{
		{deg(), "1 to 8 degrees"},
		{deg(0, 1, 2, 3, 4, 5, 6, 7, 8), "1 to 8 degrees"},
		{deg(11), ":degree 11"},
		{StepSpec{Row: 0, Gate: 1, Gain: 1, Pitch: PitchSpec{From: "degree", Degrees: []int{0}, Semis: 36}}, ":octave 3"},
		{StepSpec{Row: 0, Gate: 1, Gain: 1, Pitch: PitchSpec{From: "degree", Degrees: []int{0}, Semis: 5}}, "whole octaves"},
	} {
		_, err := ArrangementSpec{Name: "x", Air: &LayerSpec{Steps: []StepSpec{c.st}}}.build()
		if err == nil || !strings.Contains(err.Error(), c.want) {
			t.Errorf("%+v: got %v, want %q", c.st.Pitch, err, c.want)
		}
	}
}

// Every degree pitch the bounds let through stays within maxSemis of the
// chord, in the five-tone scales as in the seven.
func TestArrangementDegreeBound(t *testing.T) {
	for _, sc := range [][]int{majorPentatonic, minorPentatonic, {0, 2, 4, 5, 7, 9, 11}} {
		for d := -maxDegree; d <= maxDegree; d++ {
			for o := -maxOctave; o <= maxOctave; o++ {
				if off := scaleTone(sc, d) + 12*o; off < -maxSemis || off > maxSemis {
					t.Errorf("scale %v degree %d octave %d: %d semitones from the chord", sc, d, o, off)
				}
			}
		}
	}
}

// A layer with keys beside :steps writes one key and its value a line, as
// Clojure lays out a map; a layer of steps alone stays on its slot's line.
func TestArrangementEDNLayout(t *testing.T) {
	s, _ := ArrangementSpecByName("flooded-ruins-murk")
	want := ` :fifth {:level :drone-gain
         :patch :drone
         :steps [{:row 0 :pitch {:root -10} :gate 16 :gain 0.45}]}
 :pad {:steps [{:row 0 :pitch {:strike 3} :gate 16 :chance :pad-density}]}`
	if !strings.Contains(s.EDN(), want) {
		t.Errorf("EDN:\n%s\nwant within it:\n%s", s.EDN(), want)
	}
}

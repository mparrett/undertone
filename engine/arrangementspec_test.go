package engine

import (
	"bytes"
	"math"
	"reflect"
	"slices"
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
		// a row's note of 0 is a row with none: a step of note 0 would play nothing
		{ArrangementSpec{Name: "x", Drone: with(func(s *StepSpec) { s.Pitch = PitchSpec{From: "note"} })}, ":note 0 is out of 1..127"},
		{ArrangementSpec{Name: "x", Drone: with(func(s *StepSpec) { s.Pitch.Semis = 60 })}, "60 semitones"},
		{ArrangementSpec{Name: "x", Drone: drone(strike)}, "only the pad strikes"},
		{ArrangementSpec{Name: "x", Drone: &LayerSpec{Level: "volume", Steps: []StepSpec{step}}}, ":level"},
		{ArrangementSpec{Name: "x", Drone: &LayerSpec{Patch: "bass", Steps: []StepSpec{step}}}, ":sound"},
		{ArrangementSpec{Name: "x", Pad: drone(step)}, "strike chord tones"},
		{ArrangementSpec{Name: "boss/phase2", Drone: drone(step)}, "use letters, digits"},
		{ArrangementSpec{Name: "x", Knobs: map[string]KnobSpec{"a/b": {Hi: 1}}, Drone: drone(step)}, "knob name \"a/b\""},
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
	want := ` :slot/fifth {:level :knob/drone-gain
              :sound :sound/drone
              :steps [{:row 0 :pitch {:root -10} :gate 16 :gain 0.45}]}
 :slot/pad {:steps [{:row 0 :pitch {:strike 3} :gate 16 :chance :knob/pad-density}]}`
	if !strings.Contains(s.EDN(), want) {
		t.Errorf("EDN:\n%s\nwant within it:\n%s", s.EDN(), want)
	}
}

// An arrangement's own knob follows level and tension on its curve, clamped,
// wherever a layer names it: a level, a chance, a guard.
func TestArrangementKnobCurve(t *testing.T) {
	s := ArrangementSpec{Name: "x",
		Knobs: map[string]KnobSpec{"swell": {Base: 0.2, Level: 0.1, Tension: 0.6, Hi: 1}},
		Drone: &LayerSpec{Level: "swell", Steps: []StepSpec{
			{Row: 0, Gate: 4, Gain: 1, Drawn: true, ChanceKnob: "swell", When: "swell", Above: 0.5, Pitch: PitchSpec{From: "root"}}}}}
	a, err := s.build()
	if err != nil {
		t.Fatal(err)
	}
	ly, st := a.ls[0], a.ls[0].steps[0]
	for _, c := range []struct{ level, tension, want float64 }{
		{0, 0, 0.2}, {0, 1, 0.8}, {3, 0.5, 0.8}, {9, 1, 1}, // the last clamps
	} {
		p := Params{Level: c.level, Tension: c.tension}
		if g := ly.gain.at(&p); g < c.want-1e-12 || g > c.want+1e-12 {
			t.Errorf("level %g tension %g: gain %g, want %g", c.level, c.tension, g, c.want)
		}
		if ch := st.chance.at(&p); ch != ly.gain.at(&p) {
			t.Errorf("level %g tension %g: the chance reads %g, the level %g", c.level, c.tension, ch, ly.gain.at(&p))
		}
		if pass := st.on.pass(&p); pass != (c.want > 0.5) {
			t.Errorf("level %g tension %g: :when {:swell 0.5} passes %v", c.level, c.tension, pass)
		}
	}
	if !ly.on.pass(&Params{}) {
		t.Error("a layer at 0.2 is silenced")
	}
	if !strings.Contains(s.EDN(), ":knobs {:knob/swell {:base 0.2 :level 0.1 :tension 0.6}}") {
		t.Errorf("EDN:\n%s", s.EDN())
	}
}

// A derive carries the level and tension it read, and a knob on them changes
// what plays where the mood's own curves for that layer would not.
func TestArrangementKnobFollowsTension(t *testing.T) {
	if err := RegisterArrangement(ArrangementSpec{Name: "test-knob-swell",
		Knobs: map[string]KnobSpec{"swell": {Tension: 1, Hi: 1}},
		Drone: &LayerSpec{Level: "swell", Steps: []StepSpec{{Row: 0, Gate: 16, Gain: 1, Pitch: PitchSpec{From: "root", Semis: -12}}}}}); err != nil {
		t.Fatal(err)
	}
	play := func(arr string, tension float64) []byte {
		p, _ := DeriveMood("dungeon", 3, 2, tension)
		if p.Level != 2 || p.Tension != tension {
			t.Fatalf("the derive carries level %g tension %g; want 2 and %g", p.Level, p.Tension, tension)
		}
		p.Arrangement = arr
		sy := NewSynth(p)
		return render(sy, sy.samplesPerRow*rows*2)
	}
	calm, tense := play("test-knob-swell", 0), play("test-knob-swell", 0.8)
	if bytes.Equal(calm, tense) {
		t.Fatal("the drone on a tension knob plays the same at tension 0 and 0.8")
	}
	// at tension 0 the knob is 0, so the drone falls silent: the mix is the
	// built-in six with the drone muted
	p, _ := DeriveMood("dungeon", 3, 2, 0)
	p.Mute = 1 << trackLayer[0]
	sy := NewSynth(p)
	if muted := render(sy, sy.samplesPerRow*rows*2); !bytes.Equal(calm, muted) {
		t.Error("a drone at a knob of 0 still sounds")
	}
}

// A level below 0 reaches a knob as it reaches the mood's lines.
func TestArrangementKnobNegativeLevel(t *testing.T) {
	p := DeriveOverworld(1, -3, 0).sanitized()
	if p.Level != -3 {
		t.Fatalf("a derive at elevation -3 plays level %g", p.Level)
	}
	c := curve{base: 0.5, level: -0.1, hi: 1}
	if got := c.of(&p); got < 0.8-1e-12 || got > 0.8+1e-12 {
		t.Errorf("knob {:base 0.5 :level -0.1} at level -3: %g, want 0.8", got)
	}
}

func TestArrangementKnobRefused(t *testing.T) {
	layer := &LayerSpec{Level: "swell", Steps: []StepSpec{{Row: 0, Gate: 4, Gain: 1, Pitch: PitchSpec{From: "root"}}}}
	many := map[string]KnobSpec{}
	for i := range maxKnobs + 1 {
		many[string(rune('a'+i))] = KnobSpec{Hi: 1}
	}
	for _, c := range []struct {
		knobs map[string]KnobSpec
		want  string
	}{
		{map[string]KnobSpec{"drone-gain": {Hi: 1}}, "is the engine's"},
		{map[string]KnobSpec{"swell": {Hi: 0}}, ":lo < :hi"},
		{map[string]KnobSpec{"swell": {Lo: -1, Hi: 1}}, ":lo < :hi"},
		{map[string]KnobSpec{"swell": {Hi: 5}}, ":lo < :hi"},
		{map[string]KnobSpec{"swell": {Tension: 9, Hi: 1}}, ":tension 9 is out of"},
		{map[string]KnobSpec{"swell": {Level: math.NaN(), Hi: 1}}, ":level NaN is out of"},
		{map[string]KnobSpec{"other": {Hi: 1}}, `:knob/swell is not a knob (:knob/accent-chance :knob/air-gain :knob/drone-gain :knob/fifth-gain :knob/lead-density :knob/other :knob/pad-density :knob/pulse-gain :knob/pulse-level)`},
		{many, "8 knobs at most"},
	} {
		_, err := ArrangementSpec{Name: "x", Knobs: c.knobs, Drone: layer}.build()
		if err == nil || !strings.Contains(err.Error(), c.want) {
			t.Errorf("%v: got %v, want %q", c.knobs, err, c.want)
		}
	}
}

// A mood's layers play from the mood alone, as the same spec does picked
// beside it; a derive every turn keeps the one table; a host's pick plays
// over them; a mood without layers has none.
func TestMoodLayers(t *testing.T) {
	layers := ArrangementSpec{
		Knobs: map[string]KnobSpec{"box": {Base: 0.5, Tension: 0.4, Hi: 1}},
		Air: &LayerSpec{Level: "box", Every: 1, Steps: []StepSpec{
			{Row: 0, Gate: 2, Gain: 1, Pitch: PitchSpec{From: "degree", Semis: 12, Degrees: []int{0}}},
			{Row: 4, Gate: 2, Gain: 0.9, Pitch: PitchSpec{From: "degree", Semis: 12, Degrees: []int{4}}}}}}
	mood, _ := MoodByName("dungeon")
	mood.Layers = &layers
	p, err := mood.Derive(3, 2, 0.5)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(p.MoodArrangement, moodLayersPrefix) || p.Arrangement != "" {
		t.Fatalf("the derive hands on %q (host %q)", p.MoodArrangement, p.Arrangement)
	}
	first := arrangementFor(p.MoodArrangement)
	again, _ := mood.Derive(3, 2, 0.9)
	if again.MoodArrangement != p.MoodArrangement || arrangementFor(again.MoodArrangement) != first {
		t.Error("a second derive registered the layers again: the synth would play a new table, its memory lost")
	}
	if slices.Contains(ArrangementNames(), p.MoodArrangement) {
		t.Error("a mood's layers are listed among the arrangements to pick")
	}
	beside := layers
	beside.Name = "test-mood-layers-beside"
	if err := RegisterArrangement(beside); err != nil {
		t.Fatal(err)
	}
	play := func(p Params) []byte {
		sy := NewSynth(p)
		return render(sy, sy.samplesPerRow*rows*4)
	}
	plain, _ := DeriveMood("dungeon", 3, 2, 0.5)
	picked := plain
	picked.Arrangement = beside.Name
	fromMood := play(p)
	if !bytes.Equal(fromMood, play(picked)) {
		t.Error("the mood's layers play differently from the same spec picked beside the mood")
	}
	if bytes.Equal(fromMood, play(plain)) {
		t.Fatal("the mood's layers play the built-ins: the test hears nothing")
	}
	over := p
	over.Arrangement = "flooded-ruins"
	withHost := plain
	withHost.Arrangement = "flooded-ruins"
	if !bytes.Equal(play(over), play(withHost)) {
		t.Error("a host's arrangement does not play over the mood's layers")
	}
	if plain.MoodArrangement != "" {
		t.Errorf("a mood without layers hands on %q", plain.MoodArrangement)
	}
	if err := RegisterArrangement(ArrangementSpec{Name: moodLayersPrefix + "x", Air: layers.Air}); err == nil {
		t.Error("a host registered a name kept for moods' layers")
	}
	bad := mood
	bad.Layers = &ArrangementSpec{}
	if _, err := bad.Derive(3, 2, 0); err == nil || !strings.Contains(err.Error(), ":layers") {
		t.Errorf("a mood whose layers replace nothing: %v", err)
	}
}

// Derives racing on the same layers store one table; an editor's stream of
// new layers keeps only the newest maxMoodLayers registered.
func TestMoodLayersRegistry(t *testing.T) {
	layers := func(row int) ArrangementSpec {
		return ArrangementSpec{Air: &LayerSpec{Steps: []StepSpec{{Row: row % rows, Gate: 1, Gain: 1 + float64(row)/100, Pitch: PitchSpec{From: "root"}}}}}
	}
	var wg sync.WaitGroup
	tables := make([]*arrangement, 16)
	for i := range tables {
		wg.Add(1)
		go func() {
			defer wg.Done()
			n, err := registerMoodLayers(layers(1))
			if err != nil {
				t.Error(err)
			}
			tables[i] = arrangementFor(n)
		}()
	}
	wg.Wait()
	for _, a := range tables {
		if a != tables[0] {
			t.Fatal("racing derives stored different tables for the same layers")
		}
	}
	first, _ := registerMoodLayers(layers(2))
	for i := range maxMoodLayers {
		if _, err := registerMoodLayers(layers(3 + i)); err != nil {
			t.Fatal(err)
		}
	}
	if _, ok := registeredArrangement(first); ok {
		t.Error("the oldest mood layers stay registered past the cap")
	}
	n := 0
	for k := range *arrReg.Load() {
		if strings.HasPrefix(k, moodLayersPrefix) {
			n++
		}
	}
	if n > maxMoodLayers {
		t.Errorf("%d mood layers registered, want %d at most", n, maxMoodLayers)
	}
}

// A mood's layers are registered under a hash of their EDN, which leaves out
// a :gain of 1 and so writes a Go spec's invalid 0 the same: the second must
// be refused, not find the first registered.
func TestMoodLayersValidatedOnAHit(t *testing.T) {
	gain := func(g float64) ArrangementSpec {
		return ArrangementSpec{Air: &LayerSpec{Steps: []StepSpec{{Row: 5, Gate: 3, Gain: g, Pitch: PitchSpec{From: "root"}}}}}
	}
	if gain(1).EDN() != gain(0).EDN() {
		t.Skip("the EDN tells a gain of 0 from 1 now; the hit this guards cannot happen")
	}
	if _, err := registerMoodLayers(gain(1)); err != nil {
		t.Fatal(err)
	}
	if _, err := registerMoodLayers(gain(0)); err == nil || !strings.Contains(err.Error(), ":gain 0") {
		t.Errorf("a :gain 0 after a :gain 1 of the same layers: %v, want refused", err)
	}
}

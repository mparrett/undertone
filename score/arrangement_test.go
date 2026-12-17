package score

import (
	"reflect"
	"strings"
	"testing"

	"github.com/mparrett/undertone/engine"
)

// Every built-in arrangement's EDN reads back as its spec.
func TestArrangementReadsItsEDN(t *testing.T) {
	for _, n := range []string{"flooded-ruins", "flooded-ruins-murk"} {
		want, ok := engine.ArrangementSpecByName(n)
		if !ok {
			t.Fatalf("%s: no spec", n)
		}
		v, err := Read(want.EDN())
		if err != nil {
			t.Fatalf("%s: %v\n%s", n, err, want.EDN())
		}
		got, err := Arrangement(v)
		if err != nil {
			t.Fatalf("%s: %v\n%s", n, err, want.EDN())
		}
		if !reflect.DeepEqual(got, want) {
			t.Errorf("%s: read back differently\n%s\n%+v", n, want.EDN(), got)
		}
	}
}

// The doc comment's example reads, registers and plays.
func TestArrangementExample(t *testing.T) {
	v, err := Read(`{:name :test-tidepool
	 :drone {:steps [{:row 0 :pitch {:root -12} :gate 7 :gain 0.7}
	                 {:row 8 :pitch {:root -12} :gate 7 :gain 0.6}]}
	 :fifth {:level :drone-gain :patch :drone :steps [{:row 0 :pitch {:chord :fifth-offset} :gate 16}]}
	 :pad   {:steps [{:row 0 :pitch {:strike 3} :gate 16 :chance :pad-density}]}
	 :pulse {:steps [{:row 0 :pitch {:chord -24} :gate 1}
	                 {:row 13 :pitch {:chord -12} :gate 1 :gain 0.5
	                  :chance :accent-chance :when {:pulse-gain 0.7}}]}}`)
	if err != nil {
		t.Fatal(err)
	}
	s, err := Arrangement(v)
	if err != nil {
		t.Fatal(err)
	}
	if s.Drone.Steps[0].Gain != 0.7 || s.Pulse.Steps[0].Gain != 1 || s.Pad.Steps[0].Gain != 0 {
		t.Errorf("gains: drone %g, pulse %g (want 1, unwritten), pad %g (want 0)", s.Drone.Steps[0].Gain, s.Pulse.Steps[0].Gain, s.Pad.Steps[0].Gain)
	}
	if err := engine.RegisterArrangement(s); err != nil {
		t.Fatal(err)
	}
	var p engine.Params
	if err := Settings(&p, Pairs{{"arrangement", Keyword("test-tidepool")}}); err != nil || p.Arrangement != "test-tidepool" {
		t.Errorf("the arrangement setting refuses a registered name: %v (%q)", err, p.Arrangement)
	}
}

func TestArrangementRefused(t *testing.T) {
	for _, c := range []struct{ src, want string }{
		{`[1 2]`, "want a map"},
		{`{:drone {:steps []}}`, ":name"},
		{`{:name :x :lead {:steps []}}`, "can't replace :slot/lead"},
		{`{:name :x :bass {}}`, "unknown key :bass"},
		{`{:name :x :drone {:steps [{:row 0 :gate 4}]}}`, "want a :pitch"},
		{`{:name :x :drone {:steps [{:row 0 :gate 4 :pitch {:chord 0 :root 0}}]}}`, "both"},
		{`{:name :x :drone {:steps [{:row 0 :gate 4 :pitch {:root :up}}]}}`, "whole number"},
		{`{:name :x :drone {:steps [{:row 0 :gate 4 :pitch {:root 0 :plus :fifth-offset}}]}}`, ":plus goes with :chord"},
		{`{:name :x :drone {:steps [{:row 0 :gate 4 :pitch {:root 0} :when {:a 1 :b 2}}]}}`, ":when wants one knob"},
		{`{:name :x :drone {:steps [{:row 0 :gate 4 :pitch {:root 0} :swing 1}]}}`, "unknown key :swing"},
		{`{:name :x :drone {:repeat 2 :steps []}}`, "unknown key :repeat"},
	} {
		v, err := Read(c.src)
		if err != nil {
			t.Fatalf("%s: %v", c.src, err)
		}
		if _, err := Arrangement(v); err == nil || !strings.Contains(err.Error(), c.want) {
			t.Errorf("%s: got %v, want an error with %q", c.src, err, c.want)
		}
	}
}

// :chance 0 is written, so the step draws: it never plays.
func TestArrangementChanceZero(t *testing.T) {
	v, _ := Read(`{:name :x :drone {:steps [{:row 0 :gate 1 :pitch {:root 0} :chance 0}]}}`)
	s, err := Arrangement(v)
	if err != nil {
		t.Fatal(err)
	}
	if st := s.Drone.Steps[0]; !st.Drawn || st.Chance != 0 {
		t.Errorf("got Drawn=%v Chance=%g; want a drawn step at 0", st.Drawn, st.Chance)
	}
}

func TestArrangementDegreeReads(t *testing.T) {
	src := `{:name :x :air {:steps [{:row 0 :gate 4 :pitch {:degree [0 2 4] :octave -1}}
	                            {:row 8 :gate 4 :pitch {:degree 5}}]}}`
	v, _ := Read(src)
	s, err := Arrangement(v)
	if err != nil {
		t.Fatal(err)
	}
	p0, p1 := s.Air.Steps[0].Pitch, s.Air.Steps[1].Pitch
	if p0.From != "degree" || !reflect.DeepEqual(p0.Degrees, []int{0, 2, 4}) || p0.Semis != -12 || !reflect.DeepEqual(p1.Degrees, []int{5}) {
		t.Fatalf("read %+v and %+v", p0, p1)
	}
	back, err := Read(s.EDN())
	if err != nil {
		t.Fatal(err)
	}
	if again, err := Arrangement(back); err != nil || !reflect.DeepEqual(again, s) {
		t.Errorf("EDN round trip: %v\n%s", err, s.EDN())
	}
	for _, c := range []struct{ src, want string }{
		{`{:name :x :air {:steps [{:row 0 :gate 1 :pitch {:degree [0 :up]}}]}}`, "whole number"},
		{`{:name :x :air {:steps [{:row 0 :gate 1 :pitch {:root 0 :octave 1}}]}}`, ":octave goes with :degree"},
	} {
		v, _ := Read(c.src)
		if _, err := Arrangement(v); err == nil || !strings.Contains(err.Error(), c.want) {
			t.Errorf("%s: got %v, want %q", c.src, err, c.want)
		}
	}
}

// An arrangement's knobs read with their defaults (terms 0, clamp 0..1),
// write back, and read again as the same spec; a derive's map carries the
// level and tension they follow.
func TestArrangementKnobsRead(t *testing.T) {
	v, err := Read(`{:name :test-knobs
	 :knobs {:swell {:base 0.3 :tension 0.5}
	         :busy {:level 0.1 :lo 0.2 :hi 0.9}}
	 :air {:level :swell :steps [{:row 4 :pitch {:degree 0} :gate 2 :chance :busy}]}}`)
	if err != nil {
		t.Fatal(err)
	}
	s, err := Arrangement(v)
	if err != nil {
		t.Fatal(err)
	}
	want := map[string]engine.KnobSpec{"swell": {Base: 0.3, Tension: 0.5, Hi: 1}, "busy": {Level: 0.1, Lo: 0.2, Hi: 0.9}}
	if !reflect.DeepEqual(s.Knobs, want) {
		t.Errorf("knobs %+v, want %+v", s.Knobs, want)
	}
	back, err := Read(s.EDN())
	if err != nil {
		t.Fatal(err)
	}
	if again, err := Arrangement(back); err != nil || !reflect.DeepEqual(again, s) {
		t.Errorf("the EDN reads back as %+v, %v\n%s", again, err, s.EDN())
	}
	if err := engine.RegisterArrangement(s); err != nil {
		t.Fatal(err)
	}
	bad, _ := Read(`{:name :x :knobs {:swell {:pitch 1}}}`)
	if _, err := Arrangement(bad); err == nil || !strings.Contains(err.Error(), "unknown key :pitch") {
		t.Errorf("an unknown knob key: %v", err)
	}
	d, err := DeriveSpec("dungeon", 3, 2, 0.7)
	if err != nil {
		t.Fatal(err)
	}
	var p engine.Params
	if err := Settings(&p, d); err != nil {
		t.Fatal(err)
	}
	if p.Level != 2 || p.Tension != 0.7 {
		t.Errorf("a derive's settings carry level %g tension %g; want 2 and 0.7", p.Level, p.Tension)
	}
}

// A mood entry's :layers read, write back with the entry, and travel the
// settings path a game uses: derive-spec hands them on, a host's
// arrangement keeps playing over them, and the next mood's map clears them.
func TestMoodLayersSettings(t *testing.T) {
	base, _ := engine.MoodByName("dungeon")
	text := "{" + base.EDN()[:len(base.EDN())-1] + `
 :layers {:knobs {:box {:base 0.5 :tension 0.4}}
          :air {:level :box :steps [{:row 0 :pitch {:degree 0 :octave 1} :gate 2}]}}}}`
	v, err := Read(text)
	if err != nil {
		t.Fatal(err)
	}
	entry, _ := asMap(v)
	s, err := Mood(entry["dungeon"])
	if err != nil {
		t.Fatal(err)
	}
	if s.Layers == nil || s.Layers.Air == nil || s.Layers.Knobs["box"].Tension != 0.4 {
		t.Fatalf("layers read as %+v", s.Layers)
	}
	s.Name = "dungeon"
	back := MoodValue(s)
	again, err := Mood(back)
	if err != nil || !reflect.DeepEqual(again.Layers, s.Layers) {
		t.Errorf("the entry's EDN reads back with layers %+v, %v\n%s", again.Layers, err, s.EDN())
	}
	if _, err := Mood(mapWith(entry["dungeon"], "layers", map[string]any{"name": Keyword("x")})); err == nil {
		t.Error("a mood's layers took a :name")
	}

	var p engine.Params
	if err := Settings(&p, Pairs{{"arrangement", Keyword("flooded-ruins")}}); err != nil {
		t.Fatal(err)
	}
	withLayers, err := DeriveSpec(entry["dungeon"], 3, 2, 0)
	if err != nil {
		t.Fatal(err)
	}
	if err := Settings(&p, withLayers); err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(p.MoodArrangement, "mood-layers-") || p.Arrangement != "flooded-ruins" {
		t.Errorf("after the mood: mood %q, host %q", p.MoodArrangement, p.Arrangement)
	}
	plain, _ := DeriveSpec("dungeon", 3, 2, 0)
	if err := Settings(&p, plain); err != nil {
		t.Fatal(err)
	}
	if p.MoodArrangement != "" || p.Arrangement != "flooded-ruins" {
		t.Errorf("after a mood without layers: mood %q, host %q", p.MoodArrangement, p.Arrangement)
	}
	if err := Settings(&p, Pairs{{"mood-arrangement", Keyword("arrangement/mood-layers-nothing")}}); err == nil {
		t.Error("an unknown mood arrangement was taken")
	}
}

func mapWith(v any, k string, x any) map[string]any {
	m, _ := asMap(v)
	out := map[string]any{}
	for a, b := range m {
		out[a] = b
	}
	out[k] = x
	return out
}

// Names are namespaced: a slot, a knob and a sound read under their own
// namespace, the bare names read the same while they last, and a name from
// another namespace says which one was wanted.
func TestArrangementNamespaced(t *testing.T) {
	read := func(src string) (engine.ArrangementSpec, error) {
		v, err := Read(src)
		if err != nil {
			t.Fatalf("%s: %v", src, err)
		}
		return Arrangement(v)
	}
	ns, err := read(`{:name :x :knobs {:knob/swell {:base 0.3}}
	 :slot/fifth {:level :knob/swell :sound :sound/drone
	              :steps [{:row 0 :pitch {:chord :knob/fifth-offset} :gate 4
	                       :chance :knob/pad-density :when {:knob/pulse-gain 0.5}}]}}`)
	if err != nil {
		t.Fatal(err)
	}
	bare, err := read(`{:name :x :knobs {:swell {:base 0.3}}
	 :fifth {:level :swell :patch :drone
	         :steps [{:row 0 :pitch {:chord :fifth-offset} :gate 4
	                  :chance :pad-density :when {:pulse-gain 0.5}}]}}`)
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(ns, bare) {
		t.Errorf("namespaced %+v\nbare %+v", ns, bare)
	}
	if ns.Fifth == nil || ns.Fifth.Patch != "drone" || ns.Fifth.Level != "swell" || ns.Knobs["swell"].Base != 0.3 {
		t.Errorf("read %+v", ns)
	}
	for _, c := range []struct{ src, want string }{
		{`{:name :x :slot/fifth {:level :sound/drone :steps []}}`, "want :knob/…, got :sound/drone, a sound"},
		{`{:name :x :slot/fifth {:sound :knob/drone-gain :steps []}}`, "want :sound/…, got :knob/drone-gain, a knob"},
		{`{:name :x :knob/fifth {:steps []}}`, "unknown key :knob/fifth"},
		{`{:name :x :slot/bass {:steps []}}`, "unknown key :slot/bass"},
		{`{:name :x :drone {:steps []} :slot/drone {:steps []}}`, ":slot/drone is written twice"},
		{`{:name :x :knobs {:swell {} :knob/swell {}}}`, ":knob/swell is written twice"},
		{`{:name :x :knobs {:slot/swell {}}}`, "want :knob/…, got :slot/swell, a slot"},
		{`{:name :x :slot/air {:sound :sound/drone :patch :air :steps []}}`, ":sound is written twice"},
	} {
		if _, err := read(c.src); err == nil || !strings.Contains(err.Error(), c.want) {
			t.Errorf("%s: got %v, want an error with %q", c.src, err, c.want)
		}
	}
}

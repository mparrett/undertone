package score

import (
	"math"
	"reflect"
	"strings"
	"testing"

	"github.com/mparrett/undertone/engine"
)

// A mood names its palette, leads and grooves by namespace, writes them so,
// and refuses a bare name or one from another namespace.
func TestMoodNamespaced(t *testing.T) {
	base, _ := engine.MoodByName("village")
	base.Palette = "dungeon"
	ns := base.EDN()
	for _, want := range []string{":palette   :palette/dungeon", ":leads     [:lead/", ":grooves   [:groove/amble"} {
		if !strings.Contains(ns, want) {
			t.Errorf("EDN lacks %q:\n%s", want, ns)
		}
	}
	read := func(src string) (engine.MoodSpec, error) {
		v, err := Read("{" + src + "}")
		if err != nil {
			t.Fatalf("%v\n%s", err, src)
		}
		m, _ := asMap(v)
		s, err := Mood(m[base.Name])
		s.Name = base.Name // the table's key, not the entry's
		return s, err
	}
	got, err := read(ns)
	if err != nil || !reflect.DeepEqual(got, base) {
		t.Errorf("namespaced reads back %+v, %v", got, err)
	}
	for _, c := range []struct{ from, to, want string }{
		{":palette/dungeon", ":dungeon", "want :palette/dungeon, got :dungeon"},
		{":leads     [:lead/", ":leads     [:", "want :lead/"},
		{":grooves   [:groove/amble", ":grooves   [:amble", "want :groove/amble, got :amble"},
		{":palette/dungeon", ":patch/dungeon", "want :palette/…, got :patch/dungeon, a patch"},
		{":leads     [:lead/", ":leads     [:patch/", "want :lead/…"},
		{":grooves   [:groove/amble", ":grooves   [:lead/amble", "want :groove/…, got :lead/amble, a lead"},
	} {
		if _, err := read(strings.Replace(ns, c.from, c.to, 1)); err == nil || !strings.Contains(err.Error(), c.want) {
			t.Errorf("%s: got %v, want an error with %q", c.to, err, c.want)
		}
	}
}

// A mood's knob lines are knob curves under :knobs. A :tension term of a
// line's own replaces the engine's rule for that knob; without one the rule
// holds, so a built-in mood derives as it did. The mood's own knobs sit
// there too, for its layers. The old line keys and :step are refused with
// what replaced them.
func TestMoodKnobs(t *testing.T) {
	base, _ := engine.MoodByName("village")
	read := func(edn string) (engine.MoodSpec, error) {
		v, err := Read(edn)
		if err != nil {
			t.Fatalf("%v\n%s", err, edn)
		}
		return Mood(v)
	}
	entry := strings.TrimPrefix(base.EDN(), ":village\n")
	with := func(from, to string) string {
		if !strings.Contains(entry, from) {
			t.Fatalf("the entry lacks %q:\n%s", from, entry)
		}
		return strings.Replace(entry, from, to, 1)
	}
	derive := func(s engine.MoodSpec, level int, tension float64) engine.Params {
		p, err := s.Derive(7, level, tension)
		if err != nil {
			t.Fatal(err)
		}
		return p
	}

	// without a tension term, a line keeps the engine's rule: pad density
	// thins by 60% at full tension
	s, err := read(entry)
	if err != nil {
		t.Fatal(err)
	}
	if got, want := derive(s, 2, 1).PadDensity, derive(base, 2, 1).PadDensity; got != want {
		t.Errorf("pad density %v, want the built-in rule's %v", got, want)
	}
	// with one, the line is a curve: 0.55 + 0.1×2 + 0.3×1, clamped to 0.9
	s, err = read(with(":knob/pad-density {:base 0.55 :level 0.0}", ":knob/pad-density {:base 0.55 :level 0.1 :tension 0.3 :hi 0.9}"))
	if err != nil {
		t.Fatal(err)
	}
	if got := derive(s, 2, 1).PadDensity; got != 0.9 {
		t.Errorf("a tensed pad density at level 2, tension 1: %v, want the clamp 0.9", got)
	}
	if got := derive(s, 2, 0).PadDensity; math.Abs(got-0.75) > 1e-12 {
		t.Errorf("a tensed pad density at level 2, tension 0: %v, want 0.75", got)
	}
	// a tensed curve with no clamp written is held to 0..1, as an
	// arrangement's knob is, and is written with that clamp
	s, err = read(with(":knob/pad-density {:base 0.55 :level 0.0}", ":knob/pad-density {:base 0.55 :level 0.1 :tension 0.5}"))
	if err != nil {
		t.Fatal(err)
	}
	if got := derive(s, 5, 1).PadDensity; got != 1 {
		t.Errorf("an unclamped tensed pad density at level 5, tension 1: %v, want 1", got)
	}
	if !strings.Contains(s.EDN(), ":knob/pad-density {:base 0.55 :level 0.1 :tension 0.5 :lo 0.0 :hi 1.0}") {
		t.Errorf("the default clamp is not written:\n%s", s.EDN())
	}
	// pulse-gain is tension itself until a mood curves it
	if got := derive(base, 0, 0.4).PulseGain; got != 0.4 {
		t.Errorf("an uncurved pulse gain at tension 0.4: %v", got)
	}
	s, err = read(with(":knobs     {", ":knobs     {:knob/pulse-gain {:base 0.2 :level 0.0} "))
	if err != nil {
		t.Fatal(err)
	}
	if got := derive(s, 0, 0.4).PulseGain; math.Abs(got-0.6) > 1e-12 {
		t.Errorf("a pulse gain line of 0.2 at tension 0.4: %v, want 0.6", got)
	}
	if got := derive(s, 0, 1).PulseGain; got != 1 {
		t.Errorf("a pulse gain line of 0.2 at full tension: %v, want it held at 1", got)
	}
	if !strings.Contains(s.EDN(), ":knob/pulse-gain {:base 0.2 :level 0.0}") {
		t.Errorf("a curved pulse gain is not written:\n%s", s.EDN())
	}

	// a knob of the mood's own sits in :knobs and is read by its layers
	own := with(":knobs     {", ":knobs     {:knob/box {:base 0.5 :tension 0.4} ")
	own = own[:len(own)-1] + "\n :layers {:slot/air {:level :knob/box :steps [{:row 0 :pitch {:degree 0} :gate 2}]}}}"
	s, err = read(own)
	if err != nil {
		t.Fatal(err)
	}
	if s.Layers == nil || s.Layers.Knobs["box"].Base != 0.5 {
		t.Fatalf("the mood's own knob: %+v", s.Layers)
	}
	_, written, _ := strings.Cut(s.EDN(), "\n") // after the table key
	back, err := read(written)
	if err != nil || !reflect.DeepEqual(back.Layers, s.Layers) || !reflect.DeepEqual(back.Pad, s.Pad) {
		t.Errorf("written and read back: %v\n%s", err, s.EDN())
	}

	for _, c := range []struct{ edn, want string }{
		{with(":knobs     {", ":drone {:base 0.1 :step 0.0} :knobs     {"), ":drone is now a knob's curve: :knobs {:knob/drone-gain"},
		{with(":knobs     {", ":lead-density {:base 0.1 :step 0.0} :knobs     {"), ":knobs {:knob/lead-density"},
		{with(":bpm       {:base 100.0 :level 2.0", ":bpm       {:base 100.0 :step 2.0"), ":step is now :level"},
		{with(":bpm       {:base 100.0 :level 2.0", ":bpm       {:base 100.0 :tension 1.0 :level 2.0"), "unknown key :tension"},
		{with(":knob/drone-gain {:base 0.15 :level 0.0}", ""), "a mood needs :knob/drone-gain"},
		{with(":knob/drone-gain {", ":drone-gain {"), "want :knob/drone-gain, got :drone-gain"},
		{with(":knobs     {", ":knobs     {:knob/box {:base 0.5} "), "only its :layers read, and it has none"},
		{own[:len(own)-2] + " :knobs {:knob/x {:base 1}}}}", "go in the mood's :knobs"},
		{with(":drop [:slot/pad", ":drop [:pad"), "want :slot/pad, got :pad"},
	} {
		if _, err := read(c.edn); err == nil || !strings.Contains(err.Error(), c.want) {
			t.Errorf("got %v, want an error with %q", err, c.want)
		}
	}
}

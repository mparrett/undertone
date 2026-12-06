package score

import (
	"reflect"
	"testing"

	"github.com/mparrett/undertone/engine"
)

// Every built-in shot, lead and palette, written as the engine writes one,
// reads back as itself: so what a page copies out it can paste back in.
func TestBuiltInSoundsReadBack(t *testing.T) {
	read := func(text string) any {
		v, err := Read(text)
		if err != nil {
			t.Fatalf("%v in\n%s", err, text)
		}
		return v
	}
	for _, n := range engine.ShotNames() {
		want, _ := engine.ShotByName(n)
		if got, err := Shot(read(want.EDN())); err != nil || !reflect.DeepEqual(got, want) {
			t.Errorf("shot %s: %v\ngot  %+v\nwant %+v", n, err, got, want)
		}
	}
	for _, n := range engine.LeadNames() {
		want, _ := engine.LeadSpecByName(n)
		if got, err := Lead(read(want.EDN())); err != nil || !reflect.DeepEqual(got, want) {
			t.Errorf("lead %s: %v\ngot  %+v\nwant %+v", n, err, got, want)
		}
	}
	for _, n := range engine.PaletteNames() {
		want, _ := engine.PaletteSpecByName(n)
		got, err := Palette(read(want.EDN()))
		if err != nil {
			t.Errorf("palette %s: %v", n, err)
			continue
		}
		// what is written is read again and written the same: a palette's
		// EDN names its built-in patches, which the spec spells out
		if again := got.EDN(); again != want.EDN() {
			t.Errorf("palette %s wrote back as\n%s\nwant\n%s", n, again, want.EDN())
		}
	}
}

func TestTriggerAndCut(t *testing.T) {
	v, _ := Read(`[{:shot :tink :degree 2 :octave 1 :gain 0.5 :send 0 :group :ui :seed "18446744073709551615"}
	               {:gain 1}
	               {:shot "tock" :note 60 :degree 3}]`)
	got := Trigger(v)
	want := []engine.Shot{
		{Name: "tink", Gain: 0.5, Pan: 0.5, Dry: 1, Group: "ui", Degree: 2, HasDegree: true, Octave: 1, Seed: 1<<64 - 1},
		{Name: "tock", Gain: 1, Pan: 0.5, Note: 60, HasNote: true},
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("got  %+v\nwant %+v", got, want)
	}
	if one := Trigger(map[string]any{"shot": "tink"}); len(one) != 1 {
		t.Errorf("one trigger map read as %d shots", len(one))
	}
	if g, ms, err := Cut(map[string]any{"group": Keyword("ui")}); err != nil || g != "ui" || ms != 30 {
		t.Errorf("cut: %q %v %v", g, ms, err)
	}
	for _, bad := range []any{nil, map[string]any{}, map[string]any{"group": ""}, []any{}} {
		if _, _, err := Cut(bad); err == nil {
			t.Errorf("cut took %v", bad)
		}
	}
}

package score

import (
	"reflect"
	"strings"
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
	v, _ := Read(`[{:shot :shot/tink :degree 2 :octave 1 :gain 0.5 :send 0 :group :ui :seed "18446744073709551615"}
	               {:gain 1}
	               {:shot "shot/tock" :note 60 :degree 3}]`)
	got, err := Trigger(v)
	if err != nil {
		t.Fatal(err)
	}
	want := []engine.Shot{
		{Name: "tink", Gain: 0.5, Pan: 0.5, Dry: 1, Group: "ui", Degree: 2, HasDegree: true, Octave: 1, Seed: 1<<64 - 1},
		{Name: "tock", Gain: 1, Pan: 0.5, Note: 60, HasNote: true},
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("got  %+v\nwant %+v", got, want)
	}
	// :pan-law names the law for that shot; a misspelt one refuses the call
	v, _ = Read(`[{:shot :shot/tink :pan 0.2 :pan-law :equal-power} {:shot :shot/tock :pan-law "linear"}]`)
	if got, err := Trigger(v); err != nil || got[0].PanLaw != engine.PanEqualPower || got[1].PanLaw != engine.PanLinear {
		t.Errorf(":pan-law read as %+v, %v", got, err)
	}
	for _, bad := range []string{`{:shot :shot/tink :pan-law :equal}`, `{:shot :shot/tink :pan-law :default}`, `{:shot :shot/tink :pan-law 1}`} {
		v, _ = Read(bad)
		if got, err := Trigger(v); err == nil || got != nil {
			t.Errorf("%s: read as %+v, %v; want an error and no shots", bad, got, err)
		}
	}
	if one, _ := Trigger(map[string]any{"shot": "shot/tink"}); len(one) != 1 {
		t.Errorf("one trigger map read as %d shots", len(one))
	}
	// a shot is named :shot/tink: a bare name, or another kind's, refuses
	// the whole call, with no shots, rather than playing the rest
	for src, want := range map[string]string{
		`[{:shot :shot/tock} {:shot :tink}]`: "want :shot/tink, got :tink",
		`{:shot :lead/reed}`:                 "want :shot/…, got :lead/reed, a lead",
	} {
		v, _ := Read(src)
		if sh, err := Trigger(v); err == nil || !strings.Contains(err.Error(), want) || sh != nil {
			t.Errorf("%s: %v shots, %v; want no shots and %q", src, sh, err, want)
		}
	}
	// a seed written unsigned, bare, is its 64 bits; one that cannot be read is said
	big, _ := Read(`{:shot :shot/tink :seed 18446744073709551615}`)
	if sh, err := Trigger(big); err != nil || sh[0].Seed != 1<<64-1 {
		t.Errorf("an unsigned seed: %+v, %v", sh, err)
	}
	for _, bad := range []any{"abc", float64(1 << 60), 1.5} {
		if sh, err := Trigger(map[string]any{"shot": "shot/tink", "seed": bad}); err == nil || len(sh) != 1 {
			t.Errorf("a seed of %v: %d shots, %v", bad, len(sh), err)
		}
	}
	if _, err := Read(`99999999999999999999999`); err == nil {
		t.Error("a whole number past 64 bits was read")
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

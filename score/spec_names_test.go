package score

import (
	"reflect"
	"strings"
	"testing"

	"github.com/mparrett/undertone/engine"
)

// A palette and a lead read namespaced names, write them, and refuse a bare
// name or one from another namespace.
func TestPaletteLeadNamespaced(t *testing.T) {
	pal := func(src string) (engine.PaletteSpec, error) {
		v, err := Read(src)
		if err != nil {
			t.Fatalf("%s: %v", src, err)
		}
		return Palette(v)
	}
	ns, err := pal(`{:name :x :base :palette/dungeon :sound/air :patch/kalimba
	 :sound/bass [[:env 0.01 0.4 0.6 0.3] [:osc 0 :sine 0 1] [:mul] [:out 0.1 0.5]]
	 :kit [{:note 33 :patch :patch/slam} :default :default]}`)
	if err != nil {
		t.Fatal(err)
	}
	if ns.Base != "dungeon" || ns.Air.Name != "kalimba" || ns.Kit[0].Name != "slam" {
		t.Errorf("read %+v", ns)
	}
	if v, err := Read(ns.EDN()); err != nil {
		t.Fatal(err)
	} else if back, err := Palette(v); err != nil || !reflect.DeepEqual(back, ns) {
		t.Errorf("EDN reads back %+v, %v\n%s", back, err, ns.EDN())
	}
	for _, c := range []struct{ src, want string }{
		{`{:name :x :sound/air :sound/drone}`, "want :patch/…, got :sound/drone, a sound"},
		{`{:name :x :base :patch/dungeon}`, "want :palette/…, got :patch/dungeon, a patch"},
		{`{:name :x :slot/air :patch/hiss}`, "unknown key :slot/air"},
		{`{:name :x :sound/lead :patch/hiss}`, "a palette has no :sound/lead"},
		{`{:name :x :bell :hiss}`, "a palette has no :sound/lead"},
		{`{:name :x :lead :hiss}`, "a palette has no :sound/lead"},
		{`{:name :x :air :patch/hiss}`, "unknown key :air (want :name :base :kit :sound/drone"},
		{`{:name :x :sound/air :hiss}`, "want :patch/hiss, got :hiss"},
		{`{:name :x :base :dungeon}`, "want :palette/dungeon, got :dungeon"},
		{`{:name :x :kit [{:note 33 :patch :slam} :default :default]}`, "want :patch/slam, got :slam"},
		{`{:name :x :kit [{:note 33 :patch :sound/slam} :default :default]}`, "want :patch/…, got :sound/slam"},
	} {
		if _, err := pal(c.src); err == nil || !strings.Contains(err.Error(), c.want) {
			t.Errorf("%s: got %v, want an error with %q", c.src, err, c.want)
		}
	}
	v, _ := Read(`{:name :x :gate 1 :patch :patch/felt}`)
	if l, err := Lead(v); err != nil || l.Patch != "felt" {
		t.Errorf("a lead's :patch :patch/felt: %+v, %v", l, err)
	}
	for src, want := range map[string]string{
		`{:name :x :gate 1 :patch :sound/felt}`: "want :patch/…",
		`{:name :x :gate 1 :patch :felt}`:       "want :patch/felt, got :felt",
	} {
		v, _ := Read(src)
		if _, err := Lead(v); err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("%s: %v, want an error with %q", src, err, want)
		}
	}
}

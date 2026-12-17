package score

import (
	"reflect"
	"strings"
	"testing"

	"github.com/mparrett/undertone/engine"
)

// A settings map names what it refers to by namespace, keeps :none bare, and
// refuses a bare name or one from another namespace before anything changes.
func TestSettingsNamespaced(t *testing.T) {
	apply := func(src string) (engine.Params, error) {
		var p engine.Params
		v, err := Read(src)
		if err != nil {
			t.Fatalf("%s: %v", src, err)
		}
		return p, Settings(&p, v)
	}
	ns, err := apply(`{:mood :mood/dungeon :palette :palette/overworld :lead :lead/reed :bass :lead/chime :groove :groove/amble :arrangement :arrangement/flooded-ruins}`)
	if err != nil {
		t.Fatal(err)
	}
	if ns.LeadName != "reed" || ns.Groove != "amble" || ns.Arrangement != "flooded-ruins" {
		t.Errorf("read lead %q groove %q arrangement %q", ns.LeadName, ns.Groove, ns.Arrangement)
	}
	if p, err := apply(`{:lead :none :groove :none :arrangement :none}`); err != nil || p.LeadName != "" || p.Groove != "" {
		t.Errorf(":none: %+v, %v", p.LeadName, err)
	}
	for _, c := range []struct{ src, want string }{
		{`{:palette :patch/overworld}`, "want :palette/…, got :patch/overworld, a patch"},
		{`{:lead :palette/reed}`, "want :lead/…, got :palette/reed, a palette"},
		{`{:bass :patch/chime}`, "want :lead/…, got :patch/chime, a patch"},
		{`{:mood :palette/dungeon}`, "want :mood/…"},
		{`{:groove :lead/amble}`, "want :groove/…"},
		{`{:arrangement :mood/flooded-ruins}`, "want :arrangement/…, got :mood/flooded-ruins, a mood"},
		{`{:lead 3}`, ":lead wants a name or :none"},
		{`{:mood :dungeon}`, "want :mood/dungeon, got :dungeon"},
		{`{:palette :overworld}`, "want :palette/overworld, got :overworld"},
		{`{:lead :reed}`, "want :lead/reed, got :reed"},
		{`{:bass :chime}`, "want :lead/chime, got :chime"},
		{`{:groove :amble}`, "want :groove/amble, got :amble"},
		{`{:arrangement :flooded-ruins}`, "want :arrangement/flooded-ruins, got :flooded-ruins"},
		{`{:mute [:pad]}`, "want :slot/pad, got :pad"},
	} {
		if _, err := apply(c.src); err == nil || !strings.Contains(err.Error(), c.want) {
			t.Errorf("%s: got %v, want an error with %q", c.src, err, c.want)
		}
	}
	// a refused name leaves p as it was, even after a good one in the same map
	var p engine.Params
	before := p
	v, _ := Read(`{:mood :mood/dungeon :lead :palette/reed}`)
	if err := Settings(&p, v); err == nil || !reflect.DeepEqual(p, before) {
		t.Errorf("a refused :lead changed p, or was taken: %v", err)
	}
	// Derived writes namespaced names, and reads back as it was
	d, err := DeriveSpec("village", 3, 2, 0.4)
	if err != nil {
		t.Fatal(err)
	}
	text := Write(d)
	for _, want := range []string{":lead :lead/", ":mood :mood/village", ":mood-arrangement :none"} {
		if !strings.Contains(text, want) {
			t.Errorf("derived %s\nwant %q in it", text, want)
		}
	}
	var q engine.Params
	if err := Settings(&q, d); err != nil {
		t.Errorf("a derived map does not read back: %v", err)
	}
}

package engine

import (
	"strings"
	"testing"
)

// felt is bell with its out gain set, a patch no built-in is.
func felt(t *testing.T, gain float64) PatchSpec {
	t.Helper()
	ps, _ := PatchSpecByName("bell")
	us := append([]UnitSpec(nil), ps.Units...)
	for i := range us {
		if us[i].Op == "out" {
			us[i].Args = append([]float64(nil), us[i].Args...)
			us[i].Args[0] = gain
		}
	}
	return PatchSpec{Name: "rp-felt", Units: us}
}

// A palette and a lead that name a registered patch play it, and follow it
// when it is registered again: the point of naming it.
func TestRegisterPatchIsFollowed(t *testing.T) {
	if err := RegisterPatch(felt(t, 0.3)); err != nil {
		t.Fatal(err)
	}
	if err := RegisterPalette(PaletteSpec{Name: "rp-pal", Base: "dungeon", Bass: PatchSpec{Name: "rp-felt"}}); err != nil {
		t.Fatal(err)
	}
	if err := RegisterLead(LeadSpec{PatchSpec: PatchSpec{Name: "rp-lead"}, Gate: 1, Patch: "rp-felt"}); err != nil {
		t.Fatal(err)
	}
	check := func(when string, gain float64) {
		t.Helper()
		want, _ := lookupPatch("rp-felt")
		pl, _ := lookupPalette("rp-pal")
		if !samePatch(pl.Bass, want) {
			t.Errorf("%s: the palette's bass is not the registered patch", when)
		}
		ld, _ := lookupLead("rp-lead")
		if !samePatch(ld.patch, want) {
			t.Errorf("%s: the lead does not play the registered patch", when)
		}
		ps, _ := PaletteSpecByName("rp-pal")
		ls, _ := LeadSpecByName("rp-lead")
		for what, us := range map[string][]UnitSpec{"palette": ps.Bass.Units, "lead": ls.Units} {
			if out := us[len(us)-1]; out.Op != "out" || out.Args[0] != gain {
				t.Errorf("%s: the %s reads back %v, want out gain %v", when, what, out, gain)
			}
		}
		if ls.Patch != "rp-felt" || !strings.Contains(ls.EDN(), ":patch :patch/rp-felt") {
			t.Errorf("%s: the lead reads back %q, EDN %s", when, ls.Patch, ls.EDN())
		}
		if !strings.Contains(ps.EDN(), ":sound/bass :patch/rp-felt") {
			t.Errorf("%s: the palette's EDN does not name the patch:\n%s", when, ps.EDN())
		}
	}
	check("registered", 0.3)
	if err := RegisterPatch(felt(t, 0.6)); err != nil {
		t.Fatal(err)
	}
	check("registered again", 0.6)

	// a spec read back, units and name, registers as it reads, and follows too
	ps, _ := PaletteSpecByName("rp-pal")
	ps.Name = "rp-pal-copy"
	if err := RegisterPalette(ps); err != nil {
		t.Fatal(err)
	}
	if err := RegisterPatch(felt(t, 0.9)); err != nil {
		t.Fatal(err)
	}
	want, _ := lookupPatch("rp-felt")
	if pl, _ := lookupPalette("rp-pal-copy"); !samePatch(pl.Bass, want) {
		t.Error("a palette registered from its read-back spec does not follow the patch")
	}
	// with units that differ, the name is refused
	ps.Name, ps.Bass = "rp-pal-bad", felt(t, 0.1)
	if err := RegisterPalette(ps); err == nil || !strings.Contains(err.Error(), "differ from the patch") {
		t.Errorf("units differing from the named patch: %v", err)
	}

	found := false
	for _, n := range PatchNames() {
		found = found || n == "rp-felt"
	}
	if s, ok := PatchSpecByName("rp-felt"); !found || !ok || s.Name != "rp-felt" {
		t.Error("the registered patch is not listed or read back")
	}
	if p, ok := lookupPalette("dungeon"); !ok || samePatch(p.Bass, want) {
		t.Error("a built-in palette changed")
	}
}

func TestRegisterPatchRefuses(t *testing.T) {
	ok := felt(t, 0.3).Units
	for _, c := range []struct {
		why  string
		spec PatchSpec
		says string
	}{
		{"a built-in's name", PatchSpec{Name: "haze", Units: ok}, "built-in patch"},
		{"no name", PatchSpec{Units: ok}, "name"},
		{"no units", PatchSpec{Name: "rp-empty"}, ""},
		{"too loud", PatchSpec{Name: "rp-loud", Units: []UnitSpec{{Op: "osc", Shape: "sine", Args: []float64{0, 0, 1}}, {Op: "out", Args: []float64{9, 0.5}}}}, "gain"},
	} {
		err := RegisterPatch(c.spec)
		if err == nil || !strings.Contains(err.Error(), c.says) {
			t.Errorf("%s: %v", c.why, err)
		}
	}
	if _, ok := PatchSpecByName("rp-loud"); ok {
		t.Error("a refused patch was registered")
	}
	if err := RegisterLead(LeadSpec{PatchSpec: PatchSpec{Name: "rp-lead-x"}, Gate: 1, Patch: "rp-nowhere"}); err == nil {
		t.Error("a lead naming no patch was registered")
	}
}

// A palette that already gave a name to units of its own, before a patch of
// that name was registered: the same units make it follow the patch, other
// units refuse the patch, so its read-back still registers either way.
func TestRegisterPatchOverALocalName(t *testing.T) {
	same, other := felt(t, 0.35), felt(t, 0.15)
	same.Name, other.Name = "rp-local", "rp-local"
	if err := RegisterPalette(PaletteSpec{Name: "rp-local-pal", Base: "dungeon", Pad: same}); err != nil {
		t.Fatal(err)
	}
	if err := RegisterPatch(other); err == nil || !strings.Contains(err.Error(), "rp-local-pal") {
		t.Errorf("a patch over a palette's own units of that name: %v", err)
	}
	if _, ok := PatchSpecByName("rp-local"); ok {
		t.Fatal("the refused patch was registered")
	}
	if err := RegisterPatch(same); err != nil {
		t.Fatal(err)
	}
	if err := RegisterPatch(func() PatchSpec { p := felt(t, 0.55); p.Name = "rp-local"; return p }()); err != nil {
		t.Fatal(err)
	}
	want, _ := lookupPatch("rp-local")
	pl, _ := lookupPalette("rp-local-pal")
	if !samePatch(pl.Pad, want) {
		t.Error("the palette with the same units does not follow the patch")
	}
	ps, _ := PaletteSpecByName("rp-local-pal")
	if err := RegisterPalette(ps); err != nil {
		t.Errorf("its read-back no longer registers: %v", err)
	}
}

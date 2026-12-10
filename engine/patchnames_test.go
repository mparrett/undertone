package engine

import "testing"

// Every listed patch reads back as data that builds to the built-in itself,
// so a slot can take what PatchSpecByName gives under the same name.
func TestPatchSpecByNameRoundTrips(t *testing.T) {
	names := PatchNames()
	if len(names) != len(namedPatches) {
		t.Fatalf("PatchNames: %d names, want %d", len(names), len(namedPatches))
	}
	for _, n := range names {
		ps, ok := PatchSpecByName(n)
		if !ok || ps.Name != n || len(ps.Units) == 0 {
			t.Fatalf("PatchSpecByName(%q) = %+v, %v", n, ps, ok)
		}
		p, err := ps.build()
		if err != nil {
			t.Fatalf("%s: %v", n, err)
		}
		if bp, _ := builtinPatch(n); &p[0] != &bp[0] {
			t.Errorf("%s: built a copy, not the built-in", n)
		}
	}
	if _, ok := PatchSpecByName("no-such-patch"); ok {
		t.Error("PatchSpecByName found a patch that isn't there")
	}
}

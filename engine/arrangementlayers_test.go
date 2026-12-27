package engine

import (
	"slices"
	"testing"
)

// The studio marks the layers an arrangement replaces, so each named one
// must report the layers it really swaps, and none it keeps.
func TestArrangementLayers(t *testing.T) {
	all := LayerNames()
	for _, name := range ArrangementNames() {
		got, ok := ArrangementLayers(name)
		if !ok || len(got) == 0 {
			t.Fatalf("%s: got %v, %v; want the layers it replaces", name, got, ok)
		}
		a := arrangementFor(name)
		for i, r := range a.replaced {
			l := all[trackLayer[a.ls[i].track]]
			if r != slices.Contains(got, l) {
				t.Errorf("%s: %s replaced=%v but listed=%v", name, l, r, !r)
			}
		}
		t.Logf("%s replaces %v", name, got)
	}
	if _, ok := ArrangementLayers("no-such"); ok {
		t.Error("an unknown arrangement reports layers")
	}
}

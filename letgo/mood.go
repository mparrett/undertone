package letgo

import (
	"fmt"
	"strings"

	"github.com/nooga/let-go/pkg/vm"

	"github.com/mparrett/undertone/engine"
	"github.com/mparrett/undertone/score"
)

// moodsEDN is the built-in mood table as one EDN map, in the shape
// undertone.ambience's moods table has always had: entries carry no
// :palette, since the host picks a built-in mood's patches by its name.
func moodsEDN() string {
	var b strings.Builder
	b.WriteString("{")
	for _, name := range engine.MoodNames() {
		s, _ := engine.MoodByName(name)
		s.Palette = ""
		b.WriteString(s.EDN())
		b.WriteString("\n")
	}
	return b.String() + "}"
}

// deriveSpec derives parameters from a mood entry, the map shape of the
// moods table, through engine.MoodSpec: Go is the one derivation (#49). The
// result is a set-parameters map with :palette from the entry, or nil, so a
// palette-less entry leaves the host's patches alone.
func deriveSpec(a []vm.Value) (vm.Value, error) {
	if _, ok := a[0].(*vm.PersistentMap); !ok {
		return vm.NIL, fmt.Errorf("undertone/derive-spec: wants a mood map, got %s", a[0].Type().Name())
	}
	seed, ok1 := a[1].(vm.Int)
	level, ok2 := a[2].(vm.Int)
	tension, ok3 := vm.ToFloat(a[3])
	if !ok1 || !ok2 || !ok3 {
		return vm.NIL, fmt.Errorf("undertone/derive-spec: wants a mood map, an integer seed and level, and a number for tension")
	}
	derived, err := score.DeriveSpec(plain(a[0]), uint64(seed), int(level), tension)
	if err != nil {
		return vm.NIL, fmt.Errorf("undertone/derive-spec: %w", err)
	}
	return unplain(derived), nil
}

package letgo

import (
	"testing"

	"github.com/nooga/let-go/pkg/api"
	"github.com/nooga/let-go/pkg/vm"

	"github.com/mparrett/undertone/engine"
)

// set-parameters answers where the change will land: the next pattern's
// first row by default and for :pattern, the row sounding for :now; nil while
// the music is stopped. Any other when is an error, and so is the native the
// one call replaced.
func TestSetParametersAnswersItsLanding(t *testing.T) {
	m := NewMusic(engine.DeriveDungeon(1, 0, 0))
	SetMusic(m)
	c, err := api.NewLetGo("landingtest")
	if err != nil {
		t.Fatal(err)
	}
	if v, err := c.Run(`(undertone/set-parameters {:bpm 70})`); err != nil || v != vm.NIL {
		t.Fatalf("while stopped: %v, %v; want nil and no error", v, err)
	}
	startRendering(t, m, gainTestOutput{}, rowsOf(m.Params(), 3)+1) // a little way into the first pattern
	pos, _, _ := m.Position()
	for _, tc := range []struct {
		call         string
		at           string
		pattern, row int
	}{
		{`(undertone/set-parameters {:bpm 71})`, "pattern", pos.Pattern + 1, 0},
		{`(undertone/set-parameters {:bpm 72} :pattern)`, "pattern", pos.Pattern + 1, 0},
		{`(undertone/set-parameters {:bpm 73} nil)`, "pattern", pos.Pattern + 1, 0},
		{`(undertone/set-parameters {:bpm 74} :now)`, "now", pos.Pattern, pos.Row},
	} {
		v, err := c.Run(tc.call)
		if err != nil {
			t.Fatalf("%s: %v", tc.call, err)
		}
		got, ok := v.(*vm.PersistentMap)
		if !ok {
			t.Fatalf("%s answered %v, want a map", tc.call, v)
		}
		if at(got, "at") != vm.Keyword(tc.at) || at(got, "pattern") != vm.Int(tc.pattern) || at(got, "row") != vm.Int(tc.row) || at(got, "bounded?") != vm.FALSE {
			t.Errorf("%s landed %v, want :at :%s :pattern %d :row %d :bounded? false", tc.call, got, tc.at, tc.pattern, tc.row)
		}
	}
	for _, bad := range []string{
		`(undertone/set-parameters {:bpm 70} :soon)`,
		`(undertone/set-parameters {:bpm 70} :now :now)`,
		`(undertone/set-parameters)`,
		`(undertone/set-parameters-now {:bpm 70})`,
	} {
		if _, err := c.Run(bad); err == nil {
			t.Errorf("%s: want an error", bad)
		}
	}
}

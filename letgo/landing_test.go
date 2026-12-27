package letgo

import (
	"bytes"
	"testing"

	"github.com/nooga/let-go/pkg/api"
	"github.com/nooga/let-go/pkg/vm"

	"github.com/mparrett/undertone/engine"
)

func at(m *vm.PersistentMap, k string) vm.Value { return m.ValueAtOr(vm.Keyword(k), vm.NIL) }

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
		// a glide starts now, so that is where it lands
		{`(undertone/set-parameters {:bpm 75} {:over 2.5})`, "now", pos.Pattern, pos.Row},
		{`(undertone/set-parameters {:bpm 76} {:over 0})`, "now", pos.Pattern, pos.Row},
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
		`(undertone/set-parameters {:bpm 70} {:over -1})`,
		`(undertone/set-parameters {:bpm 70} {:over 61})`,
		`(undertone/set-parameters {:bpm 70} {:over "long"})`,
		`(undertone/set-parameters {:bpm 70} {:over 2 :curve :ease})`,
		`(undertone/set-parameters {:bpm 70} {})`,
		`(undertone/set-parameters {:bpm 70} :now :now)`,
		`(undertone/set-parameters)`,
		`(undertone/set-parameters-now {:bpm 70})`,
	} {
		if _, err := c.Run(bad); err == nil {
			t.Errorf("%s: want an error", bad)
		}
	}
}

// {:over seconds} reaches the engine as a glide: the parameters asked for are
// the music's at once as lg sees them, and part-way there as the engine
// plays them.
func TestSetParametersOverIsAGlide(t *testing.T) {
	m := NewMusic(engine.DeriveDungeon(7, 2, 0))
	SetMusic(m)
	c, err := api.NewLetGo("glidetest")
	if err != nil {
		t.Fatal(err)
	}
	startRendering(t, m, gainTestOutput{}, 1)
	if _, err := c.Run(`(undertone/set-parameters {:grit 1.0 :pulse-gain 1.0} {:over 10.0})`); err != nil {
		t.Fatal(err)
	}
	if m.Params().Grit != 1 {
		t.Errorf("the music's parameters are not the ones asked for: grit %v", m.Params().Grit)
	}
	buf := make([]byte, 4*5*engine.SampleRate)
	if _, err := m.synth.Read(buf); err != nil {
		t.Fatal(err)
	}
	// loud enough to be the pulse on its way in, and well short of all of it
	whole := NewMusic(engine.DeriveDungeon(7, 2, 0))
	SetMusic(whole)
	startRendering(t, whole, gainTestOutput{}, 1)
	if _, err := c.Run(`(undertone/set-parameters {:grit 1.0 :pulse-gain 1.0} :now)`); err != nil {
		t.Fatal(err)
	}
	ref := make([]byte, len(buf))
	if _, err := whole.synth.Read(ref); err != nil {
		t.Fatal(err)
	}
	if bytes.Equal(buf, ref) {
		t.Error("five seconds of a ten-second glide render as the change at once does")
	}
}

package letgo

import (
	"bytes"
	"io"
	"strings"
	"testing"

	"github.com/nooga/let-go/pkg/api"
	"github.com/nooga/let-go/pkg/vm"

	"github.com/mparrett/undertone/engine"
)

// A theme sent from lg before music-start waits and starts with the music,
// as a title theme must in a browser, where audio unlocks on a gesture; then
// it plays out and theme-playing? turns false.
func TestPlayThemeFromLgStartsWithTheMusic(t *testing.T) {
	m := NewMusic(engine.DeriveDungeon(1, 0, 0))
	SetMusic(m)
	c, err := api.NewLetGo("themetest")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := c.Run(`(undertone/play-theme
	                      {:grids [{:lead [1 0 3 0 5] :bass [1] :pulse [true]
	                                :drums ["X...x..." "" "x.x.x.x."] :bed false}]
	                       :then :silence})`); err != nil {
		t.Fatal(err)
	}
	if v, _ := c.Run(`(undertone/theme-playing?)`); v != vm.TRUE {
		t.Fatalf("theme-playing? before music-start = %v, want true: the theme is waiting", v)
	}
	// Outputs can render before opening returns, so the theme must already be
	// playing then: what the output reads matches a synth that started with it.
	ref := engine.NewSynth(m.params)
	ref.PlayTheme(m.theme)
	want, got := make([]byte, 4*4096), make([]byte, 4*4096)
	ref.Read(want)
	m.start(func(src io.Reader) (output, error) {
		io.ReadFull(src, got)
		return gainTestOutput{}, nil
	})
	defer m.Stop()
	if !bytes.Equal(got, want) {
		t.Error("the output's first frames were not the theme's: it started after opening")
	}
	for i := 0; m.synth.ThemePlaying() && i < 60; i++ {
		m.synth.Read(make([]byte, 4*engine.SampleRate))
	}
	if v, _ := c.Run(`(undertone/theme-playing?)`); v != vm.FALSE {
		t.Errorf("theme-playing? after the theme = %v, want false", v)
	}
}

// A theme sent while the music is stopped starts when it starts again,
// rather than going to the stopped synth.
func TestPlayThemeWhileStoppedStartsOnRestart(t *testing.T) {
	m := NewMusic(engine.DeriveDungeon(1, 0, 0))
	SetMusic(m)
	c, err := api.NewLetGo("themestopped")
	if err != nil {
		t.Fatal(err)
	}
	open := func(io.Reader) (output, error) { return gainTestOutput{}, nil }
	m.start(open)
	m.Stop()
	if _, err := c.Run(`(undertone/play-theme {:grids [{:lead [1]}] :then :loop})`); err != nil {
		t.Fatal(err)
	}
	m.start(open)
	defer m.Stop()
	if !m.synth.ThemePlaying() {
		t.Error("a theme sent while stopped did not start with the music")
	}
}

// Bad themes are errors, since one is a bug in the game; nil stops a theme.
func TestPlayThemeRejectsBadGrids(t *testing.T) {
	SetMusic(NewMusic(engine.DeriveDungeon(1, 0, 0)))
	c, err := api.NewLetGo("themebad")
	if err != nil {
		t.Fatal(err)
	}
	for _, bad := range []string{
		`(undertone/play-theme [{:lead [1]}])`,
		`(undertone/play-theme {:grids {:lead [1]}})`,
		`(undertone/play-theme {:grids [{:lead [9]}]})`,
		`(undertone/play-theme {:grids [{:lead [1 1 1 1 1 1 1 1 1 1 1 1 1 1 1 1 1]}]})`,
		`(undertone/play-theme {:grids [{:drums [1]}]})`,
		`(undertone/play-theme {:grids [{}] :then :fade})`,
		`(undertone/play-theme {:grids [{:lead [1] :octave 2}]})`,
		`(undertone/play-theme {:grids [{:lead [1] :octave "up"}]})`,
	} {
		if _, err := c.Run(bad); err == nil {
			t.Errorf("%s: want an error", bad)
		}
	}
	if _, err := c.Run(`(undertone/play-theme {:grids [{:lead [1]} {:lead [1] :octave 1} {:lead [1] :octave -1}]})`); err != nil {
		t.Fatal(err)
	}
	if gs := CurrentMusic().theme.Grids; gs[0].LeadOctave != 0 || gs[1].LeadOctave != 1 || gs[2].LeadOctave != -1 {
		t.Errorf(":octave read as %d, %d, %d; want 0, 1, -1", gs[0].LeadOctave, gs[1].LeadOctave, gs[2].LeadOctave)
	}
	if _, err := c.Run(`(undertone/play-theme nil)`); err != nil {
		t.Errorf("nil should stop a theme: %v", err)
	}
	if v, _ := c.Run(`(undertone/theme-playing?)`); v != vm.FALSE {
		t.Errorf("theme-playing? after nil = %v, want false", v)
	}
}

// Grid lanes from lg take the whole groove notation a grid plays, flams and
// polymetric lanes included, as written.
func TestPlayThemeTakesFlamsAndPolymeters(t *testing.T) {
	m := NewMusic(engine.DeriveDungeon(1, 0, 0))
	SetMusic(m)
	c, err := api.NewLetGo("themeflams")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := c.Run(`(undertone/play-theme {:grids [{:drums ["g...x..g" "x..|"]}]})`); err != nil {
		t.Fatal(err)
	}
	if got, want := m.theme.Grids[0].Drums, [engine.DrumLanes]string{"g...x..g", "x..|"}; got != want {
		t.Errorf("drums = %q, want %q", got, want)
	}
}

// An end-theme sent while a theme waits on music-start applies once it
// starts; with no theme waiting it is dropped, and a later play-theme drops
// it too.
func TestEndThemeWaitsWithTheTheme(t *testing.T) {
	for _, c := range []struct {
		name, lg string
		ends     bool
	}{
		{"waiting theme", `(undertone/play-theme TH) (undertone/end-theme {:bars 1})`, true},
		{"no theme yet", `(undertone/end-theme {:bars 1}) (undertone/play-theme TH)`, false},
		{"replaced theme", `(undertone/play-theme TH) (undertone/end-theme {:bars 1}) (undertone/play-theme TH)`, false},
	} {
		t.Run(c.name, func(t *testing.T) {
			m := NewMusic(engine.DeriveDungeon(1, 0, 0))
			SetMusic(m)
			lg, err := api.NewLetGo("endthemewait")
			if err != nil {
				t.Fatal(err)
			}
			th := `{:grids [{:lead [1 0 3] :bed false}] :then :loop}`
			if _, err := lg.Run("(do " + strings.ReplaceAll(c.lg, "TH", th) + ")"); err != nil {
				t.Fatal(err)
			}
			m.start(func(io.Reader) (output, error) { return gainTestOutput{}, nil })
			defer m.Stop()
			// a bar is well under 8 s at any of the moods' tempos
			m.synth.Read(make([]byte, 4*8*engine.SampleRate))
			if ends := !m.synth.ThemePlaying(); ends != c.ends {
				t.Errorf("theme ended: %v, want %v", ends, c.ends)
			}
		})
	}
}

// A grid's three sets of layers come from lg as vectors of layer names, and
// :bed true is the four bed layers beside whatever :generated names. A name
// that is no layer's is an error, and so is a layer in :arc or :varies that a
// grid has no lane for.
func TestPlayThemeReadsAGridsSets(t *testing.T) {
	SetMusic(NewMusic(engine.DeriveDungeon(1, 0, 0)))
	c, err := api.NewLetGo("themesets")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := c.Run(`(undertone/play-theme
	                      {:grids [{:lead [1] :generated [:slot/pad :slot/air :slot/drums] :arc [:slot/lead :slot/bass] :varies [:slot/lead]}
	                               {:lead [1] :bed true :generated [:slot/drums]}
	                               {:lead [1] :bed true}
	                               {:lead [1] :generated []}]})`); err != nil {
		t.Fatal(err)
	}
	gs := CurrentMusic().theme.Grids
	for i, want := range []engine.Grid{
		{Generated: engine.LayerPad | engine.LayerAir | engine.LayerDrums, Arc: engine.LayerLead | engine.LayerBass, Varies: engine.LayerLead},
		{Generated: engine.BedLayers | engine.LayerDrums},
		{Generated: engine.BedLayers},
		{},
	} {
		if gs[i].Generated != want.Generated || gs[i].Arc != want.Arc || gs[i].Varies != want.Varies {
			t.Errorf("grid %d read as generated %08b arc %08b varies %08b; want %08b %08b %08b", i, gs[i].Generated, gs[i].Arc, gs[i].Varies, want.Generated, want.Arc, want.Varies)
		}
	}
	for _, bad := range []string{
		`(undertone/play-theme {:grids [{:lead [1] :generated [:slot/drumz]}]})`,
		`(undertone/play-theme {:grids [{:lead [1] :generated :slot/drums}]})`,
		`(undertone/play-theme {:grids [{:lead [1] :arc [:slot/pad]}]})`,
		`(undertone/play-theme {:grids [{:lead [1] :varies [:slot/drone]}]})`,
	} {
		if _, err := c.Run(bad); err == nil {
			t.Errorf("%s: want an error", bad)
		}
	}
}

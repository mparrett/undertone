package letgo

import (
	"fmt"

	"github.com/nooga/let-go/pkg/vm"

	"github.com/mparrett/undertone/engine"
)

// playTheme starts an authored theme, given as
// {:grids [grid ...] :then :generate|:silence|:loop :bass :reed}, where each
// grid is
// {:lead [degrees] :bass [degrees] :pulse [bools] :drums ["X.x." ...] :bed true
// :octave 1} (:octave moves the lead an octave down, -1, or up, 1). Three
// more keys each take a vector of layer names, as engine.Grid's sets of the
// same names: :generated, the layers the generator plays (:bed true is
// shorthand for [:drone :fifth :pad :air], and adds to it); :arc, the lanes
// the arc may level; and :varies, the lanes memory may vary.
// :then defaults to :generate, and :bass names the lead instrument the bass
// lane plays for as long as the theme does (engine.Theme.Bass), absent
// keeping the palette's. nil or no grids stops a theme. Before
// music-start the theme waits and starts with the music, since a title theme
// is wanted before the gesture that unlocks audio.
func (m *Music) playTheme(v vm.Value) (vm.Value, error) {
	t, err := theme(v)
	if err != nil {
		return vm.NIL, fmt.Errorf("undertone/play-theme: %w", err)
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.out == nil { // not started, waiting for the gesture, or stopped
		m.theme, m.themeEnd = t, nil
		return vm.NIL, nil
	}
	m.synth.PlayTheme(t)
	return vm.NIL, nil
}

// reviseTheme replaces what the playing theme holds and keeps its place
// (engine.Synth.ReviseTheme): the theme as play-theme takes it, and when it
// lands, :row, :grid or :loop. A theme waiting on music-start is replaced
// whatever the when, since no place in it has played yet; one the output is
// already rendering as it opens is revised as a playing one is.
func (m *Music) reviseTheme(v, when vm.Value) (vm.Value, error) {
	t, at, err := reviseArgs(v, when)
	if err != nil {
		return vm.NIL, fmt.Errorf("undertone/revise-theme: %w", err)
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.out == nil {
		switch {
		case m.theme == nil:
		case m.opening != nil && m.theme == m.openingTheme:
			m.opening.ReviseTheme(t, at)
		default:
			m.theme = t
		}
		return vm.NIL, nil
	}
	m.synth.ReviseTheme(t, at)
	return vm.NIL, nil
}

// reviseArgs reads a revise-theme's theme and when. No theme is an error
// here, where play-theme takes nil to stop one: a revision with nothing in
// it would be ignored, which hides a bug in the game.
func reviseArgs(v, when vm.Value) (*engine.Theme, engine.At, error) {
	t, err := theme(v)
	if err != nil {
		return nil, 0, err
	}
	if t == nil {
		return nil, 0, fmt.Errorf("takes a theme with grids; play-theme with nil stops one")
	}
	k, _ := when.(vm.Keyword)
	switch string(k) {
	case "row":
		return t, engine.AtNextRow, nil
	case "grid":
		return t, engine.AtNextGrid, nil
	case "loop":
		return t, engine.AtNextLoop, nil
	}
	return nil, 0, fmt.Errorf("lands at :row, :grid or :loop, got %v", when)
}

// themeEnd is an undertone/end-theme's count.
type themeEnd struct {
	n int
	u engine.ThemeUnit
}

// endTheme ends the playing theme after a count of grids, bars or rows, given
// as {:grids n}, {:bars n} or {:rows n} (engine.Synth.EndTheme). For a theme
// waiting on music-start, the count applies once it starts.
func (m *Music) endTheme(v vm.Value) (vm.Value, error) {
	e, err := endThemeArgs(v)
	if err != nil {
		return vm.NIL, fmt.Errorf("undertone/end-theme: %w", err)
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.out == nil {
		if m.theme != nil {
			m.themeEnd = &e
		}
		return vm.NIL, nil
	}
	m.synth.EndTheme(e.n, e.u)
	return vm.NIL, nil
}

// endThemeArgs reads {:grids n}, {:bars n} or {:rows n}: one key, n a
// positive integer.
func endThemeArgs(v vm.Value) (themeEnd, error) {
	lgm, ok := v.(*vm.PersistentMap)
	if !ok {
		return themeEnd{}, fmt.Errorf("takes a map {:grids n}, {:bars n} or {:rows n}")
	}
	var e themeEnd
	found := 0
	for _, k := range []struct {
		key string
		u   engine.ThemeUnit
	}{{"grids", engine.ThemeGrids}, {"bars", engine.ThemeBars}, {"rows", engine.ThemeRows}} {
		x := at(lgm, k.key)
		if x == vm.NIL {
			continue
		}
		n, ok := x.(vm.Int)
		if !ok || n < 1 {
			return themeEnd{}, fmt.Errorf(":%s must be a positive integer, got %v", k.key, x)
		}
		e, found = themeEnd{int(n), k.u}, found+1
	}
	if found != 1 {
		return themeEnd{}, fmt.Errorf("takes exactly one of :grids, :bars or :rows")
	}
	return e, nil
}

// themePlaying reports whether the last theme has still to finish, counting
// one waiting for music-start.
func (m *Music) themePlaying() bool {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.out == nil {
		return m.theme != nil
	}
	return m.synth.ThemePlaying()
}

func theme(v vm.Value) (*engine.Theme, error) {
	if v == vm.NIL {
		return nil, nil
	}
	opts, ok := v.(*vm.PersistentMap)
	if !ok {
		return nil, fmt.Errorf("expected a map {:grids [...] :then ...} or nil")
	}
	var grids vm.ArrayVector
	if g := at(opts, "grids"); g != vm.NIL {
		if grids, ok = asVec(g); !ok {
			return nil, fmt.Errorf(":grids must be a vector of maps")
		}
	}
	if len(grids) == 0 {
		return nil, nil
	}
	t := &engine.Theme{}
	for i, v := range grids {
		g, err := grid(v)
		if err != nil {
			return nil, fmt.Errorf("grid %d: %w", i, err)
		}
		t.Grids = append(t.Grids, g)
	}
	bass, err := bassName(opts)
	if err != nil {
		return nil, err
	}
	t.Bass = bass
	if then, ok := kwStr(opts, "then"); ok {
		switch then {
		case "generate":
			t.Then = engine.ThenGenerate
		case "silence":
			t.Then = engine.ThenSilence
		case "loop":
			t.Then = engine.ThenLoop
		default:
			return nil, fmt.Errorf(":then must be :generate, :silence or :loop, got %q", then)
		}
	}
	return t, nil
}

// grid reads one grid map. A lane shorter than the grid rests for the rest.
func grid(v vm.Value) (engine.Grid, error) {
	var g engine.Grid
	m, ok := v.(*vm.PersistentMap)
	if !ok {
		return g, fmt.Errorf("not a map")
	}
	for _, lane := range []struct {
		key string
		dst *[engine.Steps]int
	}{{"lead", &g.Lead}, {"bass", &g.Bass}} {
		if at(m, lane.key) == vm.NIL {
			continue
		}
		ds, ok := ints(m, lane.key)
		if !ok || len(ds) > engine.Steps {
			return g, fmt.Errorf(":%s must be a vector of at most %d degrees", lane.key, engine.Steps)
		}
		for i, d := range ds {
			if d < 0 || d > engine.Degrees {
				return g, fmt.Errorf(":%s step %d is degree %d, outside 0..%d", lane.key, i, d, engine.Degrees)
			}
			lane.dst[i] = d
		}
	}
	if p := at(m, "pulse"); p != vm.NIL {
		vec, ok := asVec(p)
		if !ok || len(vec) > engine.Steps {
			return g, fmt.Errorf(":pulse must be a vector of at most %d booleans", engine.Steps)
		}
		for i, e := range vec {
			g.Pulse[i] = vm.IsTruthy(e)
		}
	}
	if d := at(m, "drums"); d != vm.NIL {
		vec, ok := asVec(d)
		if !ok || len(vec) > engine.DrumLanes {
			return g, fmt.Errorf(":drums must be a vector of at most %d lanes", engine.DrumLanes)
		}
		for i, e := range vec {
			s, ok := e.(vm.String)
			if !ok {
				return g, fmt.Errorf(":drums lane %d must be a string", i)
			}
			g.Drums[i] = string(s)
		}
	}
	for _, set := range []struct {
		key string
		dst *engine.Layers
	}{{"generated", &g.Generated}, {"arc", &g.Arc}, {"varies", &g.Varies}} {
		if v := at(m, set.key); v != vm.NIL {
			l, err := layerSet(set.key, v)
			if err != nil {
				return g, err
			}
			*set.dst = l
		}
	}
	// :bed true is the four bed layers, beside whatever :generated names
	if vm.IsTruthy(at(m, "bed")) {
		g.Generated |= engine.BedLayers
	}
	if err := g.Check(); err != nil {
		return g, fmt.Errorf(":%w", err)
	}
	if o := at(m, "octave"); o != vm.NIL {
		n, ok := o.(vm.Int)
		if !ok || n < -1 || n > 1 {
			return g, fmt.Errorf(":octave must be -1, 0 or 1")
		}
		g.LeadOctave = int(n)
	}
	return g, nil
}

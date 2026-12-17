package score

import (
	"fmt"
	"slices"
	"strings"

	"github.com/mparrett/undertone/engine"
)

// Theme reads an authored theme:
//
//	{:grids [grid ...] :then :generate|:silence|:loop :bass :lead/reed}
//
// :then is what follows the last grid, :generate when left out, and :bass
// names the lead instrument the bass lane plays for as long as the theme
// does. nil, or a theme with no grids, is no theme: what stops one.
func Theme(v any) (*engine.Theme, error) {
	if v == nil {
		return nil, nil
	}
	if _, ok := asMap(v); !ok {
		return nil, fmt.Errorf("expected a map {:grids [...] :then ...} or nil")
	}
	t := &engine.Theme{}
	if err := readFields("a theme", v, themeFields, t); err != nil {
		return nil, err
	}
	if len(t.Grids) == 0 {
		return nil, nil
	}
	return t, nil
}

// Defined looks past a def to what it defines: for (def title-theme "the
// title" {...}), as a game's source has a theme, the map. Anything else is
// handed back as it is.
func Defined(v any) any {
	form, ok := v.([]any)
	if !ok || len(form) < 3 || form[0] != Symbol("def") {
		return v
	}
	return form[len(form)-1]
}

// ThemeValue is t as Theme reads it.
func ThemeValue(t *engine.Theme) any {
	if t == nil {
		return nil
	}
	return writeFields(themeFields, t)
}

// Grid reads one grid of a theme:
//
//	{:lead [degrees] :bass [degrees] :pulse [bools] :drums ["X.x." ...]
//	 :bed true :octave 1 :generated [:slot/pulse] :arc [:slot/lead] :varies [:slot/lead]}
//
// Its keys are its own lanes and fields, so they stay bare; the layers it
// names in a set are slots, :slot/pulse.
//
// A lane shorter than the grid rests for the rest of it. :octave moves the
// lead an octave down (-1) or up (1). :generated, :arc and :varies are
// engine.Grid's sets, each a vector of layer names, and :bed true is the four
// bed layers, beside whatever :generated names.
func Grid(v any) (engine.Grid, error) {
	var g engine.Grid
	if err := readFields("a grid", v, gridFields, &g); err != nil {
		return g, err
	}
	if err := g.Check(); err != nil {
		return g, fmt.Errorf(":%w", err)
	}
	return g, nil
}

// GridValue is g as Grid reads it.
func GridValue(g engine.Grid) any { return writeFields(gridFields, &g) }

var thenNames = []string{engine.ThenGenerate: "generate", engine.ThenSilence: "silence", engine.ThenLoop: "loop"}

var themeFields = []field[engine.Theme]{
	{"grids",
		func(t *engine.Theme, v any) error {
			grids, ok := v.([]any)
			if !ok {
				return fmt.Errorf(":grids must be a vector of maps")
			}
			for i, x := range grids {
				g, err := Grid(x)
				if err != nil {
					return fmt.Errorf("grid %d: %w", i, err)
				}
				t.Grids = append(t.Grids, g)
			}
			return nil
		},
		func(t *engine.Theme) any {
			out := make([]any, len(t.Grids))
			for i, g := range t.Grids {
				out[i] = GridValue(g)
			}
			return out
		}},
	{"then",
		func(t *engine.Theme, v any) error {
			s, _ := name(v)
			i := slices.Index(thenNames, s)
			if i < 0 {
				return fmt.Errorf(":then must be :generate, :silence or :loop, got %s", show(v))
			}
			t.Then = engine.ThemeEnd(i)
			return nil
		},
		func(t *engine.Theme) any { return Keyword(thenNames[t.Then]) }},
	{"bass",
		func(t *engine.Theme, v any) error {
			if _, ok := name(v); !ok {
				// a patch map here is a palette's :bass, which register-palette takes
				return fmt.Errorf(":bass names a lead instrument, as :lead/reed, got %s", show(v))
			}
			s, err := ref(v, "lead")
			if err != nil {
				return fmt.Errorf(":bass: %w", err)
			}
			if !slices.Contains(engine.LeadNames(), s) {
				return fmt.Errorf(":bass :lead/%s is not a lead instrument (%v)", s, engine.LeadNames())
			}
			t.Bass = s
			return nil
		},
		func(t *engine.Theme) any {
			if t.Bass == "" {
				return nil
			}
			return Keyword("lead/" + t.Bass)
		}},
}

var gridFields = []field[engine.Grid]{
	degrees("lead", func(g *engine.Grid) *[engine.Steps]int { return &g.Lead }),
	degrees("bass", func(g *engine.Grid) *[engine.Steps]int { return &g.Bass }),
	{"pulse",
		func(g *engine.Grid, v any) error {
			vec, ok := v.([]any)
			if !ok || len(vec) > engine.Steps {
				return fmt.Errorf(":pulse must be a vector of at most %d booleans", engine.Steps)
			}
			for i, e := range vec {
				on, ok := e.(bool)
				if !ok {
					return fmt.Errorf(":pulse step %d is %s, not true or false", i, show(e))
				}
				g.Pulse[i] = on
			}
			return nil
		},
		func(g *engine.Grid) any {
			if g.Pulse == [engine.Steps]bool{} {
				return nil
			}
			out := make([]any, engine.Steps)
			for i, on := range g.Pulse {
				out[i] = on
			}
			return out
		}},
	{"drums",
		func(g *engine.Grid, v any) error {
			vec, ok := v.([]any)
			if !ok || len(vec) > engine.DrumLanes {
				return fmt.Errorf(":drums must be a vector of at most %d lanes", engine.DrumLanes)
			}
			for i, e := range vec {
				s, ok := e.(string)
				if !ok {
					return fmt.Errorf(":drums lane %d must be a string", i)
				}
				g.Drums[i] = s
			}
			return nil
		},
		func(g *engine.Grid) any {
			n := engine.DrumLanes
			for n > 0 && g.Drums[n-1] == "" {
				n--
			}
			if n == 0 {
				return nil
			}
			out := make([]any, n)
			for i := range out {
				out[i] = g.Drums[i]
			}
			return out
		}},
	// :bed true is the four bed layers, beside whatever :generated names: each
	// adds to the set, so neither undoes the other whichever is read first
	{"bed",
		func(g *engine.Grid, v any) error {
			on, ok := v.(bool)
			if !ok {
				return fmt.Errorf(":bed must be true or false, got %s", show(v))
			}
			if on {
				g.Generated |= engine.BedLayers
			}
			return nil
		},
		func(g *engine.Grid) any {
			if g.Generated&engine.BedLayers != engine.BedLayers {
				return nil
			}
			return true
		}},
	{"octave",
		func(g *engine.Grid, v any) error {
			n, ok := integer(v)
			if !ok || n < -1 || n > 1 {
				return fmt.Errorf(":octave must be -1, 0 or 1")
			}
			g.LeadOctave = n
			return nil
		},
		func(g *engine.Grid) any {
			if g.LeadOctave == 0 {
				return nil
			}
			return int64(g.LeadOctave)
		}},
	layerSet("generated", func(g *engine.Grid) *engine.Layers { return &g.Generated },
		// the bed, when it is all there, is written as :bed
		func(g *engine.Grid) engine.Layers {
			if g.Generated&engine.BedLayers == engine.BedLayers {
				return g.Generated &^ engine.BedLayers
			}
			return g.Generated
		}),
	layerSet("arc", func(g *engine.Grid) *engine.Layers { return &g.Arc }, nil),
	layerSet("varies", func(g *engine.Grid) *engine.Layers { return &g.Varies }, nil),
}

// degrees is a lane of scale degrees, 0 a rest.
func degrees(key string, lane func(*engine.Grid) *[engine.Steps]int) field[engine.Grid] {
	return field[engine.Grid]{key,
		func(g *engine.Grid, v any) error {
			vec, ok := v.([]any)
			if !ok || len(vec) > engine.Steps {
				return fmt.Errorf(":%s must be a vector of at most %d degrees", key, engine.Steps)
			}
			dst := lane(g)
			for i, e := range vec {
				d, ok := integer(e)
				if !ok {
					return fmt.Errorf(":%s must be a vector of at most %d degrees", key, engine.Steps)
				}
				if d < 0 || d > engine.Degrees {
					return fmt.Errorf(":%s step %d is degree %d, outside 0..%d", key, i, d, engine.Degrees)
				}
				dst[i] = d
			}
			return nil
		},
		func(g *engine.Grid) any {
			if *lane(g) == [engine.Steps]int{} {
				return nil
			}
			out := make([]any, engine.Steps)
			for i, d := range lane(g) {
				out[i] = int64(d)
			}
			return out
		}}
}

// layerSet is a set of layers, written as a vector of their names. written,
// when given, is the part of the set this key writes.
func layerSet(key string, set func(*engine.Grid) *engine.Layers, written func(*engine.Grid) engine.Layers) field[engine.Grid] {
	return field[engine.Grid]{key,
		func(g *engine.Grid, v any) error {
			l, err := Layers(key, v)
			if err != nil {
				return err
			}
			*set(g) |= l
			return nil
		},
		func(g *engine.Grid) any {
			l := *set(g)
			if written != nil {
				l = written(g)
			}
			if l == 0 {
				return nil
			}
			return LayersValue(l)
		}}
}

// Layers reads key's value, a vector of slot names (:slot/drone), as the set
// of their layers. A name that is no layer's is an error and not passed over:
// a typo would leave playing the layer the caller meant.
func Layers(key string, v any) (engine.Layers, error) {
	vec, ok := v.([]any)
	if !ok {
		return 0, fmt.Errorf(":%s wants a vector of layer names, got %s", key, show(v))
	}
	var set engine.Layers
	for _, e := range vec {
		s, err := ref(e, "slot")
		if err != nil {
			return 0, fmt.Errorf(":%s: %w", key, err)
		}
		l, err := engine.LayersNamed(s)
		if err != nil || s == "" {
			// from LayerNames, so a layer added to the engine shows up here
			names := engine.LayerNames()
			for i := range names {
				names[i] = ":slot/" + names[i]
			}
			return 0, fmt.Errorf(":%s: unknown layer %s (%s)", key, show(e), strings.Join(names[:], " "))
		}
		set |= l
	}
	return set, nil
}

// LayersValue is a set of layers as Layers reads it, in the engine's order.
func LayersValue(set engine.Layers) any {
	out := []any{}
	for _, n := range engine.LayerNames() {
		if l, _ := engine.LayersNamed(n); l&set != 0 {
			out = append(out, Keyword("slot/"+n))
		}
	}
	return out
}

// ReviseAt reads when a theme's revision lands: :row, :grid or :loop.
func ReviseAt(v any) (engine.At, error) {
	switch s, _ := name(v); s {
	case "row":
		return engine.AtNextRow, nil
	case "grid":
		return engine.AtNextGrid, nil
	case "loop":
		return engine.AtNextLoop, nil
	}
	return 0, fmt.Errorf("lands at :row, :grid or :loop, got %s", show(v))
}

// ThemeEnd reads how much more of a theme plays before it ends: {:grids n},
// {:bars n} or {:rows n}, one key, n a positive integer.
func ThemeEnd(v any) (n int, unit engine.ThemeUnit, err error) {
	m, ok := asMap(v)
	if !ok {
		return 0, 0, fmt.Errorf("takes a map {:grids n}, {:bars n} or {:rows n}")
	}
	found := 0
	for _, k := range []struct {
		key string
		u   engine.ThemeUnit
	}{{"grids", engine.ThemeGrids}, {"bars", engine.ThemeBars}, {"rows", engine.ThemeRows}} {
		x := m[k.key]
		if x == nil {
			continue
		}
		c, ok := integer(x)
		if !ok || c < 1 {
			return 0, 0, fmt.Errorf(":%s must be a positive integer, got %s", k.key, show(x))
		}
		n, unit, found = c, k.u, found+1
	}
	if found != 1 || len(m) != 1 {
		return 0, 0, fmt.Errorf("takes exactly one of :grids, :bars or :rows")
	}
	return n, unit, nil
}

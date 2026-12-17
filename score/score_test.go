package score

import (
	"reflect"
	"strings"
	"testing"

	"github.com/mparrett/undertone/engine"
)

func TestReadEDN(t *testing.T) {
	got, err := Read(`; a theme, as a game writes one
	{:grids [{:lead [5 0 -1 4], :pulse [true false]  ; commas are blanks
	          :drums ["X..x" "a \"b\"\n"] #_ {:left :out} :octave 1}]
	 "then" :loop
	 :gain 0.5 :up 1e3 :set #{:a :b} :list (1 2) :none nil}`)
	if err != nil {
		t.Fatal(err)
	}
	want := map[string]any{
		"grids": []any{map[string]any{
			"lead":   []any{int64(5), int64(0), int64(-1), int64(4)},
			"pulse":  []any{true, false},
			"drums":  []any{"X..x", "a \"b\"\n"},
			"octave": int64(1),
		}},
		"then": Keyword("loop"),
		"gain": 0.5, "up": 1000.0,
		"set": []any{Keyword("a"), Keyword("b")}, "list": []any{int64(1), int64(2)},
		"none": nil,
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("read\n %#v\nwant\n %#v", got, want)
	}
	if v, err := Read(`(def title {:then :loop})`); err != nil || !reflect.DeepEqual(v, []any{Symbol("def"), Symbol("title"), map[string]any{"then": Keyword("loop")}}) {
		t.Errorf("a def reads as %#v, %v", v, err)
	}
}

func TestReadEDNRefuses(t *testing.T) {
	for src, want := range map[string]string{
		``:                   "ends before",
		`{:a 1`:              "ends before",
		`[1 2`:               "ends before",
		`"open`:              "closing quote",
		`{:a 1 :a 2}`:        "twice",
		`{:a}`:               "no value",
		`{1 2}`:              "a key is",
		`{:a 1} {:b 2}`:      "more after",
		`]`:                  "closes nothing",
		`#inst "2026"`:       "tagged",
		`'(1 2)`:             "is code",
		`[12N]`:              "not a number",
		`[0x10]`:             "not a number",
		`::here`:             "not a keyword",
		`"a \q"`:             "not an escape",
		"{:a 1\n :b [1 2\n}": "3:1",
	} {
		_, err := Read(src)
		if err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("Read(%q) = %v; want an error with %q", src, err, want)
		}
	}
}

// What is written reads back as itself, on one line or broken over several.
func TestWriteReadsBack(t *testing.T) {
	v := map[string]any{
		"name": Keyword("ember"), "gain": 1.0, "ratio": 0.125, "big": 1e21, "n": int64(-3),
		"text": "a \"quoted\"\\ line\nand a tab\t", "on": true, "none": nil,
		"lane": []any{int64(1), int64(0), int64(8)}, "empty": []any{}, "in": map[string]any{"deep": []any{map[string]any{"x": 0.5}}},
	}
	for _, s := range []string{Write(v), Pretty(v)} {
		got, err := Read(s)
		if err != nil || !reflect.DeepEqual(got, v) {
			t.Errorf("wrote\n%s\nand read back %#v, %v", s, got, err)
		}
	}
	if s := Write(1.0); s != "1.0" {
		t.Errorf("a whole float is written %s; want 1.0, so that it reads back a float", s)
	}
	if s := Write(Pairs{{"lead", []any{int64(1)}}, {"bass", Keyword("reed")}}); s != `{:lead [1] :bass :reed}` {
		t.Errorf("Pairs written as %s; want its own order kept", s)
	}
}

func TestPrettyBreaksWhatIsLong(t *testing.T) {
	th := &engine.Theme{Then: engine.ThenLoop}
	for i := 0; i < 2; i++ {
		g := engine.SeedGrid(engine.DeriveOverworld(uint64(i+1), 2, 0))
		th.Grids = append(th.Grids, g)
	}
	s := Pretty(ThemeValue(th))
	// a lane is a row, however long: every line that opens one closes it
	for _, line := range strings.Split(s, "\n") {
		if strings.Contains(line, ":pulse [") && !strings.Contains(line, "]") {
			t.Errorf("a lane broken over lines:\n%s", s)
		}
	}
	if n := strings.Count(s, "\n"); n < 6 {
		t.Errorf("two grids on %d lines; want a line to a lane:\n%s", n+1, s)
	}
	if !strings.Contains(s, "\n :then :loop}") {
		t.Errorf("the theme's keys are not one to a line:\n%s", s)
	}
	if strings.Contains(Write(ThemeValue(th)), "\n") {
		t.Error("Write broke a line")
	}
}

func TestTheme(t *testing.T) {
	v, err := Read(`{:grids [{:lead [5 0 0 4] :bass [1] :bed true}
	                        {:lead [8] :pulse [true false true] :drums ["X..." "" "x.x."]
	                         :octave -1 :generated [:slot/pulse "slot/bass"] :arc [:slot/lead] :varies [:slot/lead :slot/drums]}]
	                :then :silence :bass :lead/reed}`)
	if err != nil {
		t.Fatal(err)
	}
	th, err := Theme(v)
	if err != nil {
		t.Fatal(err)
	}
	if len(th.Grids) != 2 || th.Then != engine.ThenSilence || th.Bass != "reed" {
		t.Fatalf("theme read as %d grids, then %v, bass %q", len(th.Grids), th.Then, th.Bass)
	}
	a, b := th.Grids[0], th.Grids[1]
	if a.Lead != [engine.Steps]int{5, 0, 0, 4} || a.Bass != [engine.Steps]int{1} || a.Generated != engine.BedLayers {
		t.Errorf("the first grid read as %+v", a)
	}
	pb, _ := engine.LayersNamed("pulse", "bass")
	ld, _ := engine.LayersNamed("lead", "drums")
	if b.Pulse != [engine.Steps]bool{true, false, true} || b.Drums != [engine.DrumLanes]string{"X...", "", "x.x."} ||
		b.LeadOctave != -1 || b.Generated != pb || b.Arc != engine.LayerLead || b.Varies != ld {
		t.Errorf("the second grid read as %+v", b)
	}
	// :then left out is :generate; no grids, or nil, is no theme
	if th, err := Theme(map[string]any{"grids": []any{map[string]any{"lead": []any{1.0}}}}); err != nil || th.Then != engine.ThenGenerate || th.Grids[0].Lead[0] != 1 {
		t.Errorf("a theme from JavaScript's numbers read as %+v, %v", th, err)
	}
	for _, none := range []any{nil, map[string]any{}, map[string]any{"grids": []any{}, "then": "loop"}} {
		if th, err := Theme(none); th != nil || err != nil {
			t.Errorf("Theme(%v) = %v, %v; want no theme and no error", none, th, err)
		}
	}
}

func TestThemeRefuses(t *testing.T) {
	for src, want := range map[string]string{
		`[{:lead [1]}]`:                                          "expected a map",
		`{:grids {:lead [1]}}`:                                   ":grids must be a vector",
		`{:grids [[1 2]]}`:                                       "grid 0: not a map",
		`{:grids [{:lead [9]}]}`:                                 "grid 0: :lead step 0 is degree 9",
		`{:grids [{:lead [1]} {:bass [1 -1]}]}`:                  "grid 1: :bass step 1 is degree -1",
		`{:grids [{:lead [1 1 1 1 1 1 1 1 1 1 1 1 1 1 1 1 1]}]}`: ":lead must be a vector of at most 16",
		`{:grids [{:lead "1030"}]}`:                              ":lead must be a vector",
		`{:grids [{:lead [1.5]}]}`:                               ":lead must be a vector",
		`{:grids [{:pulse [1 0]}]}`:                              ":pulse step 0 is 1",
		`{:grids [{:drums [1]}]}`:                                ":drums lane 0 must be a string",
		`{:grids [{:drums ["x" "x" "x" "x"]}]}`:                  ":drums must be a vector of at most 3",
		`{:grids [{:lead [1] :octave 2}]}`:                       ":octave must be",
		`{:grids [{:lead [1] :octave "up"}]}`:                    ":octave must be",
		`{:grids [{:lead [1] :bed 1}]}`:                          ":bed must be",
		`{:grids [{:lead [1] :arc [:slot/leed]}]}`:               ":arc: unknown layer :slot/leed",
		`{:grids [{:lead [1] :arc :slot/lead}]}`:                      ":arc wants a vector",
		`{:grids [{:lead [1] :laed [2] :bas []}]}`:               ":bas, :laed is not a key of a grid",
		`{:grids [{}] :then :fade}`:                              ":then must be",
		`{:grids [{}] :bass :lead/tuba}`:                         "is not a lead instrument",
		`{:grids [{}] :bass {:patch []}}`:                        ":bass names a lead instrument",
		`{:grids [{}] :tempo 90}`:                                ":tempo is not a key of a theme",
	} {
		v, err := Read(src)
		if err != nil {
			t.Fatalf("%s: %v", src, err)
		}
		if _, err := Theme(v); err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("Theme(%s) = %v; want an error with %q", src, err, want)
		}
	}
	// what the engine's own check refuses comes through, named as a key is
	g, _ := Read(`{:lead [1] :arc [:slot/pad]}`)
	if _, err := Grid(g); err == nil || !strings.HasPrefix(err.Error(), ":arc names pad") {
		t.Errorf("an arc over a layer no grid writes: %v; want the engine's refusal", err)
	}
}

// A grid written is the grid read back: as values, and through EDN text.
func TestGridWritesAndReadsBack(t *testing.T) {
	var grids []engine.Grid
	for _, mood := range engine.MoodNames() {
		p, _ := engine.DeriveMood(mood, 7, 2, 0.5)
		grids = append(grids, engine.SeedGrid(p))
	}
	sets := engine.Grid{Lead: [engine.Steps]int{1, 0, 8}, LeadOctave: 1, Arc: engine.LayerLead, Varies: engine.LayerLead}
	sets.Generated, _ = engine.LayersNamed("pulse", "drone") // part of the bed, so not :bed
	whole := engine.Grid{Bass: [engine.Steps]int{0, 3}, LeadOctave: -1}
	whole.Generated = engine.BedLayers | engine.LayerLead
	grids = append(grids, sets, whole, engine.Grid{})
	for i, g := range grids {
		v := GridValue(g)
		if got, err := Grid(v); err != nil || got != g {
			t.Errorf("grid %d read back from its value as %+v, %v; want %+v", i, got, err, g)
		}
		for _, text := range []string{Write(v), Pretty(v)} {
			back, err := Read(text)
			if err != nil {
				t.Fatalf("grid %d: %s: %v", i, text, err)
			}
			if got, err := Grid(back); err != nil || got != g {
				t.Errorf("grid %d read back from %s as %+v, %v; want %+v", i, text, got, err, g)
			}
		}
	}
	if s := Write(GridValue(whole)); s != `{:bass [0 3 0 0 0 0 0 0 0 0 0 0 0 0 0 0] :bed true :octave -1 :generated [:slot/lead]}` {
		t.Errorf("a grid over the whole bed is written %s", s)
	}
}

func TestThemeEndAndReviseAt(t *testing.T) {
	for src, want := range map[string]engine.ThemeUnit{`{:grids 2}`: engine.ThemeGrids, `{:bars 2}`: engine.ThemeBars, `{"rows" 2}`: engine.ThemeRows} {
		v, _ := Read(src)
		if n, u, err := ThemeEnd(v); err != nil || n != 2 || u != want {
			t.Errorf("ThemeEnd(%s) = %d, %v, %v", src, n, u, err)
		}
	}
	for _, src := range []string{`nil`, `2`, `{}`, `{:grids 0}`, `{:grids 1.5}`, `{:grids 1 :bars 1}`, `{:grids 1 :soon true}`, `{:beats 4}`} {
		v, _ := Read(src)
		if _, _, err := ThemeEnd(v); err == nil {
			t.Errorf("ThemeEnd(%s): want an error", src)
		}
	}
	for src, want := range map[string]engine.At{`:row`: engine.AtNextRow, `"grid"`: engine.AtNextGrid, `:loop`: engine.AtNextLoop} {
		v, _ := Read(src)
		if at, err := ReviseAt(v); err != nil || at != want {
			t.Errorf("ReviseAt(%s) = %v, %v", src, at, err)
		}
	}
	for _, v := range []any{nil, Keyword("now"), int64(1)} {
		if _, err := ReviseAt(v); err == nil {
			t.Errorf("ReviseAt(%v): want an error", v)
		}
	}
}

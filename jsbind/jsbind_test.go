//go:build js

package jsbind

import (
	"reflect"
	"strings"
	"syscall/js"
	"testing"

	"github.com/mparrett/undertone/engine"
	"github.com/mparrett/undertone/score"
)

func eval(src string) js.Value { return js.Global().Call("eval", "("+src+")") }

// A JavaScript object and the EDN text of the same theme are the same plain
// values but for a name, which JavaScript writes as a string: and the reader
// takes either, so they are the same theme.
func TestAnObjectAndEDNTextAreTheSameTheme(t *testing.T) {
	obj := eval(`{grids: [{lead: [5, 0, 0, 4], bass: [1], pulse: [true, false], drums: ["X..x", "g.|"], bed: true, octave: -1,
	                       generated: ["pulse"], arc: ["lead", "bass"], varies: []},
	                      {lead: [8]}],
	              then: "loop", bass: "reed"}`)
	edn := `{:grids [{:lead [5 0 0 4] :bass [1] :pulse [true false] :drums ["X..x" "g.|"] :bed true :octave -1
	                  :generated [:pulse] :arc [:lead :bass] :varies []}
	                 {:lead [8]}]
	         :then :loop :bass :reed}`
	fromObj, err := score.Theme(Value(obj))
	if err != nil {
		t.Fatal(err)
	}
	v, err := score.Read(edn)
	if err != nil {
		t.Fatal(err)
	}
	fromEDN, err := score.Theme(v)
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(fromObj, fromEDN) {
		t.Errorf("from the object\n %+v\nfrom the text\n %+v", fromObj, fromEDN)
	}
	// and back out: an object JavaScript reads as it wrote it
	back := js.ValueOf(JS(score.ThemeValue(fromObj)))
	if got := back.Get("grids").Index(0).Get("lead").Index(3).Int(); got != 4 {
		t.Errorf("the lead's fourth step came back %d", got)
	}
	if got := back.Get("then").String(); got != "loop" {
		t.Errorf("then came back %q", got)
	}
}

func TestValueReadsWhatJavaScriptHas(t *testing.T) {
	got := Value(eval(`{n: 3, f: 0.5, big: 2 ** 60, s: "x", yes: true, none: null, missing: undefined, list: [1, [2]], fn: (a) => a}`))
	want := map[string]any{"n": int64(3), "f": 0.5, "big": float64(1 << 60), "s": "x", "yes": true, "none": nil, "missing": nil,
		"list": []any{int64(1), []any{int64(2)}}}
	m := got.(map[string]any)
	if _, ok := m["fn"].(score.Symbol); !ok {
		t.Errorf("a function read as %#v; want something no reader takes", m["fn"])
	}
	delete(m, "fn")
	if !reflect.DeepEqual(m, want) {
		t.Errorf("read\n %#v\nwant\n %#v", m, want)
	}
}

// The verbs act on the synth, take an object or the text, and say why not.
func TestThemeVerbs(t *testing.T) {
	syn := engine.NewSynth(engine.DeriveDungeon(7, 2, 0))
	api := map[string]any{}
	Add(api, syn)
	u := js.ValueOf(api)
	// rendering is what lands a theme
	run := func() { syn.Read(make([]byte, 4*4096)) }

	if msg := u.Call("playTheme", eval(`{grids: [{lead: [1]}], then: "loop"}`)).String(); msg != "" {
		t.Fatalf("playTheme: %s", msg)
	}
	run()
	if !u.Call("themePlaying").Bool() {
		t.Error("no theme is playing after playTheme")
	}
	if msg := u.Call("reviseTheme", `{:grids [{:lead [1 2]}] :then :loop}`, "row").String(); msg != "" {
		t.Errorf("reviseTheme with EDN text: %s", msg)
	}
	if msg := u.Call("endTheme", eval(`{rows: 1}`)).String(); msg != "" {
		t.Errorf("endTheme: %s", msg)
	}
	if msg := u.Call("playTheme", js.Null()).String(); msg != "" {
		t.Errorf("playTheme(null): %s", msg)
	}
	run()
	if u.Call("themePlaying").Bool() {
		t.Error("a theme is still playing after playTheme(null)")
	}
	for call, want := range map[string]string{
		`u.playTheme({grids: [{laed: [1]}]})`:               ":laed is not a key of a grid",
		`u.playTheme("{:grids [{:lead [9]}]}")`:             "degree 9",
		`u.playTheme("{:grids [")`:                          "ends before",
		`u.reviseTheme({grids: [{lead: [1]}]}, "soon")`:     "lands at",
		`u.reviseTheme(null, "row")`:                        "takes a theme",
		`u.endTheme({beats: 2})`:                            "exactly one of",
		`u.themeEDN({grids: [{lead: [1]}], then: 3}).error`: ":then must be",
		`u.readEDN("{:a").error`:                            "ends before",
	} {
		js.Global().Set("u", u)
		if got := js.Global().Call("eval", call).String(); !strings.Contains(got, want) {
			t.Errorf("%s said %q; want %q in it", call, got, want)
		}
	}
	js.Global().Set("u", u)
	if got := js.Global().Call("eval", `u.themeEDN({grids: [{lead: [5, 0, 0, 4], bed: true}], then: "loop"}).value`).String(); got != `{:grids [{:lead [5 0 0 4 0 0 0 0 0 0 0 0 0 0 0 0] :bed true}] :then :loop}` {
		t.Errorf("themeEDN wrote %s", got)
	}
	if got := js.Global().Call("eval", `(({then, n}) => JSON.stringify([then, n]))(u.readEDN("{:then :loop :n [1 2.5]}").value)`).String(); got != `["loop",[1,2.5]]` {
		t.Errorf("readEDN gave %s", got)
	}
}

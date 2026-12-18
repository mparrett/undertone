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
	                       generated: ["slot/pulse"], arc: ["slot/lead", "slot/bass"], varies: []},
	                      {lead: [8]}],
	              then: "loop", bass: "lead/reed"}`)
	edn := `{:grids [{:lead [5 0 0 4] :bass [1] :pulse [true false] :drums ["X..x" "g.|"] :bed true :octave -1
	                  :generated [:slot/pulse] :arc [:slot/lead :slot/bass] :varies []}
	                 {:lead [8]}]
	         :then :loop :bass :lead/reed}`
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
	want := map[string]any{"n": int64(3), "f": 0.5, "big": float64(1 << 60), "s": "x", "yes": true, "none": nil,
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
	Add(api, syn, engine.Params{})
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
		`u.readEDN().error`:                                 "takes EDN text",
		`u.readEDN(3).error`:                                "takes EDN text",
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

// A mood derived and laid over the settings from JavaScript is the mood the
// engine derives, with what the map adds on top; and a refused map changes
// nothing.
func TestSettingsFromJavaScript(t *testing.T) {
	want, _ := engine.DeriveMood("forge", 1<<60+7, 2, 0.5)
	syn := engine.NewSynth(want)
	api := map[string]any{}
	b := Add(api, syn, want)
	var sent []engine.Params
	b.Send = func(p engine.Params, w score.When) engine.Landing { sent = append(sent, p); return w.Send(syn, p) }
	u := js.ValueOf(api)

	// the seed is past 2^53, so it goes and comes back as a string
	d := u.Call("deriveSpec", "forge", "1152921504606846983", 2, 0.5)
	if e := d.Get("error"); !e.IsUndefined() {
		t.Fatal(e.String())
	}
	if got := d.Get("value").Get("seed"); got.Type() != js.TypeString || got.String() != "1152921504606846983" {
		t.Errorf("the seed came back %v", got)
	}
	if r := u.Call("setParameters", d.Get("value"), "now"); !r.Get("error").IsUndefined() {
		t.Fatal(r.Get("error").String())
	}
	got := b.Params
	if got.Seed != want.Seed || got.BPM != want.BPM || got.LeadName != want.LeadName || got.Root != want.Root ||
		!reflect.DeepEqual(got.Scale, want.Scale) || !reflect.DeepEqual(got.Palette, want.Palette) ||
		!reflect.DeepEqual(got.MoodPhrasing, want.MoodPhrasing) || !reflect.DeepEqual(got.MoodMemory, want.MoodMemory) {
		t.Errorf("derived and set from JavaScript\n %+v\nthe engine's own\n %+v", got, want)
	}

	// a partial map over it, as an object and as text; a glide
	u.Call("setParameters", eval(`{bpm: 90, mute: ["slot/drums"], lead: undefined}`))
	u.Call("setParameters", `{:feel 0.5 :bass :lead/reed}`, eval(`{over: 2}`))
	if p := b.Params; p.BPM != 90 || p.Mute != engine.LayerDrums || p.Feel != 0.5 || p.LeadName != want.LeadName {
		t.Errorf("after two partial maps: bpm %v mute %v feel %v lead %q", p.BPM, p.Mute, p.Feel, p.LeadName)
	}
	if len(sent) != 3 {
		t.Errorf("%d sends; want 3", len(sent))
	}
	for _, bad := range []string{`{mute: ["slot/drumz"]}`, `{palette: "palette/nowhere"}`, `{mute: ["drums"]}`, `{palette: "dungeon"}`} {
		if r := u.Call("setParameters", eval(bad)); r.Get("error").IsUndefined() {
			t.Errorf("%s was taken", bad)
		}
	}
	if r := u.Call("setParameters", eval(`{}`), "soon"); r.Get("error").IsUndefined() {
		t.Error(`a when of "soon" was taken`)
	}
	if len(sent) != 3 || b.Params.BPM != 90 {
		t.Error("a refused map changed the settings")
	}
	if r := u.Call("deriveSpec", "forge", eval("2 ** 60"), 0, 0); r.Get("error").IsUndefined() {
		t.Error("a seed past 2^53 was taken as a number, already rounded")
	}
	if r := u.Call("deriveSpec", "nowhere", 1, 0, 0); r.Get("error").IsUndefined() {
		t.Error("a mood that is not one derived")
	}
}

// A shot registered and fired from JavaScript, as an object and as text; a
// spec the reader or the engine refuses says why.
func TestSpecsAndTriggersFromJavaScript(t *testing.T) {
	p, _ := engine.DeriveMood("forge", 1, 0, 0)
	syn := engine.NewSynth(p)
	api := map[string]any{}
	Add(api, syn, p)
	u := js.ValueOf(api)
	// a built-in shot under two new names: its EDN as text, and that text
	// read into an object
	base, _ := engine.ShotByName(engine.ShotNames()[0])
	base.Name = "jsbind-tock"
	if got := u.Call("registerShot", base.EDN()).String(); got != "" {
		t.Fatal(got)
	}
	obj := u.Call("readEDN", base.EDN()).Get("value")
	obj.Set("name", "jsbind-tick")
	if got := u.Call("registerShot", obj).String(); got != "" {
		t.Fatal(got)
	}
	for _, n := range []string{"jsbind-tick", "jsbind-tock"} {
		if _, ok := engine.ShotByName(n); !ok {
			t.Errorf("%s was not registered", n)
		}
	}
	for verb, bad := range map[string]string{
		"registerShot":    `{name: "x", patch: []}`,
		"registerLead":    `{name: "x", gate: 1.5, patch: []}`,
		"registerPalette": `{name: "x", bell: "chime"}`,
		"registerPatch":   `{name: "pad", patch: [["out", 0.5, 0.5]]}`,
		"cut":             `{fade: 3}`,
	} {
		if got := u.Call(verb, eval(bad)).String(); got == "" {
			t.Errorf("%s took %s", verb, bad)
		}
	}
	if got := u.Call("trigger", eval(`[{shot: "shot/jsbind-tick", degree: 2, gain: 0.5, seed: "18446744073709551615"}, {gain: 1}]`)).String(); got != "" {
		t.Error(got)
	}
	if got := u.Call("cut", eval(`{group: "ui", "fade-ms": 10}`)).String(); got != "" {
		t.Error(got)
	}
}

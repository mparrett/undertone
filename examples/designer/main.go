//go:build js

// designer is a spike of a mood designer: it plays the generator alone, from
// a mood spec the page edits, so a change to a mood's lines is heard as it is
// made, at any level and tension. The page exports the spec as an entry in
// the shape of ambience/moods, which ambience/derive-spec plays.
//
//	just designer    # builds main.wasm, copies wasm_exec.js, serves on :8373
//
// JS surface, on window.undertoneDesigner:
//
//	moods()                  the built-in moods, as JSON
//	spec(name)               a built-in mood's entry, as lg has one: an object
//	                         with the entry's own keys ("root-base", "lead-density")
//	apply(name, entry, seed, level, tension, muted, hear)
//	                         derive from an entry and play it at once, with the
//	                         layers named in muted (an array) silenced and the
//	                         mood's phrasing and memory heard as hear says
//	                         ({phrasing, memory}); returns {error} or what was
//	                         derived: {bpm, key, lead, groove, gains}, as JSON
//	trace()                  where the arc is: engine.MotifState, as JSON
//	presets()                the memory and phrasing presets, their values
//	                         under an entry's keys
//	edn(name, entry)         the entry as text, for ambience/moods
//	palettes(), grooves()    the names a spec can use, as JSON
//	play() / stop()          call from the tap handler: iOS resumes audio only inside one
package main

import (
	"encoding/binary"
	"encoding/json"
	"io"
	"math"
	"strings"
	"sync/atomic"
	"syscall/js"

	"github.com/mparrett/undertone/engine"
	"github.com/mparrett/undertone/internal/debugoverlay"
	"github.com/mparrett/undertone/jsbind"
	"github.com/mparrett/undertone/score"
	"github.com/mparrett/undertone/webaudio"
)

type gate struct {
	src io.Reader
	on  atomic.Bool
	// peak is the largest |sample| written since the page last took it, of
	// 32768: the master meter reads the output itself, after the mix, the
	// echo and the reverb, and the soft clip, which flattens into a peak of
	// 32000: the output never reaches full scale, it is squashed short of it.
	peak atomic.Uint32
}

func (g *gate) Read(p []byte) (int, error) {
	if !g.on.Load() {
		clear(p)
		return len(p), nil
	}
	n, err := g.src.Read(p)
	var m uint32
	for i := 0; i+1 < n; i += 2 {
		v := int32(int16(binary.LittleEndian.Uint16(p[i:])))
		m = max(m, uint32(max(v, -v)))
	}
	for old := g.peak.Load(); m > old && !g.peak.CompareAndSwap(old, m); old = g.peak.Load() {
	}
	return n, err
}

var noteNames = []string{"C", "C♯", "D", "E♭", "E", "F", "F♯", "G", "A♭", "A", "B♭", "B"}

// layers are the names the page mutes and drops by, the engine's own; pulse
// is tension's layer.
var layers = func() map[string]engine.Layers {
	m := map[string]engine.Layers{}
	for i, n := range engine.LayerNames() {
		m[n] = engine.Layers(1) << i
	}
	return m
}()

func marshal(v any) string {
	b, _ := json.Marshal(v)
	return string(b)
}

func main() {
	start, _ := engine.MoodByName("village")
	p0, _ := start.Derive(1, 0, 0)
	syn := engine.NewSynth(p0)
	src := &gate{src: syn}
	// the listening volume scales what is heard, after the gate takes the
	// peak, so the meter keeps reading the music itself
	vol := webaudio.NewVolume(src)

	var player atomic.Pointer[webaudio.Player]
	go func() {
		p, err := webaudio.Open(vol, webaudio.Options{SampleRate: engine.SampleRate})
		if err != nil {
			js.Global().Call("undertoneDesignerFailed", err.Error())
			return
		}
		player.Store(p)
		if !src.on.Load() {
			p.Pause()
		}
	}()
	debugoverlay.Show(syn, player.Load)

	// The page keeps a mood as lg does, an entry, and the reader a game's
	// entry goes through reads it: what plays here is what the export plays.
	mood := func(name, entry js.Value) (engine.MoodSpec, error) {
		s, err := score.Mood(nsRefs(jsbind.Value(entry)))
		s.Name = name.String()
		return s, err
	}

	api := map[string]any{
		"moods":    js.FuncOf(func(js.Value, []js.Value) any { return marshal(engine.MoodNames()) }),
		"palettes": js.FuncOf(func(js.Value, []js.Value) any { return marshal(engine.PaletteNames()) }),
		"grooves":  js.FuncOf(func(js.Value, []js.Value) any { return marshal(engine.GrooveNames()) }),
		"leads":    js.FuncOf(func(js.Value, []js.Value) any { return marshal(engine.LeadNames()) }),
		"spec": js.FuncOf(func(_ js.Value, a []js.Value) any {
			s, ok := engine.MoodByName(a[0].String())
			if !ok {
				return nil
			}
			return jsbind.JS(bareRefs(score.MoodValue(s)))
		}),
		"apply": js.FuncOf(func(_ js.Value, a []js.Value) any {
			s, err := mood(a[0], a[1])
			if err != nil {
				return marshal(map[string]string{"error": err.Error()})
			}
			p, err := s.Derive(uint64(a[2].Int()), a[3].Int(), a[4].Float())
			if err != nil {
				return marshal(map[string]string{"error": err.Error()})
			}
			// Muting is the designer's, not the spec's, so it never reaches
			// the EDN; the engine silences the layers at the mix.
			if len(a) > 5 {
				for i := 0; i < a[5].Length(); i++ {
					p.Mute |= layers[a[5].Index(i).String()]
				}
			}
			// So is hearing the temperament: the spec carries the mood's, and
			// the page turns it off as a game would. Turning one on or off
			// restarts the arc; changing a knob does not.
			if len(a) > 6 {
				p.NoPhrasing, p.NoMemory = !a[6].Get("phrasing").Truthy(), !a[6].Get("memory").Truthy()
			}
			syn.SetParameters(p, engine.AtOnce)
			return marshal(map[string]any{
				"bpm": math.Round(p.BPM), "key": noteNames[((p.Root%12)+12)%12], "root": p.Root,
				"scale": p.Scale, "lead": p.LeadName, "groove": p.Groove,
				"gains": map[string]float64{
					"drone": p.DroneGain, "fifth": p.FifthGain, "pad": p.PadDensity, "lead": p.LeadDensity,
					"air": p.AirGain, "pulse": p.PulseGain, "drums": p.DrumGain, "busy": p.DrumBusy,
				},
			})
		}),
		"levels": js.FuncOf(func(js.Value, []js.Value) any { return marshal(syn.LayerLevels()) }),
		// outPeak is the output's peak since the last call, 0..1 of full scale
		"outPeak": js.FuncOf(func(js.Value, []js.Value) any { return float64(src.peak.Swap(0)) / 32768 }),
		// setVolume sets the listening volume, 0..1
		"setVolume": js.FuncOf(func(_ js.Value, a []js.Value) any {
			vol.Set(a[0].Float())
			return nil
		}),
		// MotifTrace reads the audio state unsynchronised; js/wasm runs one
		// thread, so the page's poll and the audio callback never overlap.
		"trace": js.FuncOf(func(js.Value, []js.Value) any { return marshal(syn.MotifTrace()) }),
		"presets": js.FuncOf(func(js.Value, []js.Value) any {
			var mem, phr []any
			for _, p := range engine.MemoryPresets() {
				mem = append(mem, map[string]any{"name": p.Name, "note": p.Note, "memory": map[string]any{
					"restlessness": p.Memory.Restlessness, "leap": p.Memory.Leap,
					"return-drift": p.Memory.ReturnDrift, "cycle-churn": p.Memory.CycleChurn,
				}})
			}
			for _, p := range engine.PhrasingPresets() {
				phr = append(phr, map[string]any{"name": p.Name, "note": p.Note,
					"phrase-min": p.PhraseMin, "phrase-max": p.PhraseMax, "break-chance": p.BreakChance})
			}
			return map[string]any{"memory": mem, "phrasing": phr}
		}),
		"edn": js.FuncOf(func(_ js.Value, a []js.Value) any {
			s, err := mood(a[0], a[1])
			if err != nil {
				return ""
			}
			return s.EDN()
		}),
		"play": js.FuncOf(func(js.Value, []js.Value) any {
			src.on.Store(true)
			if p := player.Load(); p != nil {
				p.Resume()
			}
			return nil
		}),
		"stop": js.FuncOf(func(js.Value, []js.Value) any {
			src.on.Store(false)
			if p := player.Load(); p != nil {
				p.Pause()
			}
			return nil
		}),
	}
	js.Global().Set("undertoneDesigner", js.ValueOf(api))
	js.Global().Call("undertoneDesignerReady")
	select {}
}

// nsRefs is bareRefs undone: the page's bare palette, lead and groove
// names, namespaced as a mood entry names them.
func nsRefs(v any) any {
	m, ok := v.(map[string]any)
	if !ok {
		return v
	}
	ns := func(kind string, x any) any {
		if s, ok := x.(string); ok && s != "" && !strings.Contains(s, "/") {
			return kind + "/" + s
		}
		return x
	}
	if m["palette"] != nil {
		m["palette"] = ns("palette", m["palette"])
	}
	for k, kind := range map[string]string{"leads": "lead", "grooves": "groove"} {
		if vec, ok := m[k].([]any); ok {
			for i := range vec {
				vec[i] = ns(kind, vec[i])
			}
		}
	}
	// the page's lines, back into knob curves under :knobs and :level
	knobs, _ := m["knobs"].(map[string]any)
	if knobs == nil {
		knobs = map[string]any{}
	}
	for _, kl := range knobLines {
		if l, ok := m[kl.line].(map[string]any); ok {
			knobs["knob/"+kl.knob] = stepToLevel(l)
			delete(m, kl.line)
		}
	}
	m["knobs"] = knobs
	for _, k := range []string{"bpm", "drums", "busy", "open"} {
		if l, ok := m[k].(map[string]any); ok {
			m[k] = stepToLevel(l)
		}
	}
	if ph, ok := m["phrasing"].(map[string]any); ok {
		if drop, ok := ph["drop"].([]any); ok {
			for i := range drop {
				drop[i] = ns("slot", drop[i])
			}
		}
	}
	return m
}

// knobLines are the knobs a mood sets from a line, by the key the page
// keeps each line under: the page edits a mood in the shape it had before
// its lines became knob curves (2026-12-17), and bareRefs and nsRefs move
// between the two.
var knobLines = []struct{ line, knob string }{
	{"drone", "drone-gain"}, {"fifth", "fifth-gain"}, {"pad", "pad-density"},
	{"lead-density", "lead-density"}, {"air", "air-gain"}, {"pulse", "pulse-gain"},
}

func stepToLevel(l map[string]any) map[string]any {
	if x, ok := l["step"]; ok {
		l["level"] = x
		delete(l, "step")
	}
	return l
}

func levelToStep(l map[string]any) map[string]any {
	if x, ok := l["level"]; ok {
		l["step"] = x
		delete(l, "level")
	}
	return l
}

// bareRefs drops the namespace from the names an entry refers to (:palette
// :palette/dungeon is "dungeon"), since the page matches them against
// palettes(), leads() and grooves(), which list bare names; nsRefs puts
// the namespaces back on what the page sends.
func bareRefs(v any) any {
	m, ok := v.(map[string]any)
	if !ok {
		return v
	}
	bare := func(x any) any {
		if k, ok := x.(score.Keyword); ok {
			if i := strings.IndexByte(string(k), '/'); i >= 0 {
				return k[i+1:]
			}
		}
		return x
	}
	if m["palette"] != nil {
		m["palette"] = bare(m["palette"])
	}
	for _, k := range []string{"leads", "grooves"} {
		if vec, ok := m[k].([]any); ok {
			for i := range vec {
				vec[i] = bare(vec[i])
			}
		}
	}
	// knob curves out to the page's lines; the mood's own knobs stay in :knobs
	if knobs, ok := m["knobs"].(map[string]any); ok {
		for _, kl := range knobLines {
			if l, ok := knobs["knob/"+kl.knob].(map[string]any); ok {
				m[kl.line] = levelToStep(l)
				delete(knobs, "knob/"+kl.knob)
			}
		}
		if len(knobs) == 0 {
			delete(m, "knobs")
		}
	}
	for _, k := range []string{"bpm", "drums", "busy", "open"} {
		if l, ok := m[k].(map[string]any); ok {
			m[k] = levelToStep(l)
		}
	}
	if ph, ok := m["phrasing"].(map[string]any); ok {
		if drop, ok := ph["drop"].([]any); ok {
			for i := range drop {
				drop[i] = bare(drop[i])
			}
		}
	}
	return m
}

//go:build js

// studio is a spike of a sound studio: open a one-shot, a lead or a palette,
// edit its units, register it and hear it, then take it away as the EDN that
// undertone/register-shot, register-lead or register-palette reads. The mood
// designer shapes a mood's lines; this shapes the sounds they play.
//
//	just studio    # builds main.wasm, copies wasm_exec.js, serves on :8374
//
// JS surface, on window.undertoneStudio. Specs travel as the engine's types
// in JSON (ShotSpec, LeadSpec, PaletteSpec, field names as in Go).
//
//	names(kind)              "shot", "lead", "palette", "mood" or "patch": the names, as JSON
//	get(kind, name)          a built-in or registered spec, as JSON, or null; "mood" gives
//	                         a built-in mood's {Palette, Leads}; "patch" a built-in patch
//	register(kind, json)     validate and register; "" or the error
//	edn(kind, json)          the spec as the map its register-* takes
//	arrangement(edn, reg)    read an arrangement's EDN (register-arrangement's map, a def of
//	                         one too) and, if reg, register it: {name} or {error}, as JSON
//	arrangementEDN(name)     a built-in or registered arrangement as that map, or ""
//	stack(json)              the stack after each of a patch's units (engine.StackTrace):
//	                         [{Signal: [bool, ...], Error}], as JSON, or {error} when
//	                         the units don't parse
//	setParameters(map, when) the bed under the sound, and deriveSpec for a mood's map: jsbind's
//	musicGain(g)             the bed's gain: 0 silences it while shots still feed its delay
//	                         and room
//	panLaw(name)             the pan law for shots that name none, on the synth and every take
//	                         after: "linear" or "equal-power" (engine.PanLaw); "" when set,
//	                         else why not
//	shot(name, degree, gain) trigger a shot on a degree of the bed's scale
//	trigger(take)            a take: one shot map or a vector of them, as undertone/trigger
//	                         reads them: {shot, note | degree (+ octave), gain, pan,
//	                         pan-law, delay-ms, seed, group}; returns which were staged, as JSON
//	cut(group, fadeMs)       stop a group's shots, as undertone/cut; how many waiting were dropped
//	render(json, secs)       the same take rendered offline over the bed's params and music
//	                         gain, from a fresh synth (engine.Take): interleaved stereo
//	                         Float32Array, at most 60 s
//	measure(json, secs[, g]) that render (g overrides the music gain: 0 for a shot alone) measured as the sfx board does (engine.MeasurePCM,
//	                         on the 16-bit samples): {hash, peak, envPeak, envRms, envHop,
//	                         maxLufs, length}, as JSON
//	hash(json, secs[, g])    the take's hash alone (engine.Take.Hash), without rendering,
//	                         for a page that caches renders
//	notes()                  the bed's notes since the last call, flat: layer (a LayerNames
//	                         index), MIDI note, gain for each
//	position()               [row, pattern] the bed has rendered to, or null
//	setVolume(v)             the listening volume, 0..1; renders and measures are not scaled
//	playTheme(theme) ...     a theme's verbs, which are jsbind's: see jsbind.Add
//	levels()                 each layer's level, as JSON in LayerNames order
//	play() / stop()          call from the tap handler: iOS resumes audio only inside one
package main

import (
	"encoding/binary"
	"encoding/json"
	"errors"
	"fmt"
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
}

func (g *gate) Read(p []byte) (int, error) {
	if !g.on.Load() {
		clear(p)
		return len(p), nil
	}
	return g.src.Read(p)
}

func marshal(v any) string {
	b, _ := json.Marshal(v)
	return string(b)
}

func errString(err error) string {
	if err != nil {
		return err.Error()
	}
	return ""
}

// take reads a take: one trigger map or a vector of them, as
// undertone/trigger takes, through the reader every host shares. The page
// hands it over as an object, or as the JSON text of one.
func take(v js.Value) (shots []engine.Shot, err error) {
	if v.Type() == js.TypeString {
		// JSON.parse throws on text that is not JSON, which reaches Go as a panic
		defer func() {
			if r := recover(); r != nil {
				shots, err = nil, fmt.Errorf("a take is not JSON: %v", r)
			}
		}()
		v = js.Global().Get("JSON").Call("parse", v.String())
	}
	return score.Trigger(jsbind.Value(v))
}

func main() {
	start, _ := engine.MoodByName("village")
	p0, _ := start.Derive(1, 0, 0)
	syn := engine.NewSynth(p0)
	var noteCursor uint64
	noteBuf := make([]engine.NoteEvent, 0, 256)
	gain := 1.0
	panLaw := engine.PanLinear
	// the bed's settings as they stand, for a take's fresh synth: the
	// binding's, set as the page's verbs are added below
	var binding *jsbind.Binding

	// newTake reads (take json, seconds) as an engine.Take over the bed, so a
	// render, its measurement and its hash all describe the same thing.
	// Seconds left out (or 0) mean until silent: pcm and hash below.
	newTake := func(a []js.Value) (engine.Take, bool) {
		shots, err := take(a[0])
		if err != nil {
			return engine.Take{}, false
		}
		g := gain
		if len(a) > 2 && a[2].Type() == js.TypeNumber {
			g = a[2].Float() // a page measuring a shot alone passes 0
		}
		// Only a missing or 0 length means until silent; a negative or NaN
		// one stays an empty render, as before.
		secs := 0.0
		if len(a) > 1 && a[1].Type() == js.TypeNumber {
			secs = a[1].Float()
		}
		// The bed is the mood's full mix, without its arc: a take is a few
		// seconds from the start, where an arc that builds (Phrasing.Build)
		// holds layers back, and one that opens at the hold has yet to
		// change anything. A shot is measured against the mood.
		bed := binding.Params
		bed.NoPhrasing, bed.NoMemory = true, true
		return engine.Take{Params: bed, MusicGain: g, PanLaw: panLaw, Shots: shots, Seconds: secs}, true
	}
	pcm := func(t engine.Take) []int16 {
		if t.Seconds != 0 {
			return t.Render()
		}
		return t.RenderUntilSilent(engine.SilentFloorDB)
	}
	hash := func(t engine.Take) string {
		if t.Seconds != 0 {
			return t.Hash()
		}
		return t.UntilSilentHash(engine.SilentFloorDB)
	}
	src := &gate{src: syn}
	vol := webaudio.NewVolume(src) // what is heard; renders and measures read the synth, not this

	var player atomic.Pointer[webaudio.Player]
	go func() {
		p, err := webaudio.Open(vol, webaudio.Options{SampleRate: engine.SampleRate})
		if err != nil {
			js.Global().Call("undertoneStudioFailed", err.Error())
			return
		}
		player.Store(p)
		if !src.on.Load() {
			p.Pause()
		}
	}()
	debugoverlay.Show(syn, player.Load)

	get := func(kind, name string) any {
		var v any
		var ok bool
		switch kind {
		case "shot":
			v, ok = engine.ShotByName(name)
		case "lead":
			v, ok = engine.LeadSpecByName(name)
		case "palette":
			v, ok = engine.PaletteSpecByName(name)
		case "patch":
			v, ok = engine.PatchSpecByName(name)
		case "arrangement":
			// the layers it replaces, for the page to mark
			v, ok = engine.ArrangementLayers(name)
		case "mood":
			// only what the page shows: a MoodSpec carries -Inf levels, which
			// JSON can't encode
			var m engine.MoodSpec
			if m, ok = engine.MoodByName(name); ok {
				v = struct {
					Palette string
					Leads   []string
				}{m.Palette, m.Leads}
			}
		}
		if !ok {
			return nil
		}
		return marshal(v)
	}

	// spec decodes a page spec, registers it when reg is set, and returns
	// its EDN; the EDN of an unregistrable spec is still written, so the page
	// can show what it has.
	spec := func(kind, data string, reg bool) (string, error) {
		switch kind {
		case "shot":
			var s engine.ShotSpec
			if err := json.Unmarshal([]byte(data), &s); err != nil {
				return "", err
			}
			if reg {
				return s.EDN(), engine.RegisterShot(s)
			}
			return s.EDN(), nil
		case "lead":
			var s engine.LeadSpec
			if err := json.Unmarshal([]byte(data), &s); err != nil {
				return "", err
			}
			if reg {
				return s.EDN(), engine.RegisterLead(s)
			}
			return s.EDN(), nil
		case "palette":
			var s engine.PaletteSpec
			if err := json.Unmarshal([]byte(data), &s); err != nil {
				return "", err
			}
			if reg {
				return s.EDN(), engine.RegisterPalette(s)
			}
			return s.EDN(), nil
		case "patch":
			var s engine.PatchSpec
			if err := json.Unmarshal([]byte(data), &s); err != nil {
				return "", err
			}
			if reg {
				return s.EDN(), engine.RegisterPatch(s)
			}
			return s.EDN(), nil
		}
		return "", nil
	}

	api := map[string]any{
		"names": js.FuncOf(func(_ js.Value, a []js.Value) any {
			switch a[0].String() {
			case "shot":
				return marshal(engine.ShotNames())
			case "lead":
				return marshal(engine.LeadNames())
			case "palette":
				return marshal(engine.PaletteNames())
			case "mood":
				return marshal(engine.MoodNames())
			case "arrangement":
				return marshal(engine.ArrangementNames())
			case "patch":
				return marshal(engine.PatchNames())
			}
			return "[]"
		}),
		"get": js.FuncOf(func(_ js.Value, a []js.Value) any { return get(a[0].String(), a[1].String()) }),
		// readSound reads the EDN of a shot, a lead, a palette or a patch, a def of
		// one too, with the reader a game's goes through: {k, s, name} as
		// JSON, s as get returns a spec, or {error}.
		"readSound": js.FuncOf(func(_ js.Value, a []js.Value) any {
			fail := func(err error) any { return marshal(map[string]string{"error": err.Error()}) }
			v, err := score.Read(a[0].String())
			if err != nil {
				return fail(err)
			}
			m, _ := score.Defined(v).(map[string]any)
			var k, name string
			var s any
			switch {
			case m == nil:
				return fail(errors.New("expected a map, {:name … }"))
			case m["gate-ms"] != nil:
				sh, e := score.Shot(m)
				k, s, name, err = "shot", sh, sh.Name, e
			case m["gate"] != nil:
				l, e := score.Lead(m)
				k, s, name, err = "lead", l, l.Name, e
			case m["kit"] != nil || m["sound/drone"] != nil || m["drone"] != nil || m["base"] != nil:
				// :base marks a palette that changes only some slots of another
				p, e := score.Palette(m)
				if m["kit"] == nil && m["base"] == nil {
					// the page shows a kit's lanes, so the default kit is spelled out
					for i := range p.Kit {
						p.Kit[i].Default = true
					}
				}
				k, s, name, err = "palette", p, p.Name, e
			case m["patch"] != nil:
				// a :patch with no gate: a patch on its own (register-patch's map)
				ps, e := score.Patch(m)
				k, s, name, err = "patch", ps, ps.Name, e
			default:
				return fail(errors.New("not a shot (:gate-ms), lead (:gate), palette (:kit or :base) or patch (:patch)"))
			}
			if err != nil {
				return fail(err)
			}
			return marshal(map[string]any{"k": k, "s": s, "name": name})
		}),
		"arrangement": js.FuncOf(func(_ js.Value, a []js.Value) any {
			fail := func(err error) any { return marshal(map[string]string{"error": err.Error()}) }
			v, err := score.Read(a[0].String())
			if err != nil {
				return fail(err)
			}
			s, err := score.Arrangement(score.Defined(v))
			if err == nil && a[1].Bool() {
				err = engine.RegisterArrangement(s)
			}
			if err != nil {
				return fail(err)
			}
			return marshal(map[string]string{"name": s.Name})
		}),
		// moodLayers is built-in mood name's entry with layers as its :layers,
		// as EDN deriveSpec takes in place of the name; a derive checks them
		"moodLayers": js.FuncOf(func(_ js.Value, a []js.Value) any {
			fail := func(err error) any { return marshal(map[string]string{"error": err.Error()}) }
			s, ok := engine.MoodByName(a[0].String())
			if !ok {
				return fail(fmt.Errorf("no mood %s", a[0].String()))
			}
			v, err := score.Read(a[1].String())
			if err != nil {
				return fail(err)
			}
			l, err := score.MoodLayers(score.Defined(v))
			if err != nil {
				return fail(err)
			}
			s.Layers = &l
			if _, err := s.Derive(1, 0, 0); err != nil {
				return fail(err)
			}
			entry := s.EDN()
			return marshal(map[string]string{"edn": entry[strings.Index(entry, "\n")+1:]})
		}),
		"arrangementEDN": js.FuncOf(func(_ js.Value, a []js.Value) any {
			if s, ok := engine.ArrangementSpecByName(a[0].String()); ok {
				return s.EDN()
			}
			return ""
		}),
		"register": js.FuncOf(func(_ js.Value, a []js.Value) any {
			_, err := spec(a[0].String(), a[1].String(), true)
			return errString(err)
		}),
		"edn": js.FuncOf(func(_ js.Value, a []js.Value) any {
			e, _ := spec(a[0].String(), a[1].String(), false)
			return e
		}),
		"stack": js.FuncOf(func(_ js.Value, a []js.Value) any {
			var units []engine.UnitSpec
			if err := json.Unmarshal([]byte(a[0].String()), &units); err != nil {
				return marshal(map[string]string{"error": err.Error()})
			}
			return marshal(engine.StackTrace(units))
		}),
		"panLaw": js.FuncOf(func(_ js.Value, a []js.Value) any {
			law, err := score.PanLaw(a[0].String())
			if err != nil {
				return err.Error()
			}
			panLaw = law
			syn.SetDefaultPanLaw(law)
			return ""
		}),
		"musicGain": js.FuncOf(func(_ js.Value, a []js.Value) any {
			gain = a[0].Float()
			syn.SetMusicGain(gain)
			return nil
		}),
		// padNotes is the note each audition pad 1-8 plays under the bed's
		// mood: by lane, a shot's degree from the root ("shot"), as
		// TriggerShot resolves it, or a theme's lead or bass lane's note
		// ("lead", "bass"), where a lead's or palette's pads play. null before
		// the bed has a scale.
		"padNotes": js.FuncOf(func(_ js.Value, a []js.Value) any {
			if len(binding.Params.Scale) == 0 {
				return nil
			}
			base := binding.Params.Root
			switch lead, bass := engine.GridBases(binding.Params); a[0].String() {
			case "lead":
				base = lead
			case "bass":
				base = bass
			}
			out := make([]any, 8)
			for d := range out {
				out[d] = engine.DegreeNote(binding.Params, base, d+1)
			}
			return js.ValueOf(out)
		}),
		"shot": js.FuncOf(func(_ js.Value, a []js.Value) any {
			return syn.TriggerShot(engine.Shot{Name: a[0].String(), Degree: a[1].Int(), HasDegree: true,
				Gain: a[2].Float(), Pan: 0.5})
		}),
		// notes drains the bed's note events since the last call, as the layer
		// index of each, for a page that lights a layer as it plays.
		"notes": js.FuncOf(func(_ js.Value, _ []js.Value) any {
			var evs []engine.NoteEvent
			evs, noteCursor, _ = syn.NoteEvents(noteCursor, noteBuf[:0])
			out := make([]any, 0, 3*len(evs))
			for _, e := range evs {
				out = append(out, e.Layer, e.Note, e.Gain)
			}
			return js.ValueOf(out)
		}),
		// position is the row and pattern the bed has rendered to, or null
		// before the first row.
		"position": js.FuncOf(func(_ js.Value, _ []js.Value) any {
			pos, ok := syn.Position()
			if !ok {
				return nil
			}
			// row and pattern, then whether a theme played the row and which of its grids
			return js.ValueOf([]any{pos.Row, pos.Pattern, pos.Theme, pos.Grid})
		}),
		// setVolume sets the listening volume, 0..1: what is heard, not
		// what a render or a measurement reads
		"setVolume": js.FuncOf(func(_ js.Value, a []js.Value) any { vol.Set(a[0].Float()); return nil }),
		"trigger": js.FuncOf(func(_ js.Value, a []js.Value) any {
			shots, err := take(a[0])
			if err != nil {
				return marshal(map[string]string{"error": err.Error()})
			}
			staged := make([]bool, len(shots))
			for i, sh := range shots {
				staged[i] = syn.TriggerShot(sh)
			}
			return marshal(staged)
		}),
		"cut": js.FuncOf(func(_ js.Value, a []js.Value) any {
			return syn.Cut(a[0].String(), a[1].Float())
		}),
		"render": js.FuncOf(func(_ js.Value, a []js.Value) any {
			t, ok := newTake(a)
			if !ok {
				return nil
			}
			pcm := pcm(t)
			f := make([]byte, len(pcm)*4)
			for i, v := range pcm {
				binary.LittleEndian.PutUint32(f[i*4:], math.Float32bits(float32(v)/32768))
			}
			u8 := js.Global().Get("Uint8Array").New(len(f))
			js.CopyBytesToJS(u8, f)
			return js.Global().Get("Float32Array").New(u8.Get("buffer"))
		}),
		"measure": js.FuncOf(func(_ js.Value, a []js.Value) any {
			t, ok := newTake(a)
			if !ok {
				return nil
			}
			m := engine.MeasurePCM(pcm(t))
			return marshal(map[string]any{
				"hash": hash(t), "peak": m.Peak, "envPeak": m.EnvPeak, "envRms": m.EnvRMS,
				"envHop": float64(engine.EnvHop) / engine.SampleRate, "maxLufs": m.MaxLUFS, "length": m.Length,
			})
		}),
		"hash": js.FuncOf(func(_ js.Value, a []js.Value) any {
			t, ok := newTake(a)
			if !ok {
				return nil
			}
			return hash(t)
		}),
		"levels": js.FuncOf(func(js.Value, []js.Value) any { return marshal(syn.LayerLevels()) }),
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
	// a theme's verbs are the binding's: playTheme, readTheme, themeEDN,
	// endTheme, themePlaying
	binding = jsbind.Add(api, syn, p0)
	js.Global().Set("undertoneStudio", js.ValueOf(api))
	js.Global().Call("undertoneStudioReady")
	select {}
}

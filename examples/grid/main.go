//go:build js

// grid is a step sequencer over the undertone engine: a 16-step pattern of
// lead, bass, pulse and drum lanes, played by the engine's own tracker over its
// generated bed. The page draws the grid and owns its state; this program
// turns that state into engine calls and reports the playhead.
//
//	GOOS=js GOARCH=wasm go build -o examples/grid/main.wasm ./examples/grid
//	cp "$(go env GOROOT)/lib/wasm/wasm_exec.js" examples/grid/
//
// Serve the folder over HTTPS (or localhost): the browser output needs
// AudioWorklet, which Safari only offers in a secure context.
//
// JS surface, on window.undertoneGrid:
//
//	setGrid(json)    {lead:[16], bass:[16], pulse:[16], drums:[3], bed}: degrees 1..8, 0 = rest;
//	                 drums are kick, clap, shaker as 32 sixteenths of X x o . and the chance steps ? f
//	setChain(json, ids)  an array of grids, as setGrid takes one, and a JSON array naming each (the
//	                 page's slot numbers): plays them in order, round and round, in place of setGrid's.
//	                 The first call starts from the first grid; later ones replace the grids and keep
//	                 the place, at the next row while the names are the same and at the next grid
//	                 when they differ. "" goes back to setGrid's grid
//	setVolume(v)     the listening volume, 0..1, for the pattern and auditions alike
//	moodLevel()      the engine mood and level the current mood plays, as JSON {mood, level}
//	moods()          the moods setParams takes, as JSON: the engine's, and ruins after the dungeon
//	setParams(json)  {bpm, mood: one of moods(), voice, bass, seed, busy, tension}:
//	                 voice and bass name a lead instrument for the lead and bass lanes; "" keeps the mood's,
//	                 and "none" silences the lane: its notes stay, unheard
//	seedGrid(seed)   a starting grid derived from the current params, as JSON
//	play() / stop()  call from the tap handler: iOS resumes audio only inside one
//	restart()        start the pattern over from its first step; while stopped, the next play starts there
//	row()            the step being heard, or -1 while stopped
//	at()             [row, id, run]: row(), the name of the setChain grid it is in, -1 for none, and how
//	                 many rows into its run the row is (engine.Position.Run), by which a looping drum
//	                 lane is drawn
//	levels()         [lead, bass, pulse, drums, echo]: each lane's level, dry, as of the last block
//	                 rendered, then the echo's: what the shared delay returns, all lanes' at once
//	onsets()         [lead, bass, pulse, drums, struck, played]: how many notes each lane started since the last call,
//	                 struck, the drum sixteenths that sounded, as lane, sixteenth pairs, and played, the notes
//	                 struck on lead, bass and pulse, as lane, row, degree, octaves-off-the-rows fours
//	queued()         milliseconds of audio rendered but not yet heard: how far levels and onsets lead the ear
//	audition(json)   play a grid once, alone, without touching the pattern: a cell heard before it is placed
//	key()            the current key and the notes of each lane's rows 1 and 8, as JSON
//	moodBusy()       the mood's own chance for each ? drum step, which setParams' busy overrides
//	moodBpm()        the tempo the mood, seed and tension give, which setParams' bpm overrides (0 leaves it)
//	mutate(json, n)  with -tags lg only: lg's variation of a grid for seed n
package main

import (
	"encoding/json"
	"fmt"
	"io"
	"strings"
	"sync/atomic"
	"syscall/js"
	"time"

	"github.com/mparrett/undertone/engine"
	"github.com/mparrett/undertone/internal/debugoverlay"
	"github.com/mparrett/undertone/internal/gridchain"
	"github.com/mparrett/undertone/jsbind"
	"github.com/mparrett/undertone/score"
	"github.com/mparrett/undertone/webaudio"
)

// gate keeps the synth from advancing while stopped: the output may start
// on any tap (that is how iOS unlocks audio), and a grid should not begin
// playing until the play button says so.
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

type paramsJSON struct {
	BPM   float64 `json:"bpm"`
	Mood  string  `json:"mood"`
	Voice string  `json:"voice"`
	Bass  string  `json:"bass"`
	Seed  uint64  `json:"seed"`
	// Busy is the chance each ? step in the drums plays, 0..1; absent, the
	// mood's own, which is 0 in every mood without a groove
	Busy *float64 `json:"busy"`
	// Tension is the game's tension, 0..1, as DeriveMood takes it: fills, the
	// mood's busyness and the bed's colour follow it. The tempo it would add
	// follows only while BPM is 0 and the tempo is left the mood's; a BPM
	// set is the tempo, whatever the tension. The drum gain does not follow:
	// a grid's drums play at their own level.
	Tension float64 `json:"tension"`
	// Feel is engine.Params.Feel, 0..1: how unevenly the lead and bass lanes
	// are struck.
	Feel float64 `json:"feel"`
	// Arc turns on the motif spike for the bed: "phrasing", "memory" or
	// "both", in the mood's temperament. Spike: to hear it under a grid.
	Arc string `json:"arc"`
	// ArcDepth, 0..1, is how much of the arc's sections is heard; absent is 1.
	ArcDepth *float64 `json:"arcDepth"`
	// The arc's dials, each absent for the mood's own: how often a line
	// changes (memory), how often a phrase breaks, and a phrase's longest
	// length in patterns (its shortest keeps the mood's proportion).
	ArcRestless *float64 `json:"arcRestless"`
	// memory's other knobs: the share of changes that redraw the whole line,
	// how much a return's lines may change, and the chance a phrase brings a
	// new chord cycle
	ArcLeap   *float64 `json:"arcLeap"`
	ArcDrift  *float64 `json:"arcDrift"`
	ArcChurn  *float64 `json:"arcChurn"`
	ArcBreak  *float64 `json:"arcBreak"`
	ArcPhrase *int     `json:"arcPhrase"`
}

// temperaments holds each mood's temperament at one address, so that params
// derived again point at the same phrasing and memory
var temperaments = map[string]*engine.Temperament{}

// gridOf reads a grid the page sends: an object in the shape lg's map has,
// through the reader every host shares. One it refuses is logged and not
// played: the page builds them itself, so a refusal is a bug in the page.
func gridOf(v js.Value) (engine.Grid, bool) {
	g, err := score.Grid(jsbind.Value(v))
	if err != nil {
		println("grid:", err.Error())
	}
	return g, err == nil
}

// gridJS is a grid as the page reads one: gridOf's shape, a lane left out
// where it is empty.
func gridJS(g engine.Grid) any { return jsbind.JS(bareSets(score.GridValue(g))) }

// bareSets drops :slot/ from the layers a grid's sets name, since the page
// keeps bare layer names (and gridOf reads them back, as score.Grid does).
func bareSets(v any) any {
	m, ok := v.(map[string]any)
	if !ok {
		return v
	}
	for _, k := range []string{"generated", "arc", "varies"} {
		if vec, ok := m[k].([]any); ok {
			for i, x := range vec {
				if kw, ok := x.(score.Keyword); ok {
					vec[i] = score.Keyword(strings.TrimPrefix(string(kw), "slot/"))
				}
			}
		}
	}
	return m
}

// auditioner plays a cell on a synth and an output of its own, so a note can
// be heard in its lane's voice while the pattern is stopped, or over it. The
// pattern's own output cannot carry it: stopped, it is suspended with the
// pattern's last 200 ms still queued, and resuming it would play those first.
type auditioner struct {
	syn    *engine.Synth
	vol    *webaudio.Volume // the page's listening volume, as the pattern's output has it
	player atomic.Pointer[webaudio.Player]
	gen    atomic.Int64 // counts auditions: a pause is for the one that armed it
}

// auditionRing is how long the output runs after a note, for its echo; then
// it is suspended, so an idle page renders one synth and not two.
const auditionRing = 3 * time.Second

// open starts the output, suspended. It runs at boot as the pattern's does:
// iOS starts a context only from a gesture that comes after the context
// exists, so one opened inside the audition's own click would stay silent
// until some later tap.
func (a *auditioner) open() {
	p, err := webaudio.Open(a.vol, webaudio.Options{SampleRate: engine.SampleRate, Queue: 60 * time.Millisecond})
	if err != nil {
		return // the pattern's output reports a failure to open; auditions stay silent
	}
	a.player.Store(p)
	// an audition made while this was opening is sounding now
	if n := a.gen.Load(); n == 0 {
		p.Pause()
	} else {
		a.rest(n)
	}
}

// rest suspends the output once audition n has rung, unless a later one has
// played since.
func (a *auditioner) rest(n int64) {
	time.AfterFunc(auditionRing, func() {
		if p := a.player.Load(); p != nil && a.gen.Load() == n {
			p.Pause()
		}
	})
}

func (a *auditioner) play(g engine.Grid) {
	g.Generated = 0
	a.syn.PlayTheme(&engine.Theme{Grids: []engine.Grid{g}, Then: engine.ThenSilence})
	n := a.gen.Add(1)
	if p := a.player.Load(); p != nil {
		p.Resume()
		a.rest(n)
	}
}

// extraAPI lets an optional build add to window.undertoneGrid (lg.go).
var extraAPI func(api map[string]any)

// voiceNone is the voice that silences a lane.
const voiceNone = "none"

// moodLevel is the engine mood and level the grid's mood names: the level
// each plays at, and ruins, which is the dungeon's.
func moodLevel(name string) (string, int) {
	switch name {
	case "dungeon", "overworld":
		return name, 2
	case "ruins":
		// The dungeon's shallowest level, where it is still dorian: minor,
		// but with a raised sixth that keeps it from turning grim.
		return "dungeon", 0
	}
	return name, 0
}

func derive(c paramsJSON) engine.Params {
	mood, level := moodLevel(c.Mood)
	t := min(max(c.Tension, 0), 1)
	p, ok := engine.DeriveMood(mood, c.Seed, level, t)
	if !ok {
		p = engine.DeriveOverworld(c.Seed, 2, t)
	}
	// "none" mutes the lane at the mix: it still plays, unheard, so nothing
	// else about the pattern or the bed moves.
	switch c.Voice {
	case "":
	case voiceNone:
		p.Mute |= engine.LayerLead
	default:
		engine.ApplyLead(&p, c.Voice)
	}
	switch c.Bass {
	case "":
	case voiceNone:
		p.Mute |= engine.LayerBass
	default:
		engine.ApplyBass(&p, c.Bass)
	}
	if c.BPM > 0 {
		p.BPM = min(max(c.BPM, 40), 200)
	}
	if c.Busy != nil {
		p.DrumBusy = min(max(*c.Busy, 0), 1)
	}
	p.Feel = c.Feel
	// A mood's temperament plays by default; here the arc button says which
	// parts do, and off is neither.
	p.NoPhrasing, p.NoMemory = c.Arc == "" || c.Arc == "memory", c.Arc == "" || c.Arc == "phrasing"
	if c.Arc != "" {
		t := temperaments[mood]
		if t == nil {
			if got, ok := engine.TemperamentFor(mood); ok {
				t = &got
				temperaments[mood] = t
			}
		}
		if t != nil && c.Arc != "memory" {
			// a new Phrasing per change, so the engine never reads one being written
			ph := t.Phrasing
			if c.ArcDepth != nil {
				ph.Ease = 1 - min(max(*c.ArcDepth, 0), 1)
			}
			if c.ArcBreak != nil {
				ph.BreakChance = min(max(*c.ArcBreak, 0), 1)
			}
			if c.ArcPhrase != nil && ph.PhraseMax > 0 {
				n := min(max(*c.ArcPhrase, 4), 32)
				ph.PhraseMin, ph.PhraseMax = max(3, n*ph.PhraseMin/ph.PhraseMax), n
			}
			p.Phrasing = &ph
		}
		if t != nil && c.Arc != "phrasing" {
			mem := t.Memory
			for _, d := range []struct {
				set *float64
				to  *float64
			}{{c.ArcRestless, &mem.Restlessness}, {c.ArcLeap, &mem.Leap}, {c.ArcDrift, &mem.ReturnDrift}, {c.ArcChurn, &mem.CycleChurn}} {
				if d.set != nil {
					*d.to = min(max(*d.set, 0), 1)
				}
			}
			p.Memory = &mem
		}
	}
	return p
}

var noteNames = []string{"C", "C♯", "D", "E♭", "E", "F", "F♯", "G", "A♭", "A", "B♭", "B"}

// modeNames names the engine's scales (scalesByDarkness, scalesByBrightness,
// the pentatonics), keyed by fmt.Sprint of the scale.
var modeNames = map[string]string{
	"[0 2 3 5 7 9 10]": "dorian",
	"[0 2 3 5 7 8 10]": "minor",
	"[0 1 3 5 7 8 10]": "phrygian",
	"[0 2 4 5 7 9 10]": "mixolydian",
	"[0 2 4 5 7 9 11]": "major",
	"[0 2 4 6 7 9 11]": "lydian",
	"[0 2 4 7 9]":      "major pentatonic",
	"[0 3 5 7 10]":     "minor pentatonic",
}

// degreeOf is the row of a lane, whose first is base, that note sits on, and
// how many octaves off it: a generated line is free of the lane's eight
// rows, so it is drawn on the row of its pitch with the octave beside it.
// The nearest octave wins, and the lane's own before any.
func degreeOf(p engine.Params, base, note int) (deg, oct int, ok bool) {
	for _, o := range []int{0, 1, -1, 2, -2, 3, -3} {
		for d := 1; d <= engine.Degrees; d++ {
			if engine.DegreeNote(p, base, d)+12*o == note {
				return d, o, true
			}
		}
	}
	return 0, 0, false
}

// keyJSON describes where the grid's rows land: the key, and the note each
// lane's rows 1 and 8 play (row 8 is row 1 an octave up in a seven-note
// scale, and higher in a five-note one).
func keyJSON(p engine.Params) string {
	mode, ok := modeNames[fmt.Sprint(p.Scale)]
	if !ok {
		mode = "custom scale"
	}
	lead, bass := engine.GridBases(p)
	name := func(midi int) string { return fmt.Sprintf("%s%d", noteNames[midi%12], midi/12-1) }
	b, _ := json.Marshal(map[string]string{
		"key":  noteNames[p.Root%12] + " " + mode,
		"lead": name(lead), "lead8": name(engine.DegreeNote(p, lead, engine.Degrees)),
		"bass": name(bass), "bass8": name(engine.DegreeNote(p, bass, engine.Degrees)),
	})
	return string(b)
}

func main() {
	cur := paramsJSON{BPM: 110, Mood: "overworld", Voice: "kalimba", Seed: 1}
	syn := engine.NewSynth(derive(cur))
	g0 := engine.SeedGrid(derive(cur))
	syn.SetGrid(&g0)
	src := &gate{src: syn}
	vol := webaudio.NewVolume(src)
	asyn := engine.NewSynth(derive(cur))
	aud := &auditioner{syn: asyn, vol: webaudio.NewVolume(asyn)}
	go aud.open()

	var player atomic.Pointer[webaudio.Player]
	go func() {
		// A shorter queue than webaudio's default: an edit is heard the next
		// time the playhead passes it, and every millisecond queued is a
		// millisecond the edit trails the playhead.
		p, err := webaudio.Open(vol, webaudio.Options{SampleRate: engine.SampleRate, Queue: 200 * time.Millisecond})
		if err != nil {
			js.Global().Call("undertoneGridFailed", err.Error())
			return
		}
		player.Store(p)
		if !src.on.Load() {
			p.Pause()
		}
	}()
	debugoverlay.Show(syn, player.Load)

	var noteCursor uint64
	noteBuf := make([]engine.NoteEvent, 0, 256)
	// the lanes the page draws, by LayerNames index
	lanes := map[int]int{3: 0, 7: 1, 5: 2, engine.DrumsLayer: 3}

	// chain names setChain's grids, and is on while they are the ones playing, not setGrid's
	var chain gridchain.Names
	api := map[string]any{
		"setGrid": js.FuncOf(func(_ js.Value, a []js.Value) any {
			if g, ok := gridOf(a[0]); ok {
				syn.SetGrid(&g)
			}
			return nil
		}),
		"setChain": js.FuncOf(func(_ js.Value, a []js.Value) any {
			// the chain's grids, null for none, and the slot each came from
			t := &engine.Theme{Then: engine.ThenLoop}
			if a[0].Truthy() {
				for i := 0; i < a[0].Length(); i++ {
					g, ok := gridOf(a[0].Index(i))
					if !ok {
						return nil
					}
					t.Grids = append(t.Grids, g)
				}
			}
			if len(t.Grids) == 0 {
				if chain.Clear() {
					syn.PlayTheme(nil)
				}
				return nil
			}
			var ids []int
			if len(a) > 1 {
				for i := 0; i < a[1].Length(); i++ {
					ids = append(ids, a[1].Index(i).Int())
				}
			}
			pos, _ := syn.Position()
			// gridchain says why each: the engine keeps its place by number,
			// so new names wait for the next grid
			switch chain.Set(ids, pos.Pattern, syn.ThemePlaying(), src.on.Load()) {
			case gridchain.Restart:
				syn.PlayTheme(t)
			case gridchain.AtNextGrid:
				syn.ReviseTheme(t, engine.AtNextGrid)
			case gridchain.AtNextRow:
				syn.ReviseTheme(t, engine.AtNextRow)
			}
			return nil
		}),
		"setParams": js.FuncOf(func(_ js.Value, a []js.Value) any {
			if json.Unmarshal([]byte(a[0].String()), &cur) == nil {
				syn.SetParameters(derive(cur), engine.AtOnce)
				aud.syn.SetParameters(derive(cur), engine.AtOnce)
			}
			return nil
		}),
		"seedGrid": js.FuncOf(func(_ js.Value, a []js.Value) any {
			p := derive(cur)
			p.Seed = uint64(a[0].Int())
			return gridJS(engine.SeedGrid(p))
		}),
		// grooves() lists the groove library; grooveDrums(name, seed) is that
		// groove written out as SeedGrid writes a mood's, chances drawn from
		// the seed and polymetric lanes kept.
		"grooves": js.FuncOf(func(js.Value, []js.Value) any {
			b, _ := json.Marshal(engine.GrooveNames())
			return string(b)
		}),
		"grooveDrums": js.FuncOf(func(_ js.Value, a []js.Value) any {
			p := derive(cur)
			p.Groove, p.Seed = a[0].String(), uint64(a[1].Int())
			b, _ := json.Marshal(engine.SeedGrid(p).Drums)
			return string(b)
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
		"restart": js.FuncOf(func(js.Value, []js.Value) any {
			// While stopped the gate holds the synth still, so this waits
			// for the next play; what the output had queued is heard first.
			syn.Rewind()
			return nil
		}),
		"row": js.FuncOf(func(js.Value, []js.Value) any {
			p := player.Load()
			if p == nil || !src.on.Load() {
				return -1
			}
			// what is heard now: rendered minus what is still queued
			heard := syn.Frames() - int64(p.Queued().Seconds()*engine.SampleRate)
			return syn.RowAt(heard)
		}),
		// Spike: where the arc is as of the last pattern rendered, as JSON,
		// with that pattern's number and the slot of the chain it played
		// (-1 outside one). "" while stopped.
		"arc": js.FuncOf(func(js.Value, []js.Value) any {
			pos, ok := syn.Position()
			if !ok || !src.on.Load() {
				return ""
			}
			slot := -1
			if pos.Theme {
				slot = chain.At(pos.Pattern, pos.Grid)
			}
			b, _ := json.Marshal(struct {
				Pattern, Slot int
				engine.MotifState
			}{pos.Pattern, slot, syn.MotifTrace()})
			return string(b)
		}),
		"at": js.FuncOf(func(js.Value, []js.Value) any {
			p := player.Load()
			if p == nil || !src.on.Load() {
				return []any{-1, -1, 0}
			}
			pos, ok := syn.PositionAt(syn.Frames() - int64(p.Queued().Seconds()*engine.SampleRate))
			if !ok {
				return []any{-1, -1, 0}
			}
			if !pos.Theme {
				return []any{pos.Row, -1, pos.Run}
			}
			// the name in effect at the row heard, which trails the rendering
			return []any{pos.Row, chain.At(pos.Pattern, pos.Grid), pos.Run}
		}),
		"levels": js.FuncOf(func(js.Value, []js.Value) any {
			l := syn.LayerLevels()
			// a muted layer still reports its level; a silenced lane's strip should lie flat
			if cur.Voice == voiceNone {
				l[3] = 0
			}
			if cur.Bass == voiceNone {
				l[7] = 0
			}
			// LayerNames order: lead 3, bass 7, pulse 5; then the bed's layers, for its strips: drone 0, fifth 1, pad 2, air 4
			return []any{l[3], l[7], l[5], l[engine.DrumsLayer], syn.EchoLevel(), l[0], l[1], l[2], l[4]}
		}),
		"onsets": js.FuncOf(func(js.Value, []js.Value) any {
			var evs []engine.NoteEvent
			evs, noteCursor, _ = syn.NoteEvents(noteCursor, noteBuf[:0])
			out := []any{0, 0, 0, 0}
			// drum sixteenths struck, as lane and sixteenth of the pattern:
			// the page lights a step that played
			var struck []any
			// notes struck on the lead, bass and pulse, as lane, row, degree and
			// octaves off the lane's rows: the page draws what the generator plays
			// on a lane handed to it. A note on no degree of the scale is left out.
			var played []any
			var p engine.Params
			var lead, bass int
			based := false
			from := syn.RunStart()
			for _, e := range evs {
				if k, ok := lanes[e.Layer]; ok && k < 3 && e.Kind != engine.DrumOn && e.Kind != engine.DrumOff && e.Pattern*16+e.Row >= from {
					if !based {
						p = derive(cur)
						lead, bass = engine.GridBases(p)
						based = true
					}
					if k == 2 {
						played = append(played, k, e.Row, 1, 0)
					} else if d, oct, ok := degreeOf(p, []int{lead, bass}[k], e.Note); ok {
						played = append(played, k, e.Row, d, oct)
					}
				}
				// a hit from before the run began (a restart, or a new run, since the
				// last poll) belongs to a run the page no longer draws: patterns only
				// count up, so it is one that comes before RunStart
				if (e.Kind == engine.DrumOn || e.Kind == engine.DrumOff) && e.Pattern*16+e.Row >= from {
					six := 2 * e.Row
					if e.Kind == engine.DrumOff {
						six++
					}
					struck = append(struck, e.Lane, six)
				}
				if k, ok := lanes[e.Layer]; ok && !(k == 0 && cur.Voice == voiceNone) && !(k == 1 && cur.Bass == voiceNone) {
					out[k] = out[k].(int) + 1
				}
			}
			return append(out, struck, played)
		}),
		"queued": js.FuncOf(func(js.Value, []js.Value) any {
			if p := player.Load(); p != nil {
				return float64(p.Queued()) / float64(time.Millisecond)
			}
			return 0
		}),
		"audition": js.FuncOf(func(_ js.Value, a []js.Value) any {
			if g, ok := gridOf(a[0]); ok {
				aud.play(g)
			}
			return nil
		}),
		"key": js.FuncOf(func(js.Value, []js.Value) any { return keyJSON(derive(cur)) }),
		// The engine's moods, so the page's list cannot fall behind the
		// engine's as it once did, and ruins, the dungeon's shallowest level,
		// which the grid offers as a mood of its own.
		"moods": js.FuncOf(func(js.Value, []js.Value) any {
			var names []string
			for _, n := range engine.MoodNames() {
				names = append(names, n)
				if n == "dungeon" {
					names = append(names, "ruins")
				}
			}
			b, _ := json.Marshal(names)
			return string(b)
		}),
		// setVolume sets the listening volume, 0..1, of the pattern and the
		// auditions alike
		"setVolume": js.FuncOf(func(_ js.Value, a []js.Value) any {
			vol.Set(a[0].Float())
			aud.vol.Set(a[0].Float())
			return nil
		}),
		// The engine mood and level the current mood plays, for a link to a
		// page that takes them (the studio's #theme=).
		"moodLevel": js.FuncOf(func(js.Value, []js.Value) any {
			m, l := moodLevel(cur.Mood)
			b, _ := json.Marshal(map[string]any{"mood": m, "level": l})
			return string(b)
		}),
		// the mood's own busyness, what a busy left unset plays at
		// the mood's own arc dials, as JSON, "" for a mood with no temperament
		"moodArc": js.FuncOf(func(js.Value, []js.Value) any {
			mood, _ := moodLevel(cur.Mood)
			t, ok := engine.TemperamentFor(mood)
			if !ok {
				return ""
			}
			b, _ := json.Marshal(map[string]any{"restless": t.Memory.Restlessness, "leap": t.Memory.Leap, "drift": t.Memory.ReturnDrift, "churn": t.Memory.CycleChurn, "breaks": t.Phrasing.BreakChance, "phrase": t.Phrasing.PhraseMax})
			return string(b)
		}),
		"moodBusy": js.FuncOf(func(js.Value, []js.Value) any { c := cur; c.Busy = nil; return derive(c).DrumBusy }),
		"moodBpm":  js.FuncOf(func(js.Value, []js.Value) any { c := cur; c.BPM = 0; return derive(c).BPM }),
		"initial":  gridJS(g0),
	}
	if extraAPI != nil {
		extraAPI(api)
	}
	js.Global().Set("undertoneGrid", js.ValueOf(api))
	js.Global().Call("undertoneGridReady")
	select {}
}

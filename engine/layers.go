package engine

import (
	"maps"
	"slices"
	"strings"
)

// The generator's layers as data (docs/layers.md, slice 2): each layer is a
// table entry of steps, and drawLayers runs the table. The table here is the
// built-in six, written from the rules drawPattern used to spell out in Go,
// and it must draw and play exactly what they did; the pattern golden
// (patterns_golden_test.go) holds it to that. Nothing here is public yet.
//
// What the shape keeps from the code it replaces:
//
//   - layers run in slot order, and a layer's steps in the order written,
//     not by row: the pulse draws its fills (rows 4, 12) before its accents
//     (rows 6, 14);
//   - whether a step draws is fixed by how it is written (draws), never by
//     the value its chance comes to: a chance of 1 or more still draws;
//   - a guard that fails skips its layer or step whole, draws included, and
//     is checked before the step's chance;
//   - numbers a host may set are read from Params as the pattern is drawn
//     (knobs), so settings sent after a derivation still win;
//   - the pulse's gain keeps its own Go expression: written as separate
//     steps, 0.35 + 0.45×gain could round differently where Go fuses it
//     into a multiply-add (arm64).
//
// Knobs and palette slots are names read through a switch, not funcs: a
// Params handed to an indirect call escapes, and drawPattern's copy would
// then be allocated on the audio thread every pattern.

// knob names one of a layer's numbers in the parameters.
type knob uint8

const (
	noKnob knob = iota
	knobDroneGain
	knobFifthGain
	knobPadDensity
	knobLeadDensity
	knobAirGain
	knobPulseGain
	// knobPulseLevel and knobAccentChance keep drawPattern's own expressions
	knobPulseLevel
	knobAccentChance
)

func (k knob) of(p *Params) float64 {
	switch k {
	case knobDroneGain:
		return p.DroneGain
	case knobFifthGain:
		return p.FifthGain
	case knobPadDensity:
		return p.PadDensity
	case knobLeadDensity:
		return p.LeadDensity
	case knobAirGain:
		return p.AirGain
	case knobPulseGain:
		return p.PulseGain
	case knobPulseLevel:
		return 0.35 + 0.45*p.PulseGain
	case knobAccentChance:
		return (p.PulseGain - 0.7) * 2
	}
	return 0
}

// semisKnob names an interval in the parameters, in semitones.
type semisKnob uint8

const (
	noSemis semisKnob = iota
	semisFifthOffset
)

func (k semisKnob) of(p *Params) int {
	if k == semisFifthOffset {
		return p.FifthOffset
	}
	return 0
}

// slot names the palette's patch a layer plays.
type slot uint8

const (
	slotDrone slot = iota
	slotFifth
	slotPad
	slotLead
	slotAir
	slotPulse
)

func (s slot) of(pl *Palette) Patch {
	switch s {
	case slotDrone:
		return pl.Drone
	case slotFifth:
		return pl.Fifth
	case slotPad:
		return pl.Pad
	case slotLead:
		return pl.Lead
	case slotAir:
		return pl.Air
	}
	return pl.Pulse
}

// curve is an arrangement's own knob: base + level×Level + tension×Tension,
// clamped to lo..hi. The arrangement holds its curves for as long as it
// lives, so a value points at one without copying it.
type curve struct {
	name                         string
	base, level, tension, lo, hi float64
}

func (c *curve) of(p *Params) float64 {
	// float64() rounds each product, so arm64 cannot fuse a multiply-add
	// that amd64 does not: a curve sounds the same on both
	return max(c.lo, min(c.hi, c.base+float64(c.level*p.Level)+float64(c.tension*p.Tension)))
}

// value is a constant, or a knob or a curve when one is named.
type value struct {
	c    float64
	knob knob
	cv   *curve
}

func (v value) at(p *Params) float64 {
	switch {
	case v.cv != nil:
		return v.cv.of(p)
	case v.knob != noKnob:
		return v.knob.of(p)
	}
	return v.c
}

// guard passes when its knob or curve is above its threshold, or always
// without one.
type guard struct {
	knob  knob
	above float64
	cv    *curve
}

func (g guard) pass(p *Params) bool {
	switch {
	case g.cv != nil:
		return g.cv.of(p) > g.above
	case g.knob != noKnob:
		return g.knob.of(p) > g.above
	}
	return true
}

type pitchKind uint8

const (
	// pitchChord is the pattern's chord plus semis, and plus semisKnob's
	// semitones when one is named.
	pitchChord pitchKind = iota
	// pitchNote is a fixed MIDI note that ignores the harmony.
	pitchNote
	// pitchRoot is the key's root plus semis: a pedal that stays put while
	// the chords move over it.
	pitchRoot
	// pitchStrike is one of tones scale tones, drawn, as a strike of the
	// pad's line; voicing turns it into a note (lines.voice).
	pitchStrike
	// pitchWalk is the lead's line: a start drawn in the scale's second
	// octave, then on every row that sounds a move of -2..+2 scale steps,
	// kept between the scale's fourth tone and the fourth tone two octaves
	// up. Voicing turns it into notes.
	pitchWalk
	// pitchDegree is a degree of the scale counted from the chord's root, as
	// the lead's line is, plus semis: one of degs, drawn when there are
	// several. Only arrangements write it (ArrangementSpec).
	pitchDegree
)

// maxDegrees bounds a pitchDegree's choices, so a step holds them in place.
const maxDegrees = 8

type pitch struct {
	kind      pitchKind
	semis     int
	semisKnob semisKnob
	note      int
	tones     int
	degs      [maxDegrees]int8
	ndeg      uint8
}

// step is one strike of a layer. A pitchWalk step covers every row itself.
type step struct {
	row    int
	on     guard
	draws  bool // whether a chance is drawn; chance is read only then
	chance value
	pitch  pitch
	gate   int
	gain   float64 // times the layer's gain
}

// layer is one of the generator's slots and the steps it plays.
type layer struct {
	track int
	on    guard
	every int // plays only on patterns that are a multiple of every, if set
	gain  value
	patch slot
	// needsLead keeps the layer's draws but not its notes when the mood has
	// no lead instrument: the lead still walks, so the layers after it draw
	// the same numbers.
	needsLead bool
	steps     []step
}

// audible guards a layer on its gain: one at or below 0.01 is not worth a
// voice (aurora has no drone).
func audible(k knob) guard { return guard{knob: k, above: 0.01} }

func pulseStep(row int, chance value, draws bool, on guard, semis int, gain float64) step {
	return step{row: row, on: on, draws: draws, chance: chance,
		pitch: pitch{kind: pitchChord, semis: semis}, gate: 1, gain: gain}
}

// builtinLayers are the generator's six, as drawPattern's code had them.
var builtinLayers = [...]layer{
	{track: 0, on: audible(knobDroneGain), gain: value{knob: knobDroneGain}, patch: slotDrone,
		steps: []step{{row: 0, pitch: pitch{kind: pitchChord, semis: -12}, gate: rows, gain: 1}}},
	// the pad's patch (a sine pair), not the drone's saw: the fifth should
	// thicken with depth, not brighten
	{track: trackFifth, on: audible(knobFifthGain), gain: value{knob: knobFifthGain}, patch: slotFifth,
		steps: []step{{row: 0, pitch: pitch{kind: pitchChord, semisKnob: semisFifthOffset}, gate: rows, gain: 1}}},
	// every other tone of the scale: a triad in seven tones, and in five the
	// open voicing pentatonic music uses
	{track: 2, patch: slotPad,
		steps: []step{
			{row: 0, draws: true, chance: value{knob: knobPadDensity}, pitch: pitch{kind: pitchStrike, tones: 3}, gate: 6},
			{row: 8, draws: true, chance: value{knob: knobPadDensity}, pitch: pitch{kind: pitchStrike, tones: 3}, gate: 6},
		}},
	{track: trackLead, patch: slotLead, needsLead: true,
		steps: []step{{draws: true, chance: value{knob: knobLeadDensity}, pitch: pitch{kind: pitchWalk}}}},
	{track: 4, every: 2, gain: value{knob: knobAirGain}, patch: slotAir,
		steps: []step{{row: 0, pitch: pitch{kind: pitchNote, note: 45}, gate: 10, gain: 1}}},
	// a heartbeat on rows 0 and 8, fills as tension rises, accents past 0.7;
	// below its guard it draws nothing, so tension 0 leaves the stream alone
	{track: trackPulse, on: audible(knobPulseGain), gain: value{knob: knobPulseLevel}, patch: slotPulse,
		steps: []step{
			pulseStep(0, value{}, false, guard{}, -24, 1),
			pulseStep(8, value{}, false, guard{}, -24, 1),
			pulseStep(4, value{knob: knobPulseGain}, true, guard{}, -24, 0.8),
			pulseStep(12, value{knob: knobPulseGain}, true, guard{}, -24, 0.8),
			pulseStep(6, value{knob: knobAccentChance}, true, guard{knob: knobPulseGain, above: 0.7}, -12, 0.5),
			pulseStep(14, value{knob: knobAccentChance}, true, guard{knob: knobPulseGain, above: 0.7}, -12, 0.5),
		}},
}

// arrangement is a layer table, one layer per slot, and which slots
// replace the built-in six's.
type arrangement struct {
	ls       [len(builtinLayers)]layer
	replaced [len(builtinLayers)]bool
	curves   []curve // its own knobs, which its layers' values point into
}

var builtinArrangement = arrangement{ls: builtinLayers}

// drawLayers runs a's layers for pattern pat on chord, drawing from r, into
// out's tracks and l's lines.
//
// A replaced slot's built-in layer still draws from r, into scratch nobody
// hears, as a muted layer still plays: the layers after it then draw the
// numbers they draw without the arrangement, so a slot the arrangement keeps
// plays what the mood plays. The replacement draws from a stream of its own,
// keyed by seed, pattern and slot.
func drawLayers(a *arrangement, p *Params, r *rng, pat, chord int, out *[nTracks][rows]trackRow, l *lines) {
	for i := range a.ls {
		if !a.replaced[i] {
			drawLayer(&a.ls[i], p, r, pat, chord, out, l)
			continue
		}
		var scratchOut [nTracks][rows]trackRow
		var scratchLines lines
		drawLayer(&builtinLayers[i], p, r, pat, chord, &scratchOut, &scratchLines)
		own := rng{p.Seed ^ uint64(pat)*0x9e3779b97f4a7c15 ^ uint64(i+1)*0xbf58476d1ce4e5b9 | 1}
		drawLayer(&a.ls[i], p, &own, pat, chord, out, l)
	}
}

// drawLayer runs one layer.
func drawLayer(ly *layer, p *Params, r *rng, pat, chord int, out *[nTracks][rows]trackRow, l *lines) {
	if !ly.on.pass(p) || ly.every > 1 && pat%ly.every != 0 {
		return
	}
	g := ly.gain.at(p)
	patch := ly.patch.of(&p.Palette)
	strike := 0
	for j := range ly.steps {
		st := &ly.steps[j]
		if !st.on.pass(p) {
			continue
		}
		switch st.pitch.kind {
		case pitchStrike:
			l.pad.row[strike], l.pad.gate[strike], l.pad.tones[strike] = int8(st.row), int8(st.gate), int8(st.pitch.tones)
			if !st.draws || r.f() < st.chance.at(p) {
				l.pad.on[strike], l.pad.voice[strike] = true, int8(r.n(st.pitch.tones))
			}
			strike++
			l.pad.n = int8(strike)
		case pitchWalk:
			n := len(p.Scale)
			deg := n + r.n(n)
			for row := range rows {
				if !st.draws || r.f() < st.chance.at(p) {
					deg += r.n(5) - 2
					deg = max(3, min(deg, 2*n+3))
					l.lead.on[row], l.lead.deg[row] = true, int8(deg)
				}
			}
		default:
			if st.draws && !(r.f() < st.chance.at(p)) {
				continue
			}
			note := st.pitch.note
			switch st.pitch.kind {
			case pitchChord:
				note = chord + st.pitch.semis + st.pitch.semisKnob.of(p)
			case pitchRoot:
				note = p.Root + st.pitch.semis
			case pitchDegree:
				// the pick is drawn after the chance, and only among several
				d := st.pitch.degs[0]
				if st.pitch.ndeg > 1 {
					d = st.pitch.degs[r.n(int(st.pitch.ndeg))]
				}
				note = chord + scaleTone(p.Scale, int(d)) + st.pitch.semis
			}
			out[ly.track][st.row] = trackRow{note, g * st.gain, st.gate, patch}
		}
	}
	if ly.needsLead && p.LeadName == "" {
		switch ly.track {
		case trackLead:
			l.lead = leadLine{}
		case 2:
			l.pad = padLine{}
		default:
			out[ly.track] = [rows]trackRow{}
		}
	}
}

// builtinArrangements are the named layer tables undertone ships, beside
// those a game registers (RegisterArrangement). Each starts from the built-in
// six and replaces some slots; the rest are the built-ins.
var builtinArrangements = map[string]*arrangement{
	"flooded-ruins": withSlots(floodedRuins()),
	// the same, with the fifth turned into a quiet rub a whole tone above
	// the drone's pedal, held: murk where dungeon has an open fifth. Its
	// level follows the drone's, which it rubs against, not the fifth's,
	// which dungeon brings in only with depth (none at level 0). It plays on
	// the drone's patch: the fifth's sine pair this low is lost on a laptop
	// or phone speaker, where a saw's harmonics carry and beat
	"flooded-ruins-murk": withSlots(floodedRuins(map[int]layer{
		trackFifth: {track: trackFifth, on: audible(knobDroneGain), gain: value{knob: knobDroneGain}, patch: slotDrone,
			steps: []step{{row: 0, pitch: pitch{kind: pitchRoot, semis: -10}, gate: rows, gain: 0.45}}},
	})),
}

// floodedRuins is flooded-ruins' slots, with more laid over them.
func floodedRuins(more ...map[int]layer) map[int]layer {
	slots := map[int]layer{
		// the drone breathes on the key's root instead of holding the
		// chord's: a pedal the chords rub against, quieter than the mood's,
		// swelling twice a pattern and throbbing a third time past mid
		// tension
		0: {track: 0, on: audible(knobDroneGain), gain: value{knob: knobDroneGain}, patch: slotDrone,
			steps: []step{
				{row: 0, pitch: pitch{kind: pitchRoot, semis: -12}, gate: 7, gain: 0.7},
				{row: 8, pitch: pitch{kind: pitchRoot, semis: -12}, gate: 7, gain: 0.6},
				{row: 12, on: guard{knob: knobPulseGain, above: 0.5}, pitch: pitch{kind: pitchRoot, semis: -12}, gate: 3, gain: 0.4},
			}},
		// one chord tone held through the pattern: a long breath under it
		2: {track: 2, patch: slotPad,
			steps: []step{{row: 0, draws: true, chance: value{knob: knobPadDensity},
				pitch: pitch{kind: pitchStrike, tones: 3}, gate: rows}}},
		// the air follows the harmony, an octave up, entering late
		4: {track: 4, gain: value{knob: knobAirGain}, patch: slotAir,
			steps: []step{{row: 4, pitch: pitch{kind: pitchChord, semis: 12}, gate: 12, gain: 1}}},
		// an uneven heartbeat on 0, 5 and 11, with hits on 3, 8 and 14 as
		// the water (tension) rises and an accent on 13 past 0.7
		trackPulse: {track: trackPulse, on: audible(knobPulseGain), gain: value{knob: knobPulseLevel}, patch: slotPulse,
			steps: []step{
				pulseStep(0, value{}, false, guard{}, -24, 1),
				pulseStep(5, value{}, false, guard{}, -24, 0.8),
				pulseStep(11, value{}, false, guard{}, -24, 0.9),
				pulseStep(3, value{knob: knobPulseGain}, true, guard{}, -24, 0.6),
				pulseStep(8, value{knob: knobPulseGain}, true, guard{}, -24, 0.6),
				pulseStep(14, value{knob: knobPulseGain}, true, guard{}, -24, 0.6),
				pulseStep(13, value{knob: knobAccentChance}, true, guard{knob: knobPulseGain, above: 0.7}, -12, 0.5),
			}},
	}
	for _, m := range more {
		maps.Copy(slots, m)
	}
	return slots
}

// withSlots is the built-in six with the given slots replaced.
func withSlots(over map[int]layer) *arrangement {
	a := builtinArrangement
	for i, l := range over {
		a.ls[i], a.replaced[i] = l, true
	}
	return &a
}

// arrangement is the name of the table p plays: the host's pick, or else the
// mood's own.
func (p *Params) arrangement() string {
	if p.Arrangement != "" {
		return p.Arrangement
	}
	return p.MoodArrangement
}

// arrangementFor is the table name plays, built-in or registered; an
// unknown name plays the built-ins (Settings refuses one, so only a raw
// Params can carry it). It runs on the audio thread: no lock, no allocation.
func arrangementFor(name string) *arrangement {
	if name == "" {
		return &builtinArrangement
	}
	if a, ok := builtinArrangements[name]; ok {
		return a
	}
	if r, ok := registeredArrangement(name); ok {
		return r.a
	}
	return &builtinArrangement
}

// ArrangementLayers names the layers arrangement name replaces, as
// LayerNames names them, in layer order; ok is false for an unknown name.
// Experimental, as Params.Arrangement is.
func ArrangementLayers(name string) (names []string, ok bool) {
	a := arrangementFor(name)
	if name == "" || a == &builtinArrangement {
		return nil, false
	}
	var set Layers
	for i, r := range a.replaced {
		if r {
			set |= 1 << trackLayer[a.ls[i].track]
		}
	}
	all := LayerNames()
	for l := range NumLayers {
		if set&(1<<l) != 0 {
			names = append(names, all[l])
		}
	}
	return names, true
}

// ArrangementNames lists the named arrangements, built-in and registered,
// sorted; "" (the built-in six) is not among them. Experimental, as
// Params.Arrangement is.
func ArrangementNames() []string {
	names := slices.Collect(maps.Keys(builtinArrangements))
	if cur := arrReg.Load(); cur != nil {
		for n := range *cur {
			// a mood's layers are the mood's to play, not a pick of their own
			if !strings.HasPrefix(n, moodLayersPrefix) {
				names = append(names, n)
			}
		}
	}
	slices.Sort(names)
	return names
}

package engine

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

// value is a constant, or a knob when one is named.
type value struct {
	c    float64
	knob knob
}

func (v value) at(p *Params) float64 {
	if v.knob != noKnob {
		return v.knob.of(p)
	}
	return v.c
}

// guard passes when its knob is above its threshold, or always without one.
type guard struct {
	knob  knob
	above float64
}

func (g guard) pass(p *Params) bool { return g.knob == noKnob || g.knob.of(p) > g.above }

type pitchKind uint8

const (
	// pitchChord is the pattern's chord plus semis, and plus semisKnob's
	// semitones when one is named.
	pitchChord pitchKind = iota
	// pitchNote is a fixed MIDI note that ignores the harmony.
	pitchNote
	// pitchStrike is one of tones scale tones, drawn, as a strike of the
	// pad's line; voicing turns it into a note (lines.voice).
	pitchStrike
	// pitchWalk is the lead's line: a start drawn in the scale's second
	// octave, then on every row that sounds a move of -2..+2 scale steps,
	// kept between the scale's fourth tone and the fourth tone two octaves
	// up. Voicing turns it into notes.
	pitchWalk
)

type pitch struct {
	kind      pitchKind
	semis     int
	semisKnob semisKnob
	note      int
	tones     int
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
func audible(k knob) guard { return guard{k, 0.01} }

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
			{row: 0, draws: true, chance: value{knob: knobPadDensity}, pitch: pitch{kind: pitchStrike, tones: 3}},
			{row: 8, draws: true, chance: value{knob: knobPadDensity}, pitch: pitch{kind: pitchStrike, tones: 3}},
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
			pulseStep(6, value{knob: knobAccentChance}, true, guard{knobPulseGain, 0.7}, -12, 0.5),
			pulseStep(14, value{knob: knobAccentChance}, true, guard{knobPulseGain, 0.7}, -12, 0.5),
		}},
}

// drawLayers runs the layers for pattern pat on chord, drawing from r, into
// out's tracks and l's lines.
func drawLayers(ls []layer, p *Params, r *rng, pat, chord int, out *[nTracks][rows]trackRow, l *lines) {
	for i := range ls {
		ly := &ls[i]
		if !ly.on.pass(p) || ly.every > 1 && pat%ly.every != 0 {
			continue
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
				if !st.draws || r.f() < st.chance.at(p) {
					l.pad.on[strike], l.pad.voice[strike] = true, int8(r.n(st.pitch.tones))
				}
				strike++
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
				if st.pitch.kind == pitchChord {
					note = chord + st.pitch.semis + st.pitch.semisKnob.of(p)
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
}

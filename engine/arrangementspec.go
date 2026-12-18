package engine

import (
	"fmt"
	"hash/fnv"
	"maps"
	"slices"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
)

// ArrangementSpec is an arrangement as data: the layers it replaces, each as
// the steps it plays (docs/layers.md). A slot it leaves nil plays the
// built-in layer. RegisterArrangement makes one a Params can name, as
// RegisterPalette does a palette. Experimental, as Params.Arrangement is:
// the shape may change while the first arrangements are written.
//
// The lead is not among the slots: its line is a walk with memory of its
// own, which no step can stand in for yet.
type ArrangementSpec struct {
	Name                          string
	Drone, Fifth, Pad, Air, Pulse *LayerSpec
	// Knobs are the arrangement's own, by name, which its layers may name
	// wherever they name a knob (Level, ChanceKnob, When). A knob follows
	// where the game stands (Params.Level, Tension) on a curve of its own,
	// so a layer can answer tension in its own way rather than borrow a
	// mood's curve for another layer.
	Knobs map[string]KnobSpec
}

// KnobSpec is a knob's curve: Base + Level×level + Tension×tension, clamped
// to Lo..Hi. A gain or a chance it feeds wants Lo 0 and Hi 1 at most; Hi
// above 1 lets a gain go louder than a mood's levels reach.
type KnobSpec struct {
	Base, Level, Tension, Lo, Hi float64
}

// LayerSpec is one slot's replacement. Level, Patch and Every left zero keep
// the slot's own; the pad takes none of them, since its strikes are voiced
// on the pad's patch and level whatever the layer says (lines.voice).
type LayerSpec struct {
	// Level names the knob the layer's gain follows, which also silences
	// the layer at or below 0.01, as the built-in drone's does: "drone-gain"
	// lets a fifth rub at the drone's level instead of its own.
	Level string
	// Patch names the palette slot whose patch the layer plays: "drone",
	// "fifth", "pad", "lead", "air" or "pulse".
	Patch string
	// Every plays the layer only on patterns that are a multiple of it: 1
	// for every pattern (the built-in air plays every other).
	Every int
	Steps []StepSpec
}

// StepSpec is one strike of a layer: on Row, for Gate rows, at Gain times
// the layer's gain. Drawn, with Chance or ChanceKnob, makes it drawn: it
// plays when a draw from the layer's own stream falls below the chance, so a
// chance of 0 never plays. Whether a step draws is fixed by Drawn, never by
// the chance's value (layers.go). When names a knob that
// must be above Above for the step to play at all.
type StepSpec struct {
	Row, Gate  int
	Gain       float64
	Drawn      bool
	Chance     float64
	ChanceKnob string
	When       string
	Above      float64
	Pitch      PitchSpec
}

// PitchSpec says where a step's note comes from. From is "chord" (the
// pattern's chord plus Semis, plus SemisKnob's semitones if named), "root"
// (the key's root plus Semis: a pedal the chords move over), "note" (Note,
// a fixed MIDI note), "degree" (a degree of the scale counted from the
// chord's root, as the lead's line is: 0 the root, 2 a third in seven tones;
// one of Degrees, drawn when there are several; Semis a whole number of
// octaves) or "strike" (one of Tones chord tones, drawn: the pad only).
type PitchSpec struct {
	From      string
	Semis     int
	SemisKnob string
	Note      int
	Tones     int
	Degrees   []int
}

// The knobs a spec may name, as layers.go reads them from Params.
var knobNames = map[string]knob{
	"drone-gain": knobDroneGain, "fifth-gain": knobFifthGain,
	"pad-density": knobPadDensity, "lead-density": knobLeadDensity,
	"air-gain": knobAirGain, "pulse-gain": knobPulseGain,
	// the pulse's level (0.35 + 0.45 × pulse gain) and its accents' chance
	// ((pulse gain − 0.7) × 2), as the built-in pulse has them
	"pulse-level": knobPulseLevel, "accent-chance": knobAccentChance,
}

var slotNames = map[string]slot{
	"drone": slotDrone, "fifth": slotFifth, "pad": slotPad,
	"lead": slotLead, "air": slotAir, "pulse": slotPulse,
}

// Bounds: an arrangement is data a game or a player writes, checked before
// the audio thread draws it.
const (
	maxSteps    = 32
	maxStepGain = 4
	maxSemis    = 48
	// a strike voices chord tone 2×k of the scale, so three is the most a
	// five-tone scale can hold
	maxStrikeTones = 3
	// A degree pitch stays within maxSemis of the chord, as the other pitches
	// do, in any scale: a scale has five tones at least (Params' check), so
	// degree ±10 is two octaves at most, and the octave moves two more.
	maxDegree, maxOctave = 10, 2
	// a knob's terms and its clamp: enough for a gain of 0..4 from any level
	maxKnobs, maxKnobTerm = 8, 4
)

func nameOf[T comparable](m map[string]T, v T) string {
	for k, x := range m {
		if x == v {
			return k
		}
	}
	return ""
}

// slots pairs the spec's fields with the table's slot indexes.
func (s *ArrangementSpec) slots() [5]struct {
	i    int
	name string
	l    **LayerSpec
} {
	return [5]struct {
		i    int
		name string
		l    **LayerSpec
	}{{0, "drone", &s.Drone}, {trackFifth, "fifth", &s.Fifth}, {2, "pad", &s.Pad}, {4, "air", &s.Air}, {trackPulse, "pulse", &s.Pulse}}
}

// build checks the spec and makes its table.
func (s ArrangementSpec) build() (*arrangement, error) {
	if s.Name == "" {
		return nil, fmt.Errorf("an arrangement needs a name")
	}
	// a settings map names it :arrangement/<name>, which holds one slash
	if !validName(s.Name) {
		return nil, fmt.Errorf("arrangement name %q: use letters, digits, - and _", s.Name)
	}
	if s.Name == "none" {
		return nil, fmt.Errorf(`"none" is the arrangement setting's name for the built-in six; register yours under a name of its own`)
	}
	if _, ok := builtinArrangements[s.Name]; ok {
		return nil, fmt.Errorf("%q is a built-in arrangement; register yours under a name of its own", s.Name)
	}
	if strings.HasPrefix(s.Name, moodLayersPrefix) {
		return nil, fmt.Errorf("names starting %q are kept for moods' own layers", moodLayersPrefix)
	}
	a := builtinArrangement
	k, err := s.knobs()
	if err != nil {
		return nil, err
	}
	a.curves = k.curves
	replaced := false
	for _, sl := range s.slots() {
		ls := *sl.l
		if ls == nil {
			continue
		}
		ly, err := ls.build(sl.i, k)
		if err != nil {
			return nil, fmt.Errorf(":slot/%s: %w", sl.name, err)
		}
		a.ls[sl.i], a.replaced[sl.i] = ly, true
		replaced = true
	}
	if !replaced {
		return nil, fmt.Errorf("an arrangement replaces at least one of :drone :fifth :pad :air :pulse")
	}
	return &a, nil
}

// knobSet is what a spec's knob names resolve to: the engine's own, read from
// Params, or the spec's curves.
type knobSet struct {
	curves []curve
}

// knobs checks the spec's knobs and makes their curves, in name order.
func (s ArrangementSpec) knobs() (knobSet, error) {
	if len(s.Knobs) > maxKnobs {
		return knobSet{}, fmt.Errorf("want %d knobs at most, got %d", maxKnobs, len(s.Knobs))
	}
	var k knobSet // nil curves without knobs, as the built-in tables have
	if len(s.Knobs) > 0 {
		k.curves = make([]curve, 0, len(s.Knobs))
	}
	for _, n := range slices.Sorted(maps.Keys(s.Knobs)) {
		ks := s.Knobs[n]
		if n == "" {
			return k, fmt.Errorf("a knob needs a name")
		}
		if !validName(n) {
			// a layer names it :knob/<name>, which holds one slash
			return k, fmt.Errorf("knob name %q: use letters, digits, - and _", n)
		}
		if _, ok := knobNames[n]; ok {
			return k, fmt.Errorf("knob %q is the engine's; name yours something else", n)
		}
		for _, t := range []struct {
			k string
			v float64
		}{{"base", ks.Base}, {"level", ks.Level}, {"tension", ks.Tension}} {
			if !(t.v >= -maxKnobTerm && t.v <= maxKnobTerm) {
				return k, fmt.Errorf("knob %q: :%s %g is out of -%d..%d", n, t.k, t.v, maxKnobTerm, maxKnobTerm)
			}
		}
		if !(ks.Lo >= 0 && ks.Lo < ks.Hi && ks.Hi <= maxKnobTerm) {
			return k, fmt.Errorf("knob %q: want 0 <= :lo < :hi <= %d, got %g and %g", n, maxKnobTerm, ks.Lo, ks.Hi)
		}
		k.curves = append(k.curves, curve{name: n, base: ks.Base, level: ks.Level, tension: ks.Tension, lo: ks.Lo, hi: ks.Hi})
	}
	return k, nil
}

// value is the knob named n as a layer reads it. The curves are the
// arrangement's own from here, so a pointer into them stays put.
func (k knobSet) value(n string) (value, bool) {
	if kn, ok := knobNames[n]; ok {
		return value{knob: kn}, true
	}
	for i := range k.curves {
		if k.curves[i].name == n {
			return value{cv: &k.curves[i]}, true
		}
	}
	return value{}, false
}

// list names the knobs a spec may name, as EDN writes them.
func (k knobSet) list() string {
	names := slices.Collect(maps.Keys(knobNames))
	for _, c := range k.curves {
		names = append(names, c.name)
	}
	slices.Sort(names)
	for i := range names {
		names[i] = ":knob/" + names[i]
	}
	return strings.Join(names, " ")
}

func (ls *LayerSpec) build(i int, k knobSet) (layer, error) {
	ly := builtinLayers[i]
	ly.steps = nil
	pad := i == 2
	if pad && (ls.Level != "" || ls.Patch != "" || ls.Every != 0) {
		return ly, fmt.Errorf("the pad takes no :level, :patch or :every: its strikes are voiced on the pad's patch and level")
	}
	if ls.Level != "" {
		v, ok := k.value(ls.Level)
		if !ok {
			return ly, fmt.Errorf(":level :knob/%s is not a knob (%s)", ls.Level, k.list())
		}
		ly.on, ly.gain = guard{knob: v.knob, above: 0.01, cv: v.cv}, v
		if v.knob == knobPulseLevel {
			// the level is 0.35 at least, so it would never fall silent:
			// guard on the gain under it, as the built-in pulse does
			ly.on = audible(knobPulseGain)
		}
	}
	if ls.Patch != "" {
		p, ok := slotNames[ls.Patch]
		if !ok {
			return ly, fmt.Errorf(":sound :sound/%s is not a palette slot (:sound/drone :sound/fifth :sound/pad :sound/lead :sound/air :sound/pulse)", ls.Patch)
		}
		ly.patch = p
	}
	switch {
	case ls.Every < 0 || ls.Every > 16:
		return ly, fmt.Errorf(":every %d is out of 1..16", ls.Every)
	case ls.Every == 1:
		ly.every = 0
	case ls.Every > 1:
		ly.every = ls.Every
	}
	if len(ls.Steps) == 0 || len(ls.Steps) > maxSteps {
		return ly, fmt.Errorf("want 1 to %d steps, got %d", maxSteps, len(ls.Steps))
	}
	if pad && len(ls.Steps) > 2 {
		return ly, fmt.Errorf("the pad strikes at most twice a pattern, got %d steps", len(ls.Steps))
	}
	for j, ss := range ls.Steps {
		st, err := ss.build(pad, k)
		if err != nil {
			return ly, fmt.Errorf("step %d: %w", j, err)
		}
		if pad && j == 1 && st.row == ly.steps[0].row {
			return ly, fmt.Errorf("step 1: the pad's two strikes need rows of their own")
		}
		ly.steps = append(ly.steps, st)
	}
	return ly, nil
}

func (ss StepSpec) build(pad bool, k knobSet) (step, error) {
	var st step
	if ss.Row < 0 || ss.Row >= rows {
		return st, fmt.Errorf(":row %d is out of 0..15", ss.Row)
	}
	if ss.Gate < 1 || ss.Gate > rows {
		return st, fmt.Errorf(":gate %d is out of 1..16", ss.Gate)
	}
	st.row, st.gate = ss.Row, ss.Gate
	switch {
	case ss.ChanceKnob != "":
		if !ss.Drawn {
			return st, fmt.Errorf("a chance knob on a step not Drawn")
		}
		v, ok := k.value(ss.ChanceKnob)
		if !ok {
			return st, fmt.Errorf(":chance :knob/%s is not a knob (%s)", ss.ChanceKnob, k.list())
		}
		st.draws, st.chance = true, v
	case !ss.Drawn && ss.Chance != 0:
		return st, fmt.Errorf("a chance of %g on a step not Drawn", ss.Chance)
	case ss.Chance < 0 || ss.Chance > 1:
		return st, fmt.Errorf(":chance %g is out of 0..1", ss.Chance)
	case ss.Drawn:
		st.draws, st.chance = true, value{c: ss.Chance}
	}
	if ss.When != "" {
		v, ok := k.value(ss.When)
		if !ok {
			return st, fmt.Errorf(":when :knob/%s is not a knob (%s)", ss.When, k.list())
		}
		if ss.Above < -1 || ss.Above > 2 {
			return st, fmt.Errorf(":when's threshold %g is out of -1..2", ss.Above)
		}
		st.on = guard{knob: v.knob, above: ss.Above, cv: v.cv}
	}
	p := ss.Pitch
	strike := p.From == "strike"
	if pad != strike {
		if pad {
			return st, fmt.Errorf("the pad's steps strike chord tones: want {:strike n}")
		}
		return st, fmt.Errorf("only the pad strikes")
	}
	if pad {
		if ss.Gain != 0 || ss.When != "" {
			return st, fmt.Errorf("a pad strike takes no :gain or :when: the pad voices it at its own level")
		}
		if p.Tones < 1 || p.Tones > maxStrikeTones {
			return st, fmt.Errorf(":strike %d is out of 1..%d chord tones", p.Tones, maxStrikeTones)
		}
		st.pitch = pitch{kind: pitchStrike, tones: p.Tones}
		return st, nil
	}
	if !(ss.Gain > 0 && ss.Gain <= maxStepGain) {
		return st, fmt.Errorf(":gain %g is out of 0..%d (above 0)", ss.Gain, maxStepGain)
	}
	st.gain = ss.Gain
	if p.Semis < -maxSemis || p.Semis > maxSemis {
		return st, fmt.Errorf("%d semitones is out of -%d..%d", p.Semis, maxSemis, maxSemis)
	}
	switch p.From {
	case "chord":
		st.pitch = pitch{kind: pitchChord, semis: p.Semis}
		switch p.SemisKnob {
		case "":
		case "fifth-offset":
			st.pitch.semisKnob = semisFifthOffset
		default:
			return st, fmt.Errorf(":knob/%s is not an interval knob (:knob/fifth-offset)", p.SemisKnob)
		}
	case "root":
		st.pitch = pitch{kind: pitchRoot, semis: p.Semis}
	case "note":
		// 0 is not a note here: a row's note of 0 is a row with none
		if p.Note < 1 || p.Note > 127 {
			return st, fmt.Errorf(":note %d is out of 1..127", p.Note)
		}
		st.pitch = pitch{kind: pitchNote, note: p.Note}
	case "degree":
		if len(p.Degrees) == 0 || len(p.Degrees) > maxDegrees {
			return st, fmt.Errorf(":degree wants 1 to %d degrees, got %d", maxDegrees, len(p.Degrees))
		}
		if p.Semis%12 != 0 {
			return st, fmt.Errorf("a :degree pitch moves by whole octaves, got %d semitones", p.Semis)
		}
		if o := p.Semis / 12; o < -maxOctave || o > maxOctave {
			return st, fmt.Errorf(":octave %d is out of -%d..%d", o, maxOctave, maxOctave)
		}
		st.pitch = pitch{kind: pitchDegree, semis: p.Semis, ndeg: uint8(len(p.Degrees))}
		for i, dg := range p.Degrees {
			if dg < -maxDegree || dg > maxDegree {
				return st, fmt.Errorf(":degree %d is out of -%d..%d", dg, maxDegree, maxDegree)
			}
			st.pitch.degs[i] = int8(dg)
		}
	default:
		return st, fmt.Errorf("want a pitch {:chord n}, {:root n}, {:note n}, {:degree n} or {:strike n}, got %q", p.From)
	}
	if p.From != "chord" && p.SemisKnob != "" {
		return st, fmt.Errorf("only a :chord pitch takes an interval knob")
	}
	return st, nil
}

// specOf writes a table back as a spec: what ArrangementSpecByName returns
// for a built-in one.
func specOf(name string, a *arrangement) ArrangementSpec {
	s := ArrangementSpec{Name: name}
	for _, sl := range s.slots() {
		if !a.replaced[sl.i] {
			continue
		}
		ly, base := a.ls[sl.i], builtinLayers[sl.i]
		ls := &LayerSpec{}
		if ly.gain != base.gain || ly.on != base.on {
			ls.Level = nameOf(knobNames, ly.gain.knob)
		}
		if ly.patch != base.patch {
			ls.Patch = nameOf(slotNames, ly.patch)
		}
		if ly.every != base.every {
			ls.Every = max(1, ly.every)
		}
		for _, st := range ly.steps {
			ss := StepSpec{Row: st.row, Gate: st.gate, Gain: st.gain}
			if st.draws {
				ss.Drawn = true
				if st.chance.knob != noKnob {
					ss.ChanceKnob = nameOf(knobNames, st.chance.knob)
				} else {
					ss.Chance = st.chance.c
				}
			}
			if st.on.knob != noKnob {
				ss.When, ss.Above = nameOf(knobNames, st.on.knob), st.on.above
			}
			switch st.pitch.kind {
			case pitchChord:
				ss.Pitch = PitchSpec{From: "chord", Semis: st.pitch.semis}
				if st.pitch.semisKnob == semisFifthOffset {
					ss.Pitch.SemisKnob = "fifth-offset"
				}
			case pitchRoot:
				ss.Pitch = PitchSpec{From: "root", Semis: st.pitch.semis}
			case pitchNote:
				ss.Pitch = PitchSpec{From: "note", Note: st.pitch.note}
			case pitchStrike:
				ss.Pitch = PitchSpec{From: "strike", Tones: st.pitch.tones}
			case pitchDegree:
				ss.Pitch = PitchSpec{From: "degree", Semis: st.pitch.semis}
				for _, dg := range st.pitch.degs[:st.pitch.ndeg] {
					ss.Pitch.Degrees = append(ss.Pitch.Degrees, int(dg))
				}
			}
			ls.Steps = append(ls.Steps, ss)
		}
		*sl.l = ls
	}
	return s
}

// Registered arrangements. The synth looks its arrangement up by name as it
// draws each pattern, on the audio thread, so the map is never changed in
// place: a registration copies it and swaps the pointer, and a draw reads
// whichever map was current without a lock. Registering a name again
// replaces its table from the next pattern drawn.
var (
	arrMu  sync.Mutex
	arrReg atomic.Pointer[map[string]regArrangement]
)

type regArrangement struct {
	a    *arrangement
	spec ArrangementSpec
}

// RegisterArrangement makes a spec an arrangement a Params can name
// (Params.Arrangement, the arrangement setting). Experimental.
func RegisterArrangement(s ArrangementSpec) error {
	a, err := s.build()
	if err != nil {
		if s.Name == "" {
			return fmt.Errorf("arrangement: %w", err)
		}
		return fmt.Errorf("arrangement %q: %w", s.Name, err)
	}
	arrMu.Lock()
	defer arrMu.Unlock()
	next := map[string]regArrangement{}
	if cur := arrReg.Load(); cur != nil {
		maps.Copy(next, *cur)
	}
	next[s.Name] = regArrangement{a, s.clone()}
	arrReg.Store(&next)
	return nil
}

// moodLayersPrefix begins the names moods' layers are registered under. No
// slash: a settings map names one :arrangement/mood-layers-…, and :mood/ is
// a mood's namespace.
const moodLayersPrefix = "mood-layers-"

// registerMoodLayers registers a mood's layers under a name of their own
// content, so a derive repeated every turn finds them registered already and
// the synth keeps playing the same table, with its motif memory, rather than
// a copy of it.
func registerMoodLayers(s ArrangementSpec) (string, error) {
	s.Name = moodLayersPrefix
	h := fnv.New64a()
	h.Write([]byte(s.EDN()))
	name := fmt.Sprintf("%s%016x", moodLayersPrefix, h.Sum64())
	// built before the look: the EDN leaves out what it writes as a default
	// (a :gain of 1, and so a Go spec's 0), so two specs, one of them
	// invalid, can share a name, and the invalid one must not find the
	// other registered. build refuses the prefix to everyone else.
	s.Name = "layers"
	a, err := s.build()
	if err != nil {
		return "", err
	}
	if _, ok := registeredArrangement(name); ok {
		return name, nil
	}
	s.Name = name
	arrMu.Lock()
	defer arrMu.Unlock()
	next := map[string]regArrangement{}
	if cur := arrReg.Load(); cur != nil {
		// another derive may have registered them since the look above: the
		// table it stored may be playing, so it stays
		if _, ok := (*cur)[name]; ok {
			return name, nil
		}
		maps.Copy(next, *cur)
	}
	// An editor derives on every edit, and each edit is new content: keep
	// the newest maxMoodLayers. A synth still playing one evicted plays the
	// built-ins until its next derive registers it again.
	moodLayersOrder = append(moodLayersOrder, name)
	for len(moodLayersOrder) > maxMoodLayers {
		delete(next, moodLayersOrder[0])
		moodLayersOrder = moodLayersOrder[1:]
	}
	next[name] = regArrangement{a, s.clone()}
	arrReg.Store(&next)
	return name, nil
}

const maxMoodLayers = 64

// moodLayersOrder is the mood/ names registered, oldest first; arrMu guards it.
var moodLayersOrder []string

func registeredArrangement(name string) (regArrangement, bool) {
	cur := arrReg.Load()
	if cur == nil {
		return regArrangement{}, false
	}
	r, ok := (*cur)[name]
	return r, ok
}

// ArrangementSpecByName reads an arrangement back as a spec, built-in or
// registered: the start of one of your own. Experimental.
func ArrangementSpecByName(name string) (ArrangementSpec, bool) {
	if a, ok := builtinArrangements[name]; ok {
		return specOf(name, a), true
	}
	if r, ok := registeredArrangement(name); ok {
		return r.spec.clone(), true
	}
	return ArrangementSpec{}, false
}

func (s ArrangementSpec) clone() ArrangementSpec {
	s.Knobs = maps.Clone(s.Knobs)
	for _, sl := range s.slots() {
		if *sl.l != nil {
			c := **sl.l
			c.Steps = slices.Clone(c.Steps)
			for i := range c.Steps {
				c.Steps[i].Pitch.Degrees = slices.Clone(c.Steps[i].Pitch.Degrees)
			}
			*sl.l = &c
		}
	}
	return s
}

// edn writes a knob's curve, its terms in the order the curve adds them; a
// clamp appears where it is not the 0..1 a reader fills in.
func (ks KnobSpec) edn() string {
	var b strings.Builder
	fmt.Fprintf(&b, "{:base %s", num(ks.Base))
	if ks.Level != 0 {
		fmt.Fprintf(&b, " :level %s", num(ks.Level))
	}
	if ks.Tension != 0 {
		fmt.Fprintf(&b, " :tension %s", num(ks.Tension))
	}
	if ks.Lo != 0 {
		fmt.Fprintf(&b, " :lo %s", num(ks.Lo))
	}
	if ks.Hi != 1 {
		fmt.Fprintf(&b, " :hi %s", num(ks.Hi))
	}
	return b.String() + "}"
}

// EDN writes the spec as an lg map, the form undertone/register-arrangement
// takes, with its names namespaced (score/names.go): :slot/drone,
// :knob/drone-gain, :sound/drone.
func (s ArrangementSpec) EDN() string {
	var b strings.Builder
	fmt.Fprintf(&b, "{:name :%s", s.Name)
	if len(s.Knobs) > 0 {
		// a knob a line, its terms in the order the curve adds them; a clamp
		// appears where it is not the 0..1 a reader fills in
		const open = "\n :knobs {"
		for i, n := range slices.Sorted(maps.Keys(s.Knobs)) {
			ks := s.Knobs[n]
			if i == 0 {
				b.WriteString(open)
			} else {
				b.WriteString("\n" + strings.Repeat(" ", len(open)-1))
			}
			fmt.Fprintf(&b, ":knob/%s %s", n, ks.edn())
		}
		b.WriteString("}")
	}
	for _, sl := range s.slots() {
		ls := *sl.l
		if ls == nil {
			continue
		}
		// one key and its value a line, as Clojure lays out a map, under the
		// first; a layer of steps alone stays on its slot's line
		open := fmt.Sprintf(" :slot/%s {", sl.name)
		var pairs []string
		if ls.Level != "" {
			pairs = append(pairs, fmt.Sprintf(":level :knob/%s", ls.Level))
		}
		if ls.Patch != "" {
			pairs = append(pairs, fmt.Sprintf(":sound :sound/%s", ls.Patch))
		}
		if ls.Every != 0 {
			pairs = append(pairs, fmt.Sprintf(":every %d", ls.Every))
		}
		pairs = append(pairs, ":steps [")
		b.WriteString("\n" + open + strings.Join(pairs, "\n"+strings.Repeat(" ", len(open))))
		under := strings.Repeat(" ", len(open)+len(":steps ["))
		for j, st := range ls.Steps {
			if j > 0 {
				b.WriteString("\n" + under)
			}
			b.WriteString(st.edn())
		}
		b.WriteString("]}")
	}
	b.WriteString("}")
	return b.String()
}

// layersEDN writes s as a mood's :layers, the arrangement's map without its
// name, its keys under the first as an entry's keys are.
func (s ArrangementSpec) layersEDN(key string) string {
	s.Name = "x"
	lines := strings.Split(s.EDN(), "\n")[1:] // after "{:name :x"
	pad := strings.Repeat(" ", len(key))      // each line has its own one space
	for i := range lines {
		if i == 0 {
			lines[i] = key + "{" + strings.TrimPrefix(lines[i], " ")
		} else {
			lines[i] = pad + lines[i]
		}
	}
	return strings.Join(lines, "\n")
}

func (st StepSpec) edn() string {
	var b strings.Builder
	fmt.Fprintf(&b, "{:row %d :pitch ", st.Row)
	p := st.Pitch
	switch p.From {
	case "chord":
		if p.SemisKnob != "" && p.Semis == 0 {
			fmt.Fprintf(&b, "{:chord :knob/%s}", p.SemisKnob)
		} else if p.SemisKnob != "" {
			fmt.Fprintf(&b, "{:chord %d :plus :knob/%s}", p.Semis, p.SemisKnob)
		} else {
			fmt.Fprintf(&b, "{:chord %d}", p.Semis)
		}
	case "note":
		fmt.Fprintf(&b, "{:note %d}", p.Note)
	case "strike":
		fmt.Fprintf(&b, "{:strike %d}", p.Tones)
	case "degree":
		if len(p.Degrees) == 1 {
			fmt.Fprintf(&b, "{:degree %d", p.Degrees[0])
		} else {
			ds := make([]string, len(p.Degrees))
			for i, dg := range p.Degrees {
				ds[i] = strconv.Itoa(dg)
			}
			fmt.Fprintf(&b, "{:degree [%s]", strings.Join(ds, " "))
		}
		if p.Semis != 0 {
			fmt.Fprintf(&b, " :octave %d", p.Semis/12)
		}
		b.WriteString("}")
	default:
		fmt.Fprintf(&b, "{:%s %d}", p.From, p.Semis)
	}
	fmt.Fprintf(&b, " :gate %d", st.Gate)
	// 1 is what a step left without one plays (score.Arrangement); a pad
	// strike has none
	if st.Gain != 0 && st.Gain != 1 {
		fmt.Fprintf(&b, " :gain %s", num(st.Gain))
	}
	if st.ChanceKnob != "" {
		fmt.Fprintf(&b, " :chance :knob/%s", st.ChanceKnob)
	} else if st.Drawn {
		fmt.Fprintf(&b, " :chance %s", num(st.Chance))
	}
	if st.When != "" {
		fmt.Fprintf(&b, " :when {:knob/%s %s}", st.When, num(st.Above))
	}
	b.WriteString("}")
	return b.String()
}

func num(x float64) string { return strconv.FormatFloat(x, 'g', -1, 64) }

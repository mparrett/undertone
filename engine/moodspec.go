package engine

import (
	"fmt"
	"maps"
	"math"
	"math/bits"
	"slices"
	"sort"
	"strings"
)

// Line is one parameter's response to level: Base + Step*level, clamped to
// [Lo, Hi]. An unbounded side is ±Inf. EDN writes Step as :level, the name
// an arrangement's knob curve has for the same term.
//
// Tension, on the lines that set a knob (Drone, Fifth, Pad, LeadDensity, Air,
// Pulse), is a tension term of the line's own: the value is then Base +
// Step*level + Tension*tension, clamped, and the engine's rule for that knob
// is not applied. Nil keeps the rule, which is what the built-in moods play:
// the fifth rises 0.25 at full tension, pad and lead density thin by 60% and
// 50%, the air rises 0.1, the pulse follows tension, the drone holds.
type Line struct {
	Base, Step, Lo, Hi float64
	Tension            *float64
}

// MoodSpec is a mood row as data: the form a designer edits and exports. A
// built-in mood converts to one and back without changing what it derives.
// Palette names a built-in bank or a registered one (RegisterPalette).
type MoodSpec struct {
	Name                  string
	Scales                [][]int
	BPM                   Line
	RootBase, RootStep    int
	Drone, Fifth          Line
	Pad, LeadDensity, Air Line
	Pulse                 Line // pulse-gain's line; the zero line plays tension itself
	Calm, LeadLift        int
	Palette               string
	Leads                 []string // empty for a mood with no lead
	Grooves               []string
	Drums, Busy           Line
	Swing                 float64
	TenseDrums            float64 // drum gain at full tension for drums the level leaves silent
	Open                  Line    // how far level opens (+) or closes (-) the svf filters, clamped to -1..1
	Room                  Room    // the reverb room; it does not move with level
	LeadDB, PadDB         float64 // trims in dB that balance the mood; a game's add to them
	// Phrasing and Memory are the mood's temperament, played unless a host
	// turns them off (Params.NoPhrasing, NoMemory); nil is none.
	Phrasing *Phrasing
	Memory   *Memory
	// Layers, when set, replace some of the generator's layers as an
	// arrangement does (ArrangementSpec; its Name is not used): a derive
	// registers them and hands them on as Params.MoodArrangement, which a
	// host's arrangement plays over. Experimental, as arrangements are.
	Layers *ArrangementSpec
}

func clonePhrasing(p *Phrasing) *Phrasing {
	if p == nil {
		return nil
	}
	c := *p
	c.Drop = slices.Clone(soundDrop(p.Drop))
	return &c
}

// soundDrop is a drop list with only the entries that name one layer. The
// arc ranks layers by their place in the list, so an entry naming none, or
// several, would hold a place and drop nothing; and a mood written out
// names each entry as one layer. It is d itself when every entry is sound.
func soundDrop(d []Layers) []Layers {
	ok := func(l Layers) bool { return bits.OnesCount8(uint8(l)) == 1 }
	if !slices.ContainsFunc(d, func(l Layers) bool { return !ok(l) }) {
		return d
	}
	out := make([]Layers, 0, len(d))
	for _, l := range d {
		if ok(l) {
			out = append(out, l)
		}
	}
	return out
}

func cloneMemory(m *Memory) *Memory {
	if m == nil {
		return nil
	}
	c := *m
	return &c
}

var palettes = map[string]Palette{
	"dungeon":      dungeonPalette,
	"overworld":    overworldPalette,
	"aurora":       auroraPalette,
	"rust":         rustPalette,
	"void":         voidPalette,
	"stratosphere": stratospherePalette,
}

// GrooveNames lists the grooves a MoodSpec can name, sorted.
func GrooveNames() []string {
	names := make([]string, 0, len(grooveLib))
	for n := range grooveLib {
		names = append(names, n)
	}
	sort.Strings(names)
	return names
}

// LeadNames lists the leads a MoodSpec can name, built-in and registered,
// sorted.
func LeadNames() []string {
	names := registeredNames(leadReg)
	for n := range leadLib {
		names = append(names, n)
	}
	sort.Strings(names)
	return names
}

// PaletteNames lists the patch banks a MoodSpec can name: the built-in ones,
// then the registered ones, sorted. A registered palette with a built-in's
// name is listed once, as the built-in.
func PaletteNames() []string {
	names := []string{"dungeon", "overworld", "aurora", "rust", "void", "stratosphere"}
	for _, n := range registeredNames(paletteReg) {
		if _, ok := palettes[n]; !ok {
			names = append(names, n)
		}
	}
	return names
}

// PaletteByName returns a patch bank by the name a MoodSpec uses for it: a
// registered one, or else the built-in, so a game's palette can stand in for
// a built-in of the same name.
func PaletteByName(name string) (Palette, bool) { return lookupPalette(name) }

func (l Line) internal() line {
	in := line{base: l.Base, step: l.Step, lo: l.Lo, hi: l.Hi}
	if l.Tension != nil {
		in.tension, in.tensed = *l.Tension, true
	}
	return in
}

// export converts a table line. A mood without drums leaves its drum lines
// as zero values, clamped to [0, 0]; they derive 0 either way, so they export
// unbounded, leaving a designer who adds a groove free to raise them.
func (l line) export() Line {
	if l == (line{}) {
		l = lin(0, 0)
	}
	out := Line{Base: l.base, Step: l.step, Lo: l.lo, Hi: l.hi}
	if l.tensed {
		t := l.tension
		out.Tension = &t
	}
	return out
}

// cloneScales copies a scale list, so a spec and the mood table never share
// one: an edit to either would otherwise change what the other derives.
func cloneScales(sc [][]int) [][]int {
	out := make([][]int, len(sc))
	for i, s := range sc {
		out[i] = slices.Clone(s)
	}
	return out
}

// MoodByName returns a built-in mood as a spec. The spec owns its slices, so
// editing it leaves the built-in mood alone.
func MoodByName(name string) (MoodSpec, bool) {
	for _, m := range moods {
		if m.name != name {
			continue
		}
		s := MoodSpec{
			Name: m.name, Scales: cloneScales(m.scales), BPM: m.bpm.export(),
			RootBase: m.rootBase, RootStep: m.rootStep,
			Drone: m.drone.export(), Fifth: m.fifth.export(), Pad: m.pad.export(),
			LeadDensity: m.leadDensity.export(), Air: m.air.export(), Pulse: m.pulse.export(),
			Calm: m.calm, LeadLift: m.leadLift,
			Leads: slices.Clone(m.leads), Grooves: slices.Clone(m.grooves),
			Drums: m.drums.export(), Busy: m.busy.export(), Swing: m.swing,
			TenseDrums: m.tenseDrums, Open: m.open.export(), Room: m.room,
			LeadDB: m.leadDB, PadDB: m.padDB,
			Phrasing: clonePhrasing(m.phrasing), Memory: cloneMemory(m.memory),
		}
		s.Palette = m.palette
		return s, true
	}
	return MoodSpec{}, false
}

// Derive maps game state to music for this spec, exactly as DeriveMood does
// for a built-in mood. It reports an error for a spec that names a palette,
// lead or groove the engine does not have, or has no scales or a scale
// outside five to seven tones. A spec with no leads derives with LeadName
// empty and plays no lead.
func (s MoodSpec) Derive(seed uint64, level int, tension float64) (Params, error) {
	pal, ok := lookupPalette(s.Palette)
	if !ok {
		return Params{}, fmt.Errorf("unknown palette %q", s.Palette)
	}
	if len(s.Scales) == 0 {
		return Params{}, fmt.Errorf("a mood needs scales")
	}
	for _, sc := range s.Scales {
		// Five tones is the fewest the pad's chord (tones 1, 3 and 5) can
		// voice without doubling; past seven, a grid's 8 rows would not
		// reach the octave.
		if len(sc) < 5 || len(sc) > 7 {
			return Params{}, fmt.Errorf("scale %v: the sequencer needs five to seven degrees", sc)
		}
	}
	for _, l := range s.Leads {
		if _, ok := lookupLead(l); !ok {
			return Params{}, fmt.Errorf("unknown lead %q", l)
		}
	}
	for _, g := range s.Grooves {
		if _, ok := grooveLib[g]; !ok {
			return Params{}, fmt.Errorf("unknown groove %q", g)
		}
	}
	m := mood{
		name: s.Name, scales: cloneScales(s.Scales), bpm: s.BPM.internal(),
		rootBase: s.RootBase, rootStep: s.RootStep,
		drone: s.Drone.internal(), fifth: s.Fifth.internal(), pad: s.Pad.internal(),
		leadDensity: s.LeadDensity.internal(), air: s.Air.internal(), pulse: s.Pulse.internal(),
		calm: s.Calm, leadLift: s.LeadLift, palette: s.Palette, leads: slices.Clone(s.Leads),
		grooves: slices.Clone(s.Grooves), drums: s.Drums.internal(), busy: s.Busy.internal(), swing: s.Swing,
		tenseDrums: s.TenseDrums, open: s.Open.internal(), room: s.Room,
		leadDB: s.LeadDB, padDB: s.PadDB,
		// copies, so editing the spec later can't reach a synth playing it
		phrasing: clonePhrasing(s.Phrasing), memory: cloneMemory(s.Memory),
	}
	p := m.derive(pal, seed, level, tension)
	if s.Layers != nil {
		n, err := registerMoodLayers(*s.Layers)
		if err != nil {
			return Params{}, fmt.Errorf(":layers: %w", err)
		}
		p.MoodArrangement = n
	}
	return p, nil
}

// EDN writes the spec as an entry for the moods map, in the shape
// ambience/moods has: a clamp appears only where it binds. The table's own
// entries omit :palette, since the host picks their patches by mood name;
// an entry for a mood the host has no row for names one to pick its patches.
func (s MoodSpec) EDN() string {
	num := func(f float64) string {
		t := fmt.Sprintf("%g", f)
		if !strings.ContainsAny(t, ".e") {
			t += ".0"
		}
		return t
	}
	ln := func(l Line) string {
		out := "{:base " + num(l.Base) + " :level " + num(l.Step)
		if l.Tension != nil {
			out += " :tension " + num(*l.Tension)
		}
		if !math.IsInf(l.Lo, -1) {
			out += " :lo " + num(l.Lo)
		}
		if !math.IsInf(l.Hi, 1) {
			out += " :hi " + num(l.Hi)
		}
		return out + "}"
	}
	unset := func(l Line) bool {
		return l.Base == 0 && l.Step == 0 && l.Tension == nil && math.IsInf(l.Lo, -1) && math.IsInf(l.Hi, 1)
	}
	// a mood names its leads and grooves as :lead/reed, :groove/march
	kws := func(ns string, names []string) string {
		parts := make([]string, len(names))
		for i, n := range names {
			parts[i] = ":" + ns + "/" + n
		}
		return "[" + strings.Join(parts, " ") + "]"
	}
	scales := make([]string, len(s.Scales))
	for i, sc := range s.Scales {
		scales[i] = fmt.Sprint(sc) // [0 2 3 5 7 9 10]: an EDN vector already
	}
	var b strings.Builder
	fmt.Fprintf(&b, ":%s\n{:scales    [%s]\n", s.Name, strings.Join(scales, " "))
	fmt.Fprintf(&b, " :bpm       %s\n :root-base %d :root-step %d\n", ln(s.BPM), s.RootBase, s.RootStep)
	// the lines that set a knob are that knob's curve, with the mood's own
	// knobs (its layers read them) beside them; an unset pulse-gain line
	// (tension itself) is left out, as the built-in moods leave it
	knobs := []string{}
	for _, f := range []struct {
		k string
		l Line
	}{{"drone-gain", s.Drone}, {"fifth-gain", s.Fifth}, {"pad-density", s.Pad}, {"lead-density", s.LeadDensity},
		{"air-gain", s.Air}, {"pulse-gain", s.Pulse}} {
		if f.k == "pulse-gain" && unset(f.l) {
			continue
		}
		knobs = append(knobs, fmt.Sprintf(":knob/%s %s", f.k, ln(f.l)))
	}
	if s.Layers != nil {
		for _, n := range slices.Sorted(maps.Keys(s.Layers.Knobs)) {
			knobs = append(knobs, ":knob/"+n+" "+s.Layers.Knobs[n].edn())
		}
	}
	fmt.Fprintf(&b, " :knobs     {%s}\n", strings.Join(knobs, "\n             "))
	fmt.Fprintf(&b, " :calm      %d\n :lead-lift %d\n", s.Calm, s.LeadLift)
	if s.Palette != "" { // a bare ":" would not read back
		fmt.Fprintf(&b, " :palette   :palette/%s\n", s.Palette)
	}
	// the default is the zero line, unclamped; a clamp alone still moves it
	if !unset(s.Open) {
		fmt.Fprintf(&b, " :open      %s\n", ln(s.Open))
	}
	if s.Room != (Room{}) {
		fmt.Fprintf(&b, " :room      {:size %s :damp %s}\n", num(s.Room.Size), num(s.Room.Damp))
	}
	// 0 is no trim, so an untrimmed mood's entry reads as it always has
	if s.LeadDB != 0 {
		fmt.Fprintf(&b, " :lead-db   %s\n", num(s.LeadDB))
	}
	if s.PadDB != 0 {
		fmt.Fprintf(&b, " :pad-db    %s\n", num(s.PadDB))
	}
	if s.Phrasing != nil {
		b.WriteString(s.Phrasing.edn(num))
	}
	if m := s.Memory; m != nil {
		fmt.Fprintf(&b, " :memory    {:restlessness %s :leap %s :return-drift %s :cycle-churn %s}\n",
			num(m.Restlessness), num(m.Leap), num(m.ReturnDrift), num(m.CycleChurn))
	}
	fmt.Fprintf(&b, " :leads     %s", kws("lead", s.Leads))
	if len(s.Grooves) > 0 {
		fmt.Fprintf(&b, "\n :grooves   %s\n :drums     %s\n :busy      %s\n :swing     %s",
			kws("groove", s.Grooves), ln(s.Drums), ln(s.Busy), num(s.Swing))
		if s.TenseDrums > 0 {
			fmt.Fprintf(&b, "\n :tense-drums %s", num(s.TenseDrums))
		}
	}
	if s.Layers != nil {
		// its knobs are written in the mood's :knobs, above
		l := *s.Layers
		l.Knobs = nil
		b.WriteString("\n" + l.layersEDN(" :layers    "))
	}
	return b.String() + "}"
}

// edn writes the phrasing as a mood entry's :phrasing. A section's colour
// writes only the fields it sets, and a section with none is left out.
func (t *Phrasing) edn(num func(float64) string) string {
	var b strings.Builder
	fmt.Fprintf(&b, " :phrasing  {:phrase-min %d :phrase-max %d :break-chance %s", t.PhraseMin, t.PhraseMax, num(t.BreakChance))
	// written only where set, so a mood that opens at the hold reads as before
	if t.Build {
		b.WriteString(" :build true")
	}
	b.WriteString("\n")
	// as it plays (soundDrop): an entry naming no layer would index the
	// names past their end
	sound := soundDrop(t.Drop)
	drop := make([]string, len(sound))
	for i, l := range sound {
		drop[i] = ":slot/" + LayerNames()[bits.TrailingZeros8(uint8(l))]
	}
	fmt.Fprintf(&b, "             :drop [%s]", strings.Join(drop, " "))
	var secs []string
	for sec, sh := range t.Shade {
		var f []string
		for _, x := range []struct {
			k string
			v float64
		}{{"open", sh.Open}, {"grit", sh.Grit}, {"dark", sh.Dark}, {"wash", sh.Wash}, {"room", sh.Room},
			{"echo", sh.Echo}, {"lift", float64(sh.Lift)}, {"busy", sh.Busy}, {"pad", float64(sh.Pad)}} {
			if x.v != 0 {
				v := num(x.v)
				if x.k == "lift" || x.k == "pad" {
					v = fmt.Sprint(int(x.v))
				}
				f = append(f, ":"+x.k+" "+v)
			}
		}
		if sh.Fill {
			f = append(f, ":fill true")
		}
		if len(f) > 0 {
			secs = append(secs, fmt.Sprintf(":%s {%s}", sectionNames[sec], strings.Join(f, " ")))
		}
	}
	if len(secs) > 0 {
		fmt.Fprintf(&b, "\n             :shade {%s}", strings.Join(secs, "\n                     "))
	}
	return b.String() + "}\n"
}

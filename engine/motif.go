package engine

import (
	"math"
	"slices"
	"strings"
)

// Phrasing and motif memory: a spike. A derived mood plays its own unless the
// host turns it off with Params.NoPhrasing or NoMemory; Params.Phrasing or
// Memory set directly win over the mood's. A Params with neither plays
// without them.
//
// Without them, every pattern is drawn fresh from the seed and the params, so
// over minutes only tension moves the music: one phrase that never ends,
// held, which is the identity phrasing. With memory:
//
//   - a phrase holds a cycle of 2-4 chords, taken from the generator's own
//     chord draws, and the lead and pad keep one line per chord of the
//     cycle, so a repeated line comes back over the chord it was first
//     played on;
//   - at each boundary the line for this chord repeats, changes one thing,
//     or is drawn anew.
//
// With phrasing:
//
//   - a slow arc over 8-32 patterns (build, hold, thin, break, return) takes
//     layers out and brings them back, gives each section its own colour
//     (filters, grit, room, echo, the lead's register, the drums' busyness),
//     and, with memory too, on return restores the phrase's home chords and
//     lines;
//   - tension shortens phrases, holds off a break, and keeps the drums in; with
//     memory it also makes the lines more restless.
//
// Each runs alone. Memory under the identity phrasing develops its lines in
// one endless hold, with no return to restore them; phrasing without memory
// arranges and colours the generator's own chords and lines.
//
// Every choice comes from an rng keyed by the seed and the pattern or phrase,
// so a seed still determines the music. All the state is fixed-size and lives
// in the Synth: the boundary and the mix stage run on the audio thread and
// allocate nothing.

// Temperament is how a mood behaves over minutes: its phrasing and its
// memory, which a host may turn off either or both of.
type Temperament struct {
	Phrasing Phrasing
	Memory   Memory
}

// Phrasing is the arc a mood's phrases take: how long they run, how often
// they go quiet, which layers leave first when they thin, and how each
// section sounds. The zero value is the identity phrasing: one phrase that
// never ends, held, with no layer out and no colour, which plays as if
// Params.Phrasing were nil.
type Phrasing struct {
	// PhraseMin and PhraseMax bound a phrase's length in patterns. PhraseMax
	// 0 is the identity: one endless hold.
	PhraseMin, PhraseMax int
	// BreakChance is the chance a phrase drops to its anchor layers for a
	// pattern or two before it returns.
	BreakChance float64
	// Build opens a fresh arc with a build: the dropped layers come in one by
	// one over the first phrase's opening patterns. Without it the arc opens
	// at the hold, all its layers in, so a host that starts the music hears
	// it at once; until 2026-12-27 every arc built. Turning it on while the
	// music plays starts the arc afresh, into the build; a change between
	// two moods that both ask does not.
	Build bool
	// Drop lists the layers the arc may take out, first to go first and last
	// to come in. Layers not listed are the anchor: they always play.
	Drop []Layers
	// Shade is each section's colour, in section order: build, hold, thin,
	// break, return.
	Shade [nSections]Shade
	// Ease, 0..1, takes that share of the arc back: at 0 the sections play
	// in full, at 1 every one plays as a hold (the phrases are still counted
	// and memory still follows them). It is 1 minus the arc's depth, so the
	// zero value is the full arc. Spike.
	Ease float64
}

// Memory is how a mood's lines develop: each chord of a cycle keeps a lead
// and a pad line, which at a boundary repeat, change one thing or are drawn
// anew. NewMemory gives the defaults for a restlessness; a zero field means
// what it says (a zero Leap never redraws), not "the default".
type Memory struct {
	// Restlessness, 0..1, is how often a line changes at a boundary; the rest
	// of the time it repeats. At 0 the first lines play forever.
	Restlessness float64
	// Leap, 0..1, is the share of changes that redraw the whole line; the
	// rest change one thing. Low evolves a theme, high keeps starting anew.
	Leap float64
	// ReturnDrift, 0..1, lets a return's lines change too, at that share of
	// a hold's rate. At 0 a return restates the home lines exactly.
	ReturnDrift float64
	// CycleChurn, 0..1, is the chance a phrase brings a new chord cycle,
	// raised by tension as Restlessness is; the lines carry over.
	CycleChurn float64
}

// NewMemory is a memory with the given restlessness and the defaults for
// the rest: a quarter of changes redraw, a return comes home exactly, and
// the chords move on at 0.6 of the restlessness.
func NewMemory(restlessness float64) Memory {
	return Memory{Restlessness: restlessness, Leap: 0.25, CycleChurn: 0.6 * restlessness}
}

// A MemoryPreset is a named memory to start a mood's from. The Designer
// offers them; a mood's EDN writes the values, not the name, so retuning a
// preset changes no mood.
type MemoryPreset struct {
	Name, Note string
	Memory     Memory
}

// MemoryPresets runs from still to restless.
func MemoryPresets() []MemoryPreset { return slices.Clone(memoryPresets) }

var memoryPresets = []MemoryPreset{
	{"held", "a theme that barely moves: lines hold, the chords stay, the return is exact",
		Memory{Restlessness: 0.08, Leap: 0.1, ReturnDrift: 0, CycleChurn: 0.05}},
	{"evolving", "a theme that slowly varies: small changes, new chords now and then",
		Memory{Restlessness: 0.25, Leap: 0.1, ReturnDrift: 0, CycleChurn: 0.15}},
	{"wandering", "lines drift and sometimes start anew; the return comes home loosely",
		Memory{Restlessness: 0.45, Leap: 0.3, ReturnDrift: 0.3, CycleChurn: 0.35}},
	{"restless", "lines keep changing and often start anew; new chords most phrases",
		Memory{Restlessness: 0.7, Leap: 0.6, ReturnDrift: 0.5, CycleChurn: 0.6}},
}

// A PhrasingPreset is a phrase length and break chance. Which layers leave
// and each section's colour stay the mood's: they depend on what the mood
// plays (only some have drums) and how it sounds.
type PhrasingPreset struct {
	Name, Note           string
	PhraseMin, PhraseMax int
	BreakChance          float64
}

// Apply is t with the preset's lengths and break chance.
func (pp PhrasingPreset) Apply(t Phrasing) Phrasing {
	t.PhraseMin, t.PhraseMax, t.BreakChance = pp.PhraseMin, pp.PhraseMax, pp.BreakChance
	return t
}

// PhrasingPresets runs from long to short.
func PhrasingPresets() []PhrasingPreset { return slices.Clone(phrasingPresets) }

var phrasingPresets = []PhrasingPreset{
	{"patient", "long phrases that seldom break", 12, 16, 0.25},
	{"steady", "middling phrases, a break about every other one", 8, 12, 0.45},
	{"breathless", "short phrases that break most times", 5, 8, 0.7},
}

// phrasing reports whether p's phrasing is other than the identity.
func (p *Params) phrasing() bool { return p.Phrasing != nil && p.Phrasing.PhraseMax > 0 }

// shade is a section's colour under the phrasing in force; with none, no
// colour.
func (m *motifState) shade(sec section) Shade {
	return m.ph.Shade[sec].scaled(1 - m.ph.Ease)
}

// take reads p's phrasing and memory as values, and says whether each is
// set. None of either is the zero value, which plays as any other does: no
// section has a colour or drops a layer, and no line changes. The rest of
// the arc reads these and never p's own, so what a pattern was planned with
// is what it plays with.
func (m *motifState) take(p *Params) (phr, mem bool) {
	m.ph, m.me = Phrasing{}, Memory{}
	if phr = p.phrasing(); phr {
		m.ph = *p.Phrasing
	}
	if mem = p.Memory != nil; mem {
		m.me = *p.Memory
	}
	return phr, mem
}

// drawChord is the chord a pattern is drawn on: the cycle's with memory,
// and the generator's own draw (-1) without.
func (m *motifState) drawChord() int {
	if m.mem {
		return m.chord
	}
	return -1
}

// scaled is s at depth d, 0..1: the continuous offsets in proportion, and the
// stepped ones (Lift, Pad, Fill), which have no half measure, from half depth up.
func (s Shade) scaled(d float64) Shade {
	if d >= 1 {
		return s
	}
	d = max(d, 0)
	s.Open, s.Grit, s.Dark, s.Wash, s.Room, s.Echo, s.Busy = s.Open*d, s.Grit*d, s.Dark*d, s.Wash*d, s.Room*d, s.Echo*d, s.Busy*d
	if d < 0.5 {
		s.Lift, s.Pad, s.Fill = 0, 0, false
	}
	return s
}

// Shade is a section's colour: offsets on the mood's derived params while the
// section plays. The continuous ones (Open, Grit, Dark, Wash, Room, Echo)
// glide into a section over its first shadeRows rows; the rest change at the
// section's first boundary.
type Shade struct {
	Open float64 // added to Params.Open: moves the mood's own svf filters
	Grit float64 // added to Params.Grit
	// Dark, 0..1, lowpasses the whole music mix: 0 is open, 1 about 300 Hz.
	// It closes moods whose patches have no svf for Open to move.
	Dark float64
	// Wash above 0 sends that share of the music mix to the reverb, so a mood
	// with no reverb sends of its own gets a room; below 0 it turns the
	// patches' own reverb sends down by that share, for a drier section.
	Wash float64
	Room float64 // added to Room.Size: how long the reverb rings
	Echo float64 // scales the delay sends by 1+Echo
	Lift int     // the lead's register, in octaves
	Busy float64 // added to DrumBusy
	Pad  int     // -1 silences the pad's second strike, +1 sounds both
	Fill bool    // the pattern before this section ends in a drum fill
}

// temperaments are chosen by reasoning, not yet by ear. The
// dungeon is patient: long phrases, a line that changes rarely, quiet that
// comes seldom; it has no filters of its own and no reverb, so its sections
// colour with Dark and Wash. Rust is restless: short phrases that break
// often, the machine dropping out and coming back with a fill. Neither
// drops the pulse: it carries tension, which the game owns.
var temperaments = map[string]Temperament{
	"dungeon": {Memory: NewMemory(0.3), Phrasing: Phrasing{PhraseMin: 10, PhraseMax: 16, BreakChance: 0.35,
		Drop: []Layers{LayerLead, LayerPad, LayerFifth, LayerAir},
		Shade: [nSections]Shade{
			secBuild:  {Dark: 0.35, Wash: 0.25}, // far off, coming into focus
			secHold:   {Dark: 0.1},
			secThin:   {Dark: 0.25, Wash: 0.3, Echo: 0.6, Pad: -1}, // sparser, wetter
			secBreak:  {Dark: 0.6, Wash: 0.5, Room: 0.3},           // closed, a long room
			secReturn: {Echo: -0.4, Pad: 1},                        // open, dry, full
		}}},
	"rust": {Memory: NewMemory(0.55), Phrasing: Phrasing{PhraseMin: 8, PhraseMax: 12, BreakChance: 0.7,
		Drop: []Layers{LayerPad, LayerLead, LayerDrums, LayerFifth},
		Shade: [nSections]Shade{
			secBuild:  {Open: -0.4, Wash: 0.15},
			secHold:   {},
			secThin:   {Open: -0.25, Wash: 0.2, Echo: 0.6, Lift: -1, Busy: -0.2, Pad: -1},
			secBreak:  {Open: -0.6, Grit: 0.2, Wash: 0.35, Room: 0.4}, // the machine idling in a hall
			secReturn: {Open: 0.35, Grit: 0.1, Wash: -0.4, Echo: -0.4, Busy: 0.3, Pad: 1, Fill: true},
		}}},
	// The other moods' are first guesses by character, for hearing the arc
	// across the range; not tuned by ear. Their colour is bolder than the
	// dungeon's, whose measured under 1 dB against no colour at all. Each
	// moves both Open (for patches with svf filters) and Dark (for those
	// without), since which a mood's patches have isn't checked here.
	"aurora": {Memory: NewMemory(0.25), Phrasing: Phrasing{PhraseMin: 10, PhraseMax: 16, BreakChance: 0.3, // slow, shimmering
		Drop: []Layers{LayerLead, LayerFifth, LayerPad},
		Shade: [nSections]Shade{
			secBuild:  {Dark: 0.3, Wash: 0.35},
			secThin:   {Wash: 0.45, Echo: 0.8, Room: 0.3, Pad: -1},
			secBreak:  {Open: -0.4, Dark: 0.55, Wash: 0.6, Room: 0.5},
			secReturn: {Open: 0.3, Wash: -0.2, Echo: -0.3, Lift: 1, Pad: 1},
		}}},
	"meadow": {Memory: NewMemory(0.4), Phrasing: Phrasing{PhraseMin: 8, PhraseMax: 12, BreakChance: 0.4, // light, open air
		Drop: []Layers{LayerLead, LayerPad, LayerDrums, LayerFifth},
		Shade: [nSections]Shade{
			secBuild:  {Open: -0.3, Dark: 0.25},
			secThin:   {Wash: 0.3, Echo: 0.6, Busy: -0.3, Pad: -1},
			secBreak:  {Open: -0.45, Dark: 0.45, Wash: 0.35},
			secReturn: {Open: 0.35, Wash: -0.2, Busy: 0.25, Pad: 1, Fill: true},
		}}},
	"forge": {Memory: NewMemory(0.5), Phrasing: Phrasing{PhraseMin: 8, PhraseMax: 12, BreakChance: 0.6, // heavy, hammering
		Drop: []Layers{LayerPad, LayerLead, LayerFifth, LayerDrums},
		Shade: [nSections]Shade{
			secBuild:  {Open: -0.4, Dark: 0.3},
			secThin:   {Open: -0.2, Echo: 0.5, Busy: -0.3, Lift: -1, Pad: -1},
			secBreak:  {Open: -0.6, Grit: 0.3, Dark: 0.35, Room: 0.3},
			secReturn: {Open: 0.35, Grit: 0.15, Wash: -0.3, Busy: 0.35, Pad: 1, Fill: true},
		}}},
	"void": {Memory: NewMemory(0.2), Phrasing: Phrasing{PhraseMin: 12, PhraseMax: 16, BreakChance: 0.5, // sparse, patient
		Drop: []Layers{LayerLead, LayerFifth, LayerPad},
		Shade: [nSections]Shade{
			secBuild:  {Dark: 0.45, Wash: 0.4},
			secThin:   {Dark: 0.3, Wash: 0.5, Echo: 0.8, Pad: -1},
			secBreak:  {Open: -0.5, Dark: 0.7, Wash: 0.6, Room: 0.5},
			secReturn: {Open: 0.2, Wash: -0.3, Echo: -0.3, Pad: 1},
		}}},
	"village": {Memory: NewMemory(0.5), Phrasing: Phrasing{PhraseMin: 8, PhraseMax: 12, BreakChance: 0.45, // lively, busy
		Drop: []Layers{LayerPad, LayerLead, LayerDrums, LayerFifth},
		Shade: [nSections]Shade{
			secBuild:  {Open: -0.3, Dark: 0.2, Busy: -0.2},
			secThin:   {Wash: 0.25, Echo: 0.5, Busy: -0.35, Pad: -1},
			secBreak:  {Open: -0.45, Dark: 0.4, Wash: 0.3},
			secReturn: {Open: 0.35, Wash: -0.3, Busy: 0.35, Pad: 1, Fill: true},
		}}},
	"stratosphere": {Memory: NewMemory(0.35), Phrasing: Phrasing{PhraseMin: 10, PhraseMax: 14, BreakChance: 0.4, // high, airy
		Drop: []Layers{LayerLead, LayerPad, LayerFifth},
		Shade: [nSections]Shade{
			secBuild:  {Dark: 0.3, Wash: 0.4},
			secThin:   {Wash: 0.45, Echo: 0.7, Lift: 1, Pad: -1},
			secBreak:  {Open: -0.4, Dark: 0.45, Wash: 0.6, Room: 0.5},
			secReturn: {Open: 0.3, Wash: -0.2, Echo: -0.3, Pad: 1},
		}}},
	"overworld": {Memory: NewMemory(0.45), Phrasing: Phrasing{PhraseMin: 8, PhraseMax: 12, BreakChance: 0.5, // open, travelling
		Drop: []Layers{LayerPad, LayerLead, LayerFifth, LayerDrums},
		Shade: [nSections]Shade{
			secBuild:  {Open: -0.3, Dark: 0.3},
			secThin:   {Wash: 0.3, Echo: 0.6, Busy: -0.25, Pad: -1},
			secBreak:  {Open: -0.5, Dark: 0.5, Wash: 0.4, Room: 0.3},
			secReturn: {Open: 0.35, Wash: -0.3, Busy: 0.3, Pad: 1, Fill: true},
		}}},
}

// builtinPhrasing and builtinMemory give a built-in mood row its
// temperament. They are called from the moods table's literal, not set in an
// init, so a package-level derive (initialized before any init runs) still
// gets them.
func builtinPhrasing(mood string) *Phrasing {
	t, ok := temperaments[mood]
	if !ok {
		return nil
	}
	return &t.Phrasing
}

func builtinMemory(mood string) *Memory {
	t, ok := temperaments[mood]
	if !ok {
		return nil
	}
	return &t.Memory
}

// TemperamentFor is a built-in mood's temperament. A derive already hands
// it on as Params.MoodPhrasing and MoodMemory, which play unless a host sets
// NoPhrasing or NoMemory; this is for setting Phrasing or Memory
// directly, say to vary one. Moods without one report false.
func TemperamentFor(mood string) (Temperament, bool) {
	t, ok := temperaments[mood]
	return t, ok
}

type section uint8

const (
	secBuild section = iota
	secHold
	secThin
	secBreak
	secReturn
	nSections
)

var sectionNames = [nSections]string{"build", "hold", "thin", "break", "return"}

func (s section) String() string { return sectionNames[s] }

// SectionNames are the phrase's sections in Phrasing.Shade's order.
func SectionNames() []string { return sectionNames[:] }

// change scales the restlessness in each section: a build states its line, a
// hold lets it drift, a thin frays it and a break holds still. A return's
// is the mood's ReturnDrift: by default it comes home unchanged.
var change = [nSections]float64{0.3, 1, 1.6, 0, 0}

// Tension coupling. Tension is read from Params.Tension, the game's. It was
// read from PulseGain, which a mood derives as the tension itself unless it
// curves pulse-gain of its own: then the pulse's level would move phrasing.
//   - A phrase is planned shorter as tension rises: by up to 40% at 1, and
//     never under 6 patterns, so the hold still outlasts the return.
//   - Restlessness rises with it: R × (1 + tension), at most 1.
//   - No break while tension is rising (it rose since the last boundary) or
//     at breakTension and up: the phrase goes from thin straight to return.
//   - The drums are never taken out or halved at drumsStay and up.
const (
	breakTension = 0.6
	drumsStay    = 0.5
	risingBy     = 0.004
)

// maxProg is the longest chord cycle. A chord is an index into the chords
// the generator draws: tonic (drawn twice as often), VI, iv.
const maxProg = 4

// maxLines is how many lead lines memory keeps: one per slot of the chord
// cycle, or one per grid of what is written. A theme of more grids shares
// them, and a grid that finds another's line there plays as written.
const maxLines = 32

var chordNames = [4]string{"i", "i", "VI", "iv"}

// shadeRows is how many rows a section's colour takes to glide in: about
// 3-4 s at these tempos.
const shadeRows = 8

type motifState struct {
	started  bool
	phr, mem bool // phrasing other than the identity; memory

	// One line per slot of the chord cycle; have marks the slots played.
	// A lead a grid wrote is kept by the grid and not the slot (line): it is
	// the grid's tune, whatever chord the bed has come round to.
	leads [maxLines]leadLine
	// wrote is the grid's lead each line began as, where a grid wrote it:
	// memory starts over when the grid's lead is no longer that
	wrote [maxLines]leadLine
	// a lead was stated on the line, a grid's or the generator's. A slot
	// first stated under a grid's lead has its pad and no lead of its own:
	// the grid's is kept on the grid's line.
	stated [maxLines]bool
	pads   [maxProg]padLine
	have   [maxProg]bool
	prog   [maxProg]int8 // the cycle's chords
	nProg  int
	// home is the phrase's theme, chords and lines, which a return restores
	homeLeads [maxLines]leadLine
	homeWrote [maxLines]leadLine
	// the line has a home lead; a grid's written lead is nobody's
	homeStated [maxLines]bool
	homePads   [maxProg]padLine
	homeHave   [maxProg]bool
	homeProg   [maxProg]int8
	homeNProg  int

	cyc   int // patterns since the cycle last started
	slot  int // the cycle slot this pattern plays
	line  int // where its lead is kept: the slot, or the grid that owns it
	chord int // its chord
	fresh bool
	// what this slot's lines were before this pattern changed them, so a
	// mid-pattern AtOnce change reshapes the same pattern from the same start
	prevLead leadLine
	// the slot's wrote as the pattern began, so a mid-pattern redo sees the
	// same change in the grid's lead that the boundary saw
	prevWrote leadLine
	// the line's stated as the pattern began, for the same redo
	prevStated bool
	// this pattern's lead is memory's version of one a grid wrote
	playsWritten bool
	prevPad      padLine

	sec    section
	secPos int // patterns into the section
	lens   [nSections]int
	phrase int

	tension, prevTension float64
	fill                 bool // this pattern ends in a fill into the next section
	held                 bool // tension held off this phrase's break

	// phrasing and memory as the last boundary took them (take)
	ph Phrasing
	me Memory

	sp Params // the params shaded for this pattern
	// the pattern as built, before a grid wrote over it or blanked its bed:
	// what a mid-pattern hand-back brings back (generated)
	built    [nTracks][rows]trackRow
	from, to Shade // the colour gliding out and the one gliding in
	glideIn  bool  // this pattern is the section's first: glide over its rows
	cur      Shade // the colour last pushed

	// what the last boundary did to each lane, for MotifTrace
	lastLead, lastPad string
	// the arc has just started afresh, and the mix stage has yet to be told
	restarted bool
	// arrangement is the layer table memory's lines were drawn under: the
	// table, not its name, so registering a name again starts afresh too
	arrangement *arrangement
}

// motifRow runs at every row: at a pattern boundary it moves the arc on and
// builds the pattern; at every row it pushes the section's colour to the
// voices.
func (s *Synth) motifRow() {
	if s.row == 0 {
		s.motif.advance(&s.params, s.pat, s.writing())
		if s.motif.restarted {
			// an arc starting afresh starts from no colour, not from where
			// the last one's had got to
			s.motif.restarted = false
			s.stage = busStage{}
		}
		s.motifBuild(s.pat)
	}
	s.pushShade(s.row)
}

// generatedLead puts the generator's lead back in the pattern from row on,
// when the grid whose lead memory was playing has gone mid-pattern: its
// version of that lead is in every row, and nothing else would take it out
// before the pattern ends.
func (s *Synth) generatedLead(pat, row int) {
	m := &s.motif
	m.playsWritten = false
	pats, l := drawPattern(m.sp, pat, m.drawChord())
	l.voice(&m.sp, &pats)
	copy(s.pats[trackLead][row:], pats[trackLead][row:])
}

// generated is what the generator plays in pat, as the pattern playing was
// built: under the arc the pattern kept from the build, on the cycle's chord
// in the section's colour with memory's lines, and otherwise its own draw.
// Building it again would not do: who wrote the lead may have changed since
// (a theme has just ended), and memory would decide the pad anew.
func (s *Synth) generated(pat int) [nTracks][rows]trackRow {
	if m := &s.motif; m.started {
		return m.built
	}
	return buildPatterns(s.params, pat)
}

// motifNow redoes the pattern for an AtOnce change mid-pattern. New
// phrasing or memory values are taken at once; turning either on or off
// waits for the boundary, where the arc starts afresh, and so does asking
// for a build.
func (s *Synth) motifNow(pat, row int) {
	m := &s.motif
	ph, me := m.ph, m.me
	phr, mem := m.take(&s.params)
	if phr != m.phr {
		m.ph = ph
	}
	if mem != m.mem {
		m.me = me
	}
	// a build newly asked for waits too: the boundary must still see the
	// request as new, or the arc would not start afresh into it
	if !ph.Build {
		m.ph.Build = false
	}
	// the section's colour under the phrasing just taken. A glide under way
	// keeps where it came from and ends here; with none, pushShade sets it,
	// and the voices and the bus stage smooth the step themselves.
	m.to = m.shade(m.sec)
	s.motifBuild(pat)
	s.pushShade(row)
}

// motifBuild builds the pattern: on the cycle's chord with memory, the
// generator's own without; in the section's colour, which with no phrasing
// is none and leaves the params as they are, bit for bit.
func (s *Synth) motifBuild(pat int) {
	m := &s.motif
	m.sp = m.shaded(s.params)
	var l lines
	s.pats, l = drawPattern(m.sp, pat, m.drawChord())
	s.drums = buildDrums(m.sp, pat)
	m.reshape(&m.sp, pat, &l, s.variedLead())
	m.playsWritten = l.lead.written
	l.voice(&m.sp, &s.pats)
	m.built = s.pats
}

// pushShade sets the voices, the reverb and the mix stage to the section's
// colour as of row, gliding from the last section's over shadeRows rows.
func (s *Synth) pushShade(row int) {
	m := &s.motif
	b := 1.0
	if m.glideIn {
		b = min(1, float64(row+1)/shadeRows)
	}
	lerp := func(a, c float64) float64 { return a + (c-a)*b }
	c := Shade{
		Open: lerp(m.from.Open, m.to.Open),
		Grit: lerp(m.from.Grit, m.to.Grit),
		Dark: lerp(m.from.Dark, m.to.Dark),
		Wash: lerp(m.from.Wash, m.to.Wash),
		Room: lerp(m.from.Room, m.to.Room),
		Echo: lerp(m.from.Echo, m.to.Echo),
	}
	m.cur = c
	p := &s.params
	grit := clamp(p.Grit+c.Grit, 0, 1)
	open := clamp(p.Open+c.Open, -1, 1)
	// the same targets apply() sets, shaded
	s.setKnobs(grit, open)
	room := p.Room
	room.Size = clamp(room.Size+c.Room, -1, 1)
	s.verb.setRoom(room)
	s.setStage(clamp(c.Dark, 0, 1), clamp(c.Wash, -1, 1), max(-1, c.Echo))
}

func clamp(x, lo, hi float64) float64 { return math.Max(lo, math.Min(hi, x)) }

// advance moves the arc and the chord cycle on a pattern, at a boundary. w is
// what is written there: under a theme that loops, a section waits for a pass
// to begin before it gives way to the next, so the arc turns where the
// written music does.
func (m *motifState) advance(p *Params, pat int, w writing) {
	T := clamp(p.Tension, 0, 1)
	secWas := m.sec
	started, wasPhr, wasMem, wasBuild := m.started, m.phr, m.mem, m.ph.Build
	phr, mem := m.take(p)
	// a host turning phrasing or memory on or off starts the arc afresh, and
	// so does a new arrangement while memory is on: memory's lines carry their
	// table's strikes (a held pad's one, the built-in pad's two), which the
	// new table's would not replace until a rare redraw. Without memory there
	// is nothing to replace, and the arc goes on.
	arr := arrangementFor(p.arrangement())
	// A phrasing that newly asks for a build is heard to: the arc starts
	// afresh into it. It is the request turning on that counts, whichever
	// mood's phrasing made it: a change to another mood that also builds
	// carries on, as any change of mood does, and taking the request back
	// leaves the arc where it is.
	first := !started || wasPhr != phr || wasMem != mem || (mem && m.arrangement != arr) || (phr && m.ph.Build && !wasBuild)
	if first {
		*m = motifState{started: true, restarted: true, phr: phr, mem: mem, ph: m.ph, me: m.me, tension: T, prevTension: T, arrangement: arr}
		m.plan(p, pat, true)
		m.from, m.to = m.shade(m.sec), m.shade(m.sec)
	} else {
		m.arrangement = arr
		m.prevTension, m.tension = m.tension, T
		m.secPos++
		m.cyc++
		for m.secPos >= m.lens[m.sec] && w.passStarts() {
			m.secPos = 0
			switch m.sec {
			case secBuild:
				m.saveHome()
			case secReturn:
				m.phrase++
				r := m.rng(p.Seed, uint64(m.phrase), 0x7a11)
				// a mood may let its theme wander between phrases: the lines
				// stay, under a new cycle of chords
				m.plan(p, pat, r.f() < m.churn())
				continue
			}
			m.sec++
			if m.sec == secBreak && m.lens[secBreak] > 0 {
				m.held = m.tension-m.prevTension > risingBy || m.tension >= breakTension
				if m.held {
					m.lens[secBreak] = 0
				}
			}
			if m.sec == secReturn {
				m.restoreHome()
			}
		}
	}
	if m.sec == secBreak {
		m.slot = 0 // a pedal: the cycle's first chord held through the break
	} else {
		m.slot = m.cyc % m.nProg
	}
	// the cycle drifts in a hold or thin: at its start, one chord may change
	if (m.sec == secHold || m.sec == secThin) && m.slot == 0 && m.cyc > 0 && m.nProg > 1 {
		r := m.rng(p.Seed, uint64(pat), 0xc40d)
		if r.f() < m.restless()*change[m.sec]*0.4 {
			k := 1 + r.n(m.nProg-1)
			was := m.prog[k]
			m.prog[k] = int8(chordDraw(*p, pat+k))
			// keep it a cycle: a drift to one chord throughout is undone
			same := true
			for i := range m.nProg {
				same = same && tonicOf(m.prog[i]) == tonicOf(m.prog[0])
			}
			if same {
				m.prog[k] = was
			}
		}
	}
	m.chord = int(m.prog[m.slot])
	if !m.mem {
		m.chord = chordDraw(*p, pat) // the generator's own
	}
	m.fresh = !m.have[m.slot]
	// a lead the generator draws under a grid is still its slot's
	m.line = m.slot
	if w.lead {
		m.line = w.at % maxLines
	}
	m.prevLead, m.prevPad = m.leads[m.line], m.pads[m.slot]
	m.prevWrote = m.wrote[m.line]
	m.prevStated = m.stated[m.line]

	if !first {
		// a new section, or the section's colour changed under it: another
		// mood's phrasing, or this one's colours or depth edited. The
		// layers follow the phrasing in force at once, and so must this.
		m.glideIn = m.sec != secWas || m.secPos == 0 || m.shade(m.sec) != m.to
		if m.glideIn {
			m.from, m.to = m.cur, m.shade(m.sec)
		}
	}
	// a fill into the next section, on the last pattern of this one
	next := m.nextSection()
	if next == secBreak && (m.tension-m.prevTension > risingBy || m.tension >= breakTension) {
		next = secReturn // the break will be held off
	}
	m.fill = m.secPos >= m.lens[m.sec]-1 && w.passEnds() && m.shade(next).Fill
}

// nextSection is the section after this one, skipping those planned empty.
func (m *motifState) nextSection() section {
	for s := m.sec + 1; s < nSections; s++ {
		if m.lens[s] > 0 {
			return s
		}
	}
	return secHold
}

// restless is how often a line changes now; without memory nothing does.
func (m *motifState) restless() float64 {
	return min(1, m.me.Restlessness*(1+m.tension))
}

// churn is the chance the next phrase brings a new chord cycle; without
// memory the cycle is never played, so it never changes.
func (m *motifState) churn() float64 {
	// capped after the knob, where the old 0.6 × restless() capped before
	// it: the two differ only when Restlessness × (1+tension) passes 1
	return min(1, m.me.CycleChurn*(1+m.tension))
}

func (m *motifState) saveHome() {
	m.homeLeads, m.homePads, m.homeHave = m.leads, m.pads, m.have
	m.homeWrote, m.homeStated = m.wrote, m.stated
	m.homeProg, m.homeNProg = m.prog, m.nProg
}

// restoreHome brings the home lines back for a return. A generator's lead
// on a line with no home is kept, and is the home from here on: the line's
// slot was first stated under a grid's lead, which is nobody's home, and
// coming home to nothing was a return with no lead. A written lead with no
// home is dropped as before, so the return states the grid's own line, or
// the generator's once the grid has gone.
func (m *motifState) restoreHome() {
	leads, stated := m.leads, m.stated
	m.leads, m.pads, m.have = m.homeLeads, m.homePads, m.homeHave
	m.wrote, m.stated = m.homeWrote, m.homeStated
	for i := range m.leads {
		if !m.homeStated[i] && stated[i] && !leads[i].written {
			m.leads[i], m.stated[i] = leads[i], true
			m.homeLeads[i], m.homeStated[i] = leads[i], true
		}
	}
	m.prog, m.nProg = m.homeProg, m.homeNProg
	m.cyc = 0
}

// shaded is p with the section's colour: the drums' busyness changes what
// the pattern plays; the rest reaches the voices through pushShade and is
// set here to match. The lead's register is arcRow's.
func (m *motifState) shaded(p Params) Params {
	sh := m.to
	p.DrumBusy = clamp(p.DrumBusy+sh.Busy, 0, 1)
	p.Open = clamp(p.Open+sh.Open, -1, 1)
	p.Grit = clamp(p.Grit+sh.Grit, 0, 1)
	p.Room.Size = clamp(p.Room.Size+sh.Room, -1, 1)
	return p
}

// reshape decides this pattern's lines: l arrives as the generator drew
// them, and leaves as what plays, which with memory is the slot's line
// repeated, varied or drawn afresh. written is the lead a grid wrote and
// lets memory shape, if one is playing: it stands where the generator's
// drawn lead would. It only reads the arc, so a mid-pattern call (applyNow)
// decides the same.
func (m *motifState) reshape(p *Params, pat int, l *lines, written *leadLine) {
	if !m.mem {
		m.lastLead, m.lastPad = "gen", "gen"
		// The generator's own pad takes a second strike only above a first.
		// A remembered one takes it regardless; the two are kept apart so
		// renders made before lines were one type stay as they were.
		if l.pad.on[0] || m.to.Pad <= 0 {
			padShade(&l.pad, m.to)
		}
		return
	}
	drawn := *l
	// the lead and the pad are each stated afresh on their own account: the
	// pad with its slot of the cycle, a written lead with its grid
	fresh := m.fresh
	if written != nil {
		drawn.lead = *written
		// a lead the grid has since changed, or newly handed over
		fresh = m.prevWrote != *written
	} else if m.prevLead.written {
		fresh = true // the grid's lead is gone: back to the generator's
	} else if !m.prevStated {
		// nothing was stated on this line, though its slot may have been: a
		// grid's lead stood there, kept on the grid's own line. Repeating
		// it, or coming home to it, would be a lead of no notes.
		fresh = true
	}
	r := m.rng(p.Seed, uint64(pat), 0x5eed)
	mult := change[m.sec]
	if m.sec == secReturn {
		mult = m.me.ReturnDrift
	}
	rate := m.restless() * mult
	k, n := m.slot, m.line
	m.leads[n], m.pads[k], m.wrote[n] = m.prevLead, m.prevPad, m.prevWrote
	switch {
	case fresh || m.fresh:
		m.lastLead, m.lastPad = "repeat", "repeat"
		if fresh {
			m.leads[n], m.wrote[n], m.stated[n] = drawn.lead, leadLine{}, true
			if written != nil {
				m.wrote[n] = *written
			}
			m.lastLead = "fresh"
		}
		if m.fresh {
			m.pads[k] = drawn.pad
			m.lastPad = "fresh"
		}
		m.have[k] = true
		// a slot's first statement is its home line, so a return brings back
		// what was heard there and not a new draw. A written lead's home is
		// the one the build left (saveHome), or else the grid's own.
		if !m.homeHave[k] {
			m.homePads[k], m.homeHave[k] = m.pads[k], true
			if written == nil {
				m.homeLeads[n], m.homeStated[n] = m.leads[n], true
			}
		}
		// A line a grid's lead stood on has no home yet. Once the grid has
		// gone, the generator's line that takes its place is it: without
		// one, a return came home to silence. The build's end used to save
		// a home (saveHome) before any return.
		if fresh && written == nil && !m.homeStated[n] {
			m.homeLeads[n], m.homeStated[n] = m.leads[n], true
		}
	case m.sec == secReturn && rate == 0:
		m.lastLead, m.lastPad = "home", "home"
	default:
		m.lastLead = m.decideLead(p, &drawn.lead, &r, rate)
		m.lastPad = m.decidePad(p, &drawn.pad, &r, rate)
	}
	l.lead, l.pad = m.leads[n], m.pads[k]
	// the section's pad colour is the pattern's, not the line's to keep
	padShade(&l.pad, m.to)
}

// padShade is the section's pad colour on a pad's line: the second strike
// out, or sounded a stacked tone above the first, within the tones its step
// allows (a {:strike 1} strike is the root again).
func padShade(pad *padLine, sh Shade) {
	switch {
	case sh.Pad < 0:
		pad.on[1] = false
	case sh.Pad > 0 && !pad.on[1] && pad.n > 1:
		pad.on[1], pad.voice[1] = true, int8((int(pad.voice[0])+1)%pad.toneCount(1))
	}
}

// fillRows is how many rows a fill takes, at the end of a pattern.
const fillRows = 4

// fillRow writes row i of a drum fill, which takes the pattern's last
// fillRows rows: the backbeat lane rising and ratcheting, a kick under its
// start. It plays even where the arc has the drums out, so a break can end in
// one, and at a floor gain, so the drums a low tension barely lets in still
// mark it. A mood with no drums playing gets none.
func fillRow(p *Params, drums *[nDrums][rows]drumHit, i int) {
	j := i - (rows - fillRows)
	if j < 0 || p.Groove == "" || p.DrumGain <= 0 {
		return
	}
	g := max(p.DrumGain, 0.3)
	drums[1][i] = drumHit{on: g * (0.5 + 0.12*float64(j)), onN: 1 + j/2}
	drums[2][i] = drumHit{}
	switch i {
	case rows - fillRows:
		drums[0][i] = drumHit{on: g}
	case rows - 1:
		drums[1][i].off, drums[1][i].offN = g*0.9, 3
	}
}

// rng is a decision stream apart from the generator's, keyed by the seed, an
// index and a salt, and warmed past xorshift's weak first draws.
func (m *motifState) rng(seed, i, salt uint64) rng {
	r := rng{seed*0xd1342543de82ef95 ^ (i+salt)*0x2545f4914f6cdd1d | 1}
	r.next()
	r.next()
	return r
}

// plan draws the next phrase's section lengths, shorter as tension rises.
// Only the first phrase can build, and only where the phrasing asks for it
// (Phrasing.Build); every other starts from the hold, which a return leads
// into. The first phrase, or one whose theme wanders, draws a new chord cycle
// from the generator's draws for the patterns ahead; otherwise the phrase
// keeps the home cycle. The identity phrasing plans one endless hold, its
// cycle drawn once.
func (m *motifState) plan(p *Params, pat int, newCycle bool) {
	r := m.rng(p.Seed, uint64(m.phrase), 0xa4c)
	if !m.phr {
		m.drawCycle(&r, p, pat)
		m.lens = [nSections]int{secHold: math.MaxInt}
		m.sec, m.secPos, m.cyc = secHold, 0, 0
		return
	}
	t := &m.ph
	lo, hi := max(t.PhraseMin, 5), max(t.PhraseMax, t.PhraseMin, 5)
	n := lo + r.n(hi-lo+1)
	n = max(6, int(math.Round(float64(n)*(1-0.4*m.tension))))
	first := m.nProg == 0
	m.cyc = 0
	m.lens = [nSections]int{}
	build := first && t.Build
	if build {
		m.lens[secBuild] = max(2, n/4)
		n -= m.lens[secBuild]
	}
	if r.f() < t.BreakChance {
		m.lens[secBreak] = 1 + r.n(2)
	}
	// the cycle is drawn after the sections, so its draws leave theirs alone
	if newCycle || first {
		m.drawCycle(&r, p, pat)
	}
	m.lens[secThin] = max(1, n/5)
	// With memory, a return plays the whole home cycle at least once, and the
	// hold the whole cycle, so the return is a cycle already heard. Without
	// it the cycle is never played, so it mustn't size the sections.
	cycle := 0
	if m.mem {
		cycle = m.homeNProg
	}
	m.lens[secReturn] = max(2, n/5, cycle)
	m.lens[secHold] = max(2, cycle, n-m.lens[secThin]-m.lens[secReturn])
	m.sec, m.secPos = secHold, 0
	m.held = false
	if build {
		m.sec = secBuild
	}
}

// drawCycle draws a chord cycle from the generator's draws for the patterns
// ahead, and makes it home.
func (m *motifState) drawCycle(r *rng, p *Params, pat int) {
	m.nProg = 2 + r.n(maxProg-1)
	same := true
	for i := range m.nProg {
		m.prog[i] = int8(chordDraw(*p, pat+i))
		same = same && tonicOf(m.prog[i]) == tonicOf(m.prog[0])
	}
	// a cycle of one chord is no cycle: the last moves off the first
	if same {
		if tonicOf(m.prog[0]) == 0 {
			m.prog[m.nProg-1] = int8(2 + r.n(2))
		} else {
			m.prog[m.nProg-1] = 0
		}
	}
	m.homeProg, m.homeNProg = m.prog, m.nProg
}

// tonicOf folds the two tonic draws together.
func tonicOf(c int8) int8 {
	if c == 1 {
		return 0
	}
	return c
}

// arcRow is the arc's hand on a row, once its notes are in place, whoever
// put them there: a layer the section takes out comes down, the lead takes
// the section's lift, and a fill is written over the drums. asWritten names
// layers to leave alone: a grid's own lanes, which play as written. octave
// is the register a grid has already put its lead in (Grid.LeadOctave): the
// lift is taken only as far as one octave from the lane, the two together.
//
// A build brings the dropped layers in one by one, last-listed first; a thin
// takes out the first listed and halves the next; a break leaves only the
// anchor. From drumsStay tension up the drums stay in whatever the section.
func (m *motifState) arcRow(p *Params, row int, asWritten Layers, octave int, pats *[nTracks][rows]trackRow, drums *[nDrums][rows]drumHit) {
	if !m.started {
		return
	}
	for tr := range nTracks {
		l := Layers(1) << trackLayer[tr]
		n := &pats[tr][row]
		if n.note == 0 || asWritten&l != 0 {
			continue
		}
		g := m.arcLevel(p, l)
		if g == 0 {
			*n = trackRow{}
			continue
		}
		n.gain *= g
		if tr == trackLead {
			lift := m.to.Lift
			if octave != 0 {
				// two octaves down is the bass lane's notes
				lift = max(-1, min(octave+lift, 1)) - octave
			}
			n.note += 12 * lift
		}
	}
	if asWritten&LayerDrums != 0 {
		return
	}
	if g := m.arcLevel(p, LayerDrums); g < 1 {
		for d := range drums {
			drums[d][row].on *= g
			drums[d][row].off *= g
		}
	}
	if m.fill {
		fillRow(p, drums, row)
	}
}

// arcLevel is the level this section leaves layer l at: 1 where the arc
// leaves it alone.
func (m *motifState) arcLevel(p *Params, l Layers) float64 {
	t := &m.ph
	k := len(t.Drop)
	out, half := 0, 0
	switch m.sec {
	case secBuild:
		// a build waiting on a pass to end (advance) stays at its last step
		out = k - k*min(m.secPos, m.lens[secBuild]-1)/(m.lens[secBuild]-1)
	case secThin:
		out, half = min(1, k), min(2, k)
	case secBreak:
		out = k
	}
	d := min(max(1-t.Ease, 0), 1)
	for i, x := range t.Drop {
		if x != l || (l == LayerDrums && m.tension >= drumsStay) {
			continue
		}
		switch {
		case i < out:
			return 1 - d
		case i < half:
			return 1 - 0.5*d
		}
	}
	return 1
}

// decideLead repeats, mutates or redraws the slot's lead line, and says which.
func (m *motifState) decideLead(p *Params, drawn *leadLine, r *rng, rate float64) string {
	x := r.f()
	switch {
	case x < rate*m.me.Leap:
		m.leads[m.line] = *drawn
		return "redraw"
	case x < rate:
		// toward the lead's density, so tension still thins a generated
		// line; a written one keeps to the number of notes it was given
		want := p.LeadDensity * rows
		if drawn.written {
			want = float64(drawn.count())
		}
		return m.leads[m.line].mutate(p, r, want)
	}
	return "repeat"
}

func (m *motifState) decidePad(p *Params, drawn *padLine, r *rng, rate float64) string {
	pad := &m.pads[m.slot]
	x := r.f()
	switch {
	case x < rate*m.me.Leap:
		*pad = *drawn
		return "redraw"
	case x < rate:
		// a strike in or out toward the pad's density, or a strike revoiced
		k := r.n(2)
		if k >= int(pad.n) {
			return "repeat" // a held pad's one strike: nothing to add
		}
		want := p.PadDensity * 2
		count := 0
		for _, on := range pad.on {
			if on {
				count++
			}
		}
		switch {
		case float64(count) < want-0.5 && !pad.on[k]:
			pad.on[k], pad.voice[k] = true, int8(r.n(pad.toneCount(k)))
			return "add"
		case float64(count) > want+0.5 && pad.on[k]:
			pad.on[k] = false
			return "drop"
		case pad.on[k]:
			pad.voice[k] = int8((int(pad.voice[k]) + 1 + r.n(2)) % pad.toneCount(k))
			return "revoice"
		}
	}
	return "repeat"
}

// mutate makes one bounded edit to the line: shift a note a degree or two,
// drop or add a note (toward want notes), rotate by a row or two, invert a
// step, or move a note an octave. A generated line stays in the generator's
// range, and a written one within a grid's degrees.
func (l *leadLine) mutate(p *Params, r *rng, want float64) string {
	n := len(p.Scale)
	lo, hi := 3, 2*n+3
	if l.written {
		lo, hi = 0, Degrees-1
	}
	var idx [rows]int
	count := 0
	for i, on := range l.on {
		if on {
			idx[count] = i
			count++
		}
	}
	if count == 0 {
		if want < 0.5 {
			return "repeat"
		}
		i := r.n(rows)
		l.on[i], l.deg[i] = true, int8(max(lo, min(n+r.n(n), hi)))
		return "add"
	}
	pick := idx[r.n(count)]
	op := r.n(6)
	if float64(count) > want+1.5 {
		op = 1
	} else if float64(count) < want-1.5 {
		op = 2
	}
	clamp := func(d int) int8 { return int8(max(lo, min(d, hi))) }
	switch op {
	case 0:
		d := 1 + r.n(2)
		if r.n(2) == 0 {
			d = -d
		}
		l.deg[pick] = clamp(int(l.deg[pick]) + d)
		return "shift"
	case 1:
		if count > 1 {
			l.on[pick] = false
			return "drop"
		}
		return "repeat"
	case 2:
		if count == rows {
			return "repeat"
		}
		i := r.n(rows)
		for l.on[i] {
			i = (i + 1) % rows
		}
		// near the note before it, or the line's first note
		near := l.deg[idx[0]]
		for j := i - 1; j >= 0; j-- {
			if l.on[j] {
				near = l.deg[j]
				break
			}
		}
		l.on[i], l.deg[i] = true, clamp(int(near)+r.n(3)-1)
		return "add"
	case 3:
		k := 1 + r.n(2)
		if r.n(2) == 0 {
			k = rows - k
		}
		var on [rows]bool
		var deg [rows]int8
		for i := range rows {
			on[(i+k)%rows], deg[(i+k)%rows] = l.on[i], l.deg[i]
		}
		l.on, l.deg = on, deg
		return "rotate"
	case 4:
		// mirror a note about the one before it: a step up becomes a step down
		for j := pick - 1; j >= 0; j-- {
			if l.on[j] {
				l.deg[pick] = clamp(2*int(l.deg[j]) - int(l.deg[pick]))
				return "invert"
			}
		}
		fallthrough
	default:
		d := int(l.deg[pick])
		if d+n <= hi && (d-n < lo || r.n(2) == 0) {
			d += n
		} else if d-n >= lo {
			d -= n
		}
		l.deg[pick] = int8(d)
		return "octave"
	}
}

// chordDraw is the chord buildPatterns draws for a pattern: its first draw,
// repeated here. TestPatternChordMatches holds the two together.
func chordDraw(p Params, pat int) int {
	r := rng{p.Seed ^ uint64(pat)*0x9e3779b97f4a7c15 | 1}
	return r.n(4)
}

// chordAt is the note a chord stands for in p. VI and iv are the tones two
// and four degrees below the root, which a five-note scale also has.
func chordAt(p Params, k int) int {
	return p.Root + [4]int{0, 0, scaleTone(p.Scale, -2), scaleTone(p.Scale, -4)}[k]
}

// MotifState is where the arc is, for a trace.
type MotifState struct {
	Section   string  // "hold" under the identity phrasing
	Phrase    int     // phrases since the start
	Lead, Pad string  // what the last boundary did to each line
	Chord     string  // this pattern's chord
	Cycle     string  // with memory, the phrase's chord cycle, this pattern's slot bracketed
	Tension   float64 // as the arc read it
	Fill      bool    // this pattern ends in a fill
	Held      bool    // tension held off this phrase's break
}

// MotifTrace reports where the arc is and what the last boundary did to the
// lead and pad lines. Under the identity phrasing, with or without memory, it
// is phrase 0 in a hold, and the chord and tension are reported whether or
// not either is set. It reads the audio thread's state unsynchronised and
// allocates: for an offline render that calls it between Reads, not for a
// live host.
func (s *Synth) MotifTrace() MotifState {
	m := &s.motif
	if !m.started {
		return MotifState{Section: secHold.String(), Lead: "gen", Pad: "gen"}
	}
	var b strings.Builder
	for i := range m.nProg * b2i(m.mem) {
		if i > 0 {
			b.WriteByte('-')
		}
		name := chordNames[m.prog[i]]
		if i == m.slot && m.sec != secBreak {
			name = "[" + name + "]"
		}
		b.WriteString(name)
	}
	return MotifState{
		Section: m.sec.String(), Phrase: m.phrase, Lead: m.lastLead, Pad: m.lastPad,
		Chord: chordNames[m.chord], Cycle: b.String(), Tension: m.tension,
		Fill: m.fill, Held: m.held,
	}
}

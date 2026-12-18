// Package engine is undertone's generative-ambience engine: a stack-of-unit-
// opcodes synth VM, a tracker-style sequencer, and the game-state -> music
// parameter derivation, all deterministic from a seed.
//
// The package boundary exists so more than one front end can drive the same
// engine: the CLI in ../cmd/undertone, and the let-go binding in ../letgo,
// which moves the derivation layer into lg (lg is the control language, Go is
// the DSP engine). The package imports nothing from let-go.
package engine

import (
	"bufio"
	"bytes"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"math"
	"os"
	"slices"
	"sync/atomic"
	"time"
)

var industrialKit = kit{{slam, 33}, {clank, 50}, {tick, 84}}

// ---- parameters: the (seed, depth) -> music map ----
// The kaiju-elements trick: taste lives in hand-tuned option tables,
// the seed just picks. Depth darkens the pick.

type Params struct {
	BPM         float64
	Root        int   // MIDI, chord anchor
	Scale       []int // semitone intervals
	DroneGain   float64
	FifthGain   float64 // second drone at the fifth; thickens with depth
	PadDensity  float64
	LeadDensity float64
	AirGain     float64
	PulseGain   float64 // tension pulse track level (0 = silent)
	FifthOffset int     // second drone's interval from the chord, usually below; slides dissonant with tension
	LeadLift    int     // semitones added to lead notes (overworld sparkle register)
	LeadName    string  // which lead plays on the lead track
	LeadGate    int     // gate rows for the lead (sustained leads want > 1)
	Palette     Palette // the mood's patch bank
	Seed        uint64

	// Drums (drums.go); a mood without a groove leaves them off.
	Groove   string  // a grooveLib name; "" plays no drums
	DrumGain float64 // scales every drum hit
	DrumBusy float64 // 0..1: chance each ? step in the groove plays
	Swing    float64 // 0..0.25: how far past halfway the off 16th lands

	// Grit roughens the patches built to take it, 0..1: more drive, fewer
	// bits, a lower hold rate, more resonance. Moods derive it from
	// tension; patches without those units ignore it.
	Grit float64

	// Open moves the svf filters' cutoffs, -1..1: up to two octaves up or
	// down. Moods derive it from level, so a mood can open or close as a game
	// goes deeper; patches without an svf ignore it.
	Open float64

	// Room shapes the reverb that the whole mix sends to; the zero Room is
	// the long, dark room every mood had before rooms were a choice.
	Room Room

	// Mute silences layers at the mix, for listening to a mood a layer at a
	// time. A muted layer still plays, unheard, so the patterns and the rng
	// draws are those of the full mix; zeroing a density or gain instead would
	// change what every other layer plays.
	Mute Layers
	// Arrangement names the layer table the generator plays (layers.go):
	// "" is the built-in six, and a named one replaces some of their slots
	// and keeps the rest. Experimental: the table is the engine's own, and
	// which names exist may change.
	Arrangement string
	// MoodArrangement is the mood's own layers (MoodSpec.Layers), which a
	// derive registers and sets; "" is a mood with none. It plays where
	// Arrangement is "", so a host's pick plays over the mood's, and a mood
	// without layers clears the last mood's. Experimental, as Arrangement is.
	MoodArrangement string
	// Level and Tension are where the game stands, as the derive that made
	// these settings saw it. The mood's lines have already turned them into
	// the levels and chances above, so setting one alone moves none of
	// those: only what reads them directly, an arrangement's own knobs
	// (ArrangementSpec.Knobs). Experimental, as Arrangement is. A second
	// axis, dread say, would be one more field here.
	Level, Tension float64

	// LeadDB, PadDB and BassDB trim the lead, the pad and a theme's grid bass,
	// in dB, to balance a mix without re-authoring a patch. They are offsets,
	// not gains, so that 0, the value of every caller that never sets one,
	// plays exactly as before. They scale each note as it is struck rather
	// than a voice at the mix, because the grid bass once played on the
	// fifth's voice; an AtOnce change fades notes already sounding to the new
	// level.
	LeadDB, PadDB, BassDB float64
	// Feel plays authored notes, a grid's or a theme's lead and bass, less
	// evenly, 0..1 (feel.go): louder on the strong beats, a harder note
	// brighter and longer, each note a little different in tone and tuning,
	// and each starting a little after its row by an amount that wanders. 0
	// plays every note alike and on its row, as before Feel. It reaches the
	// lead and the bass, whether a grid wrote the note or the generator drew
	// it.
	Feel float64

	// MoodLeadDB and MoodPadDB are the mood's own trims, which a derive sets.
	// They add to LeadDB and PadDB rather than sharing them, so a mood's
	// balance and a game's mix on top are separate: a game that turns the
	// lead down keeps each mood's correction, and a mood change replaces
	// the mood's trims without resetting the game's.
	MoodLeadDB, MoodPadDB float64

	// Phrasing and Memory, when set, turn on the phrase arc and motif memory
	// (motif.go), each without the other: a spike, off by default, so nil
	// plays as before.
	Phrasing *Phrasing
	Memory   *Memory

	// MoodPhrasing and MoodMemory are the mood's own, which a derive sets.
	// They play where Phrasing or Memory is nil, unless a host turns them
	// off with NoPhrasing and NoMemory. Like the trims, the mood's and the
	// host's are kept apart, so a mood change brings its own temperament
	// without undoing what the host turned off. Off is the zero value's
	// opposite so that a mood plays its temperament unless asked not to.
	MoodPhrasing *Phrasing
	MoodMemory   *Memory
	NoPhrasing   bool
	NoMemory     bool
}

// dbGain is a trim in dB as a gain factor; 0 dB returns exactly 1, so an
// untrimmed note's gain is the same float it always was.
func dbGain(db float64) float64 {
	if db == 0 {
		return 1
	}
	return math.Pow(10, db/20)
}

// trimGain is a game's trim and a mood's together as a gain factor, held to
// the range one trim has.
func trimGain(game, mood float64) float64 {
	return dbGain(max(-60, min(game+mood, 12)))
}

// Layers is a set of the music's layers, one bit each.
type Layers uint8

const (
	LayerDrone Layers = 1 << iota // the first six tracks, in track order
	LayerFifth
	LayerPad
	LayerLead
	LayerAir
	LayerPulse
	LayerDrums
	// LayerBass is the grid's bass, track 7. It comes after the drums so that
	// no earlier layer's bit moves; trackLayer maps tracks to bits.
	LayerBass
)

// leadDef is one entry in the lead-instrument library.
type leadDef struct {
	name  string
	patch Patch
	gate  int
}

var leadLib = map[string]leadDef{
	"bell":    {"bell", bell, 1},
	"chime":   {"chime", chime, 1},
	"clang":   {"clang", clang, 1},
	"kalimba": {"kalimba", kalimba, 1},
	"reed":    {"reed", reed, 3},
	"pluck":   {"pluck", pluck, 1},
}

// leadTrim scales a lead voice in the generator's mix, so a quiet patch is
// not lost under the bed. Chosen by ear on the lead-level tuner (2026-10-10):
// the pluck sat about 23 dB under the bell at equal gain and is raised 10 dB.
// Every built-in lead needs an entry: one missing plays at leadGain's 1.
var leadTrim = map[string]float64{
	"bell": 1, "chime": 1, "clang": 1, "kalimba": 1, "reed": 1, "pluck": 3.162,
}

// leadGain is a lead's trim. No lead plays at 0, and a registered one at 1,
// unmeasured, its patch's out gain standing in for a trim. It reads no
// registry: it runs on the audio thread, which takes no locks.
func leadGain(name string) float64 {
	if t, ok := leadTrim[name]; ok {
		return t
	}
	if name == "" {
		return 0
	}
	return 1
}

// mood-weighted audition lists; the seed picks (kaiju trick applied to
// timbre: two seeds differ in instrument, not just notes)
var dungeonLeads = []string{"bell", "chime", "chime", "clang", "kalimba", "pluck", "pluck"}
var overworldLeads = []string{"bell", "bell", "kalimba", "kalimba", "reed", "pluck", "pluck"}
var meadowLeads = []string{"bell", "kalimba", "kalimba", "reed", "pluck", "pluck"}
var auroraLeads = []string{"chime", "chime", "bell", "bell", "kalimba"}
var villageLeads = []string{"kalimba", "kalimba", "pluck", "pluck", "reed"}
var rustLeads = []string{"clang", "clang", "pluck", "chime"}
var voidLeads = []string{"chime", "chime", "clang"}

// pickLead draws from a separate rng stream so the pattern content for a
// given seed is unchanged — only the instrument varies. A mood without leads
// leaves LeadName empty, and the lead track stays silent.
func pickLead(p *Params, names []string) {
	if len(names) == 0 {
		return
	}
	r := rng{p.Seed*0x9e3779b97f4a7c15 + 0x1eadf00d | 1}
	ApplyLead(p, names[r.n(len(names))])
}

func ApplyLead(p *Params, name string) {
	if d, ok := lookupLead(name); ok {
		p.LeadName, p.LeadGate, p.Palette.Lead = d.name, d.gate, d.patch
	}
}

// ApplyBass gives the bass lane of a grid or theme a lead instrument's patch,
// as ApplyLead gives the lead one, at a gain that puts it level with the
// string it replaces; a registered lead, which has not been measured, plays
// at gridBassGain, 3.4 times its out. An unknown name changes nothing, and the bass stays the
// palette's own, or the string every bass was before. The lane keeps its own
// two-row gate whatever the instrument: a bass note is held, not struck. The
// choice lives in the palette, so a new palette (a mood change) brings its own
// bass back; a theme's Bass outlasts that, for as long as the theme plays.
func ApplyBass(p *Params, name string) {
	if d, ok := lookupLead(name); ok {
		p.Palette.Bass, p.Palette.bassGain = d.patch, gridBassVoiceGain[d.name]
	}
}

// Palette is a mood's patch bank: mood = patches + a point in parameter space.
type Palette struct {
	Drone, Fifth, Pad, Lead, Air, Pulse Patch
	// Bass is what a theme's bass lane plays. Nil plays gridBass, the string
	// bass every theme had before a palette could choose, so a palette that
	// names none sounds as it did.
	Bass Patch
	Kit  kit // zero: drumKit
	// bassGain is the bass lane's gain when ApplyBass chose Bass; zero plays
	// gridBassGain. It is the palette's, not the params', so a palette
	// replaced after ApplyBass does not keep the old voice's level.
	bassGain float64
}

// bass is the patch a theme's bass lane plays.
func (pl Palette) bass() Patch {
	if pl.Bass == nil {
		return gridBass
	}
	return pl.Bass
}

var dungeonPalette = Palette{Drone: drone, Fifth: pad, Pad: pad, Lead: bell, Air: air, Pulse: pulse}
var overworldPalette = Palette{Drone: bed, Fifth: pad, Pad: pad, Lead: bell, Air: breeze, Pulse: pulse}
var auroraPalette = Palette{Drone: bed, Fifth: veil, Pad: veil, Lead: bell, Air: breeze, Pulse: pulse}
var rustPalette = Palette{Drone: rust, Fifth: smear, Pad: smear, Lead: bell, Air: hiss, Pulse: grind, Kit: industrialKit}
var voidPalette = Palette{Drone: abyss, Fifth: pad, Pad: murk, Lead: bell, Air: rumble, Pulse: pulse}
var stratospherePalette = Palette{Drone: bed, Fifth: haze, Pad: haze, Lead: bell, Air: breeze, Pulse: pulse}

var scalesByDarkness = [][]int{
	{0, 2, 3, 5, 7, 9, 10}, // dorian
	{0, 2, 3, 5, 7, 8, 10}, // aeolian
	{0, 1, 3, 5, 7, 8, 10}, // phrygian
}

var scalesByBrightness = [][]int{
	{0, 2, 4, 5, 7, 9, 10}, // mixolydian
	{0, 2, 4, 5, 7, 9, 11}, // major
	{0, 2, 4, 6, 7, 9, 11}, // lydian
}

var scalesForVillage = [][]int{
	{0, 2, 4, 5, 7, 9, 10}, // mixolydian
	{0, 2, 4, 5, 7, 9, 11}, // major
}

var scalesForAurora = [][]int{
	{0, 2, 4, 6, 7, 9, 11}, // lydian, all the way up
}

// Void starts where the dungeon ends and goes one mode darker.
var scalesForVoid = [][]int{
	{0, 1, 3, 5, 7, 8, 10}, // phrygian
	{0, 1, 3, 5, 6, 8, 10}, // locrian
}

var scalesForRust = [][]int{
	{0, 1, 3, 5, 7, 8, 10}, // phrygian
	{0, 1, 3, 5, 7, 8, 10}, // phrygian
	{0, 1, 3, 5, 6, 8, 10}, // locrian
}

// Pentatonic scales, for a mood to name in its scales; no built-in mood
// uses them yet.
var (
	majorPentatonic = []int{0, 2, 4, 7, 9}
	minorPentatonic = []int{0, 3, 5, 7, 10}
)

// The meadow stays major longer and turns lydian only high up: its
// brightness is register and air, not the mode.
var scalesForMeadow = [][]int{
	{0, 2, 4, 5, 7, 9, 11}, // major
	{0, 2, 4, 5, 7, 9, 11}, // major
	{0, 2, 4, 6, 7, 9, 11}, // lydian
}

// tenseOffset slides the second drone's interval toward dissonance: the
// mood's calm interval, then tritone, then minor-ninth territory.
func tenseOffset(calm int, t float64) int {
	// A voice floating above the chord (aurora) sours in place, an octave
	// up, rather than dropping more than an octave to reach the dissonance.
	up := 0
	if calm > 0 {
		up = 12
	}
	switch {
	case t >= 0.75:
		return -11 + up
	case t >= 0.4:
		return -6 + up
	}
	return calm
}

// ---- generative sequencer ----

type rng struct{ s uint64 }

func (r *rng) next() uint64 {
	r.s ^= r.s << 13
	r.s ^= r.s >> 7
	r.s ^= r.s << 17
	return r.s
}
func (r *rng) f() float64  { return float64(r.next()>>11) / (1 << 53) }
func (r *rng) n(m int) int { return int(r.next() % uint64(m)) }

const rows = 16
const nTracks = 7 // drone, fifth, pad, lead, air, pulse, bass

// trackLayer is each track's layer: its bit in Layers, its index in
// LayerLevels and NoteEvent.Layer. The first six match their track; the
// bass track came after the drums had taken bit 6, so it is layer 7, and
// nothing may assume a track's index is its layer.
var trackLayer = [nTracks]int{0, 1, 2, 3, 4, 5, 7}

type trackRow struct {
	note     int
	gain     float64
	gateRows int
	patch    Patch
}

// buildPatterns fills one pattern (16 rows x nTracks) from Params.
// Chord drifts between tonic, VI, and iv each pattern; the lead walks the
// scale — per-pattern reseeding is the gradual-mutation mechanism.
func buildPatterns(p Params, pat int) [nTracks][rows]trackRow {
	out, l := drawPattern(p, pat, -1)
	l.voice(&p, &out)
	return out
}

// leadLine is a lead's line for a pattern, as scale tones. One the generator
// drew counts from the chord, so a repeat follows the chord the pattern
// draws. One a grid wrote counts from the grid's lead base, tone 0 being
// degree 1, and is voiced as a grid's lead is: the two sit in different
// registers at different levels, the generator's in the bed and a written
// one in front of it.
type leadLine struct {
	on      [rows]bool
	deg     [rows]int8
	written bool
	// octave is a written line's register, from its grid (Grid.LeadOctave):
	// it travels with the line so memory's version of it sounds where the
	// grid put it.
	octave int8
}

// count is how many notes the line holds.
func (l *leadLine) count() (n int) {
	for _, on := range l.on {
		if on {
			n++
		}
	}
	return n
}

// padLine is the pad's strikes, at most two, each an index into the
// stacked tones 0, 2, 4 at its row, ringing gate rows. n is how many strikes
// the pad's layer has: the built-in pad strikes at rows 0 and 8 for 6 rows,
// and memory and the arc's shade only turn on a strike the layer has.
type padLine struct {
	on    [2]bool
	voice [2]int8
	row   [2]int8
	gate  [2]int8
	tones [2]int8 // the chord tones each strike may voice: its {:strike n}
	n     int8
}

// toneCount is how many chord tones strike k may voice: its step's
// {:strike n}, 3 for a line drawn before strikes carried it.
func (pl *padLine) toneCount(k int) int {
	if t := pl.tones[k]; t > 0 {
		return int(t)
	}
	return 3
}

// lines is a pattern's melody before it is voiced: the chord it stands on,
// 0..3 as the generator draws it, and the lead's and pad's lines. The
// generator draws them, memory (motif.go) repeats and varies them, and voice
// turns whichever it is given into notes.
type lines struct {
	chord int
	lead  leadLine
	pad   padLine
}

// voice writes the lead's and pad's notes into a pattern.
func (l *lines) voice(p *Params, out *[nTracks][rows]trackRow) {
	chord := chordAt(*p, l.chord)
	for k := range l.pad.n {
		row := l.pad.row[k]
		out[2][row] = trackRow{}
		if l.pad.on[k] {
			// Every other tone: a triad in seven tones. In five it is the
			// open voicing pentatonic music uses: root, third and sixth in
			// major pentatonic, a stack of fourths in minor.
			out[2][row] = trackRow{chord + p.Scale[2*l.pad.voice[k]], 0.7 * trimGain(p.PadDB, p.MoodPadDB), int(l.pad.gate[k]), p.Palette.Pad}
		}
	}
	g := 0.55 * leadGain(p.LeadName) * trimGain(p.LeadDB, p.MoodLeadDB)
	for i := range rows {
		out[3][i] = trackRow{}
		switch {
		case !l.lead.on[i]:
		case l.lead.written:
			out[3][i] = gridLeadRow(p, int(l.lead.deg[i])+1, int(l.lead.octave))
		default:
			out[3][i] = trackRow{chord + scaleTone(p.Scale, int(l.lead.deg[i])) + p.LeadLift, g, p.LeadGate, p.Palette.Lead}
		}
	}
}

// drawPattern is the generator: the pattern's drone, fifth, air and pulse as
// notes, and its lead and pad as lines for voice. chordIdx chooses the chord,
// 0..3, or leaves it to the pattern's own draw for -1. The draw is taken
// either way, so the rest of the pattern draws the same numbers (motif.go's
// chord cycles).
func drawPattern(p Params, pat, chordIdx int) (out [nTracks][rows]trackRow, l lines) {
	r := rng{p.Seed ^ uint64(pat)*0x9e3779b97f4a7c15 | 1}
	// VI and iv are the tones two and four degrees below the root, which a
	// five-note scale also has: in major pentatonic they are V and II.
	k := r.n(4)
	if chordIdx >= 0 {
		k = chordIdx
	}
	l.chord = k
	drawLayers(arrangementFor(p.arrangement()), &p, &r, pat, chordAt(p, k), &out, &l)
	if drawTap != nil {
		drawTap(r)
	}
	return out, l
}

// drawTap, when set (by the pattern golden), is handed the generator's random
// stream as drawPattern finishes. Its state pins how many numbers a pattern
// drew, which the notes alone cannot show when the last draws sound nothing.
var drawTap func(rng)

// ---- synth: io.Reader producing 16-bit LE stereo ----

type Synth struct {
	// the sound engine: voices, buses, shots, levels and meters (kernel.go,
	// with voice.go, patches.go and reverb.go).
	// What is below this field is the music layer's.
	kernel

	params        Params
	next          atomic.Pointer[paramCmd] // staged; applied at the next pattern boundary
	cur           atomic.Pointer[paramCmd] // params, published for other goroutines (resolveDegree)
	paramSeq      atomic.Uint64            // the last seq handed to a parameter change
	applied       uint64                   // seq of the change in params; the audio thread's own
	samplesPerRow int
	// touch is how each authored note of the pattern is struck, by lane and
	// row (feel.go); applyGrid fills it, and a fresh pattern clears it.
	touch [2][rows]stroke
	// lateBy is how many frames after its row each authored note starts, by
	// lane and row, and late the note of each lane that is waiting to
	// (feel.go).
	lateBy   [2][rows]int
	late     [2]lateNote
	rowLeft  int
	row, pat int
	pats     [nTracks][rows]trackRow

	// drum lanes (drums.go), silent in moods without a groove
	drums   [nDrums][rows]drumHit
	offLeft [nDrums]int // frames until each lane's off 16th; 0 = none armed
	offGain [nDrums]float64
	offSeed [nDrums]uint64
	offN    [nDrums]int // how many times the armed off 16th ratchets
	rat     [nDrums]ratchet
	// an off 16th's flam grace, armed as offLeft is; an on 16th's plays
	// from flamsAhead instead
	graceLeft [nDrums]int
	graceGain [nDrums]float64
	graceSeed [nDrums]uint64
	// owner of the last row stepped (ownGen, ownGrid, ownTheme) and the row
	// its grid's polymetric lanes count from
	owner, runFrom int
	runStart       atomic.Int64 // runFrom, for RunStart to read from another goroutine
	// the next row has no row before it to lead its flams in from: the
	// synth's first, or a theme's
	leadIn bool
	graced bool // the next row's graces have played

	// hand-written pattern (grid.go): nil plays the generator alone
	grid atomic.Pointer[Grid]
	// staged by Rewind, for the audio thread to take at the next block
	rewind atomic.Bool
	// cut is set from a theme start or a Rewind until the row it restarts
	// on steps. Flams can hold that row back, and until it steps the row
	// counters name a row that never sounded.
	cut bool

	// authored themes (theme.go): themeCmd is staged by PlayTheme; the rest
	// belongs to the audio thread, except the two counters ThemePlaying reads
	themeCmd            atomic.Pointer[themeCmd]
	endCmd              atomic.Pointer[endCmd] // staged by EndTheme
	themeEndAt          int                    // the absolute row (pat*rows+row) EndTheme ends the theme before
	themeEnds           bool                   // whether themeEndAt is set for the playing theme
	themeGen, themeDone atomic.Int64
	theme               *Theme
	themeAt             int
	themeOf             int64
	themeFresh          bool // the theme's first grid has not stepped yet
	themePass           int  // how many times the theme has played through
	// staged by ReviseTheme: one to land at the next row, and one waiting
	// for a grid or a loop, which the audio thread keeps in revise
	reviseNow, reviseLater atomic.Pointer[reviseCmd]
	revise                 *reviseCmd
	silent                 bool
	now                    atomic.Pointer[paramCmd] // staged for the next block (AtOnce)
	glide                  glide                    // a change on its way over time (glide.go)
	rowLog                 rowLog
	notes                  noteRing // notes started, for a host to draw (notes.go)
	motif                  motifState
	// the row stepped last, which the drum countdowns fire within: not
	// s.row-1 after a theme cuts the pattern short
	stepRow, stepPat int
	// bedWas is the bed layers the generator played on the last row stepped,
	// so a row that gains one mid-pattern can re-sound it (resumeBed)
	bedWas Layers

	// sweep counts the boundary mailbox being emptied, twice each time, and
	// swept is the pattern after the last boundary to do so (SetParameters)
	sweep, swept atomic.Int64
}

func NewSynth(p Params) *Synth {
	// The reverb's lines (about 200 KB) are allocated here for every synth,
	// even one whose mood never sends to it: a mood or one-shot that does may
	// arrive at any pattern boundary, on the audio thread, which must not
	// allocate them.
	s := &Synth{kernel: kernel{voices: make([]Voice, nTracks), verb: newReverb()}, leadIn: true}
	// each track's voice is metered as its layer, and can be muted as it
	s.muted, s.chanOf, s.drumChan = make([]bool, nTracks), trackLayer[:], layerDrums
	s.notes.epoch = newEpoch()
	// Every voice's unit states too (about 80 KB), for the same reason: left
	// to its first note, a voice allocated on the audio thread whenever that
	// came, a lead with a low density many patterns in. And a string's line
	// for each track and one-shot voice (about 300 KB): any of them may be
	// given a plucked patch. No drum is a string.
	n := len(s.voices) + len(s.dvoices) + len(s.fx.shots)
	states := make([]ustate, n*maxUnits)
	lines := make([]float64, (len(s.voices)+len(s.fx.shots))*maxPluckLine)
	i := 0
	for _, vs := range [][]Voice{s.voices, s.fx.shots[:], s.dvoices[:]} {
		for j := range vs {
			vs[j].units = states[i*maxUnits : i*maxUnits : (i+1)*maxUnits]
			if (i+1)*maxPluckLine <= len(lines) {
				vs[j].line = lines[i*maxPluckLine : (i+1)*maxPluckLine : (i+1)*maxPluckLine]
			}
			i++
		}
	}
	s.clock.now = time.Now
	s.musicLevel.init()
	s.sfxLevel.init()
	s.apply(&paramCmd{p: p.owned()})
	return s
}

// Landing is where a change will land, as the synth planned it when asked.
type Landing struct {
	// Pattern and Row are the first row to play the change, in Position's
	// count.
	Pattern, Row int
	// At is the boundary it waits for: the one asked for, unless Bounded.
	At At
	// Bounded is whether the request was moved to a later boundary, the
	// change having none of the kind asked for.
	Bounded bool
}

// SetParameters changes the parameters, landing at the boundary asked for,
// and says where that is. Safe to call from any goroutine.
//
// AtNextPattern takes effect as the next pattern starts (the
// undertone/set-parameters contract). Parameters have no boundary between a
// pattern's and at once, so AtNextRow, AtNextGrid and AtNextLoop are bounded
// to AtNextPattern.
//
// AtOnce applies p within nowBlock frames: for an editor, or a game
// switching scenes, where a mood change should be heard at once. The rest of
// the pattern is redrawn from p, and each track moves to the note p would be
// sounding by now, fading over fadeFrames so the switch does not click. A
// change staged for the boundary is dropped, since p is newer and complete:
// otherwise it would land at the boundary and undo p.
//
// The Landing is the plan as of the call. A newer change replaces one still
// waiting, which then never lands. A Rewind or a theme starting cuts the
// pattern short, so the change lands sooner, on the pattern the Landing
// named. AtOnce's is the row sounding as of the call, which the block's few
// ms may carry into the next.
func (s *Synth) SetParameters(p Params, at At) Landing {
	if at == AtOnce {
		pos, _ := s.Position()
		s.publish(&s.now, p)
		return Landing{Pattern: pos.Pattern, Row: pos.Row, At: AtOnce}
	}
	l := Landing{At: AtNextPattern, Bounded: at != AtNextPattern}
	c := s.publish(&s.next, p)
	for {
		// odd while the audio thread is taking what waits at a boundary:
		// whether it found this change is not yet known
		v := s.sweep.Load()
		if v&1 != 0 {
			continue
		}
		// the audio thread, taking it at a boundary, says which pattern
		if n := c.landed.Load(); n != 0 {
			l.Pattern = int(n - 1)
			return l
		}
		l.Pattern = int(s.swept.Load()) // the pattern after the last boundary taken
		if s.sweep.Load() == v {
			return l
		}
	}
}

// GlideParameters changes the parameters as SetParameters does, but over
// the given seconds and not at one moment: the music moves from what is
// playing to p (glide.go says how, setting by setting). It starts within
// nowBlock frames, and the Landing is where it starts. It ends at the first
// pattern boundary at or past its seconds. A newer change of
// either kind replaces it, and starts from the parameters as they are by
// then. Zero seconds, or fewer, is SetParameters at once. Safe to call from
// any goroutine.
func (s *Synth) GlideParameters(p Params, seconds float64) Landing {
	if !(seconds > 0) {
		return s.SetParameters(p, AtOnce)
	}
	pos, _ := s.Position()
	c := &paramCmd{p: p.owned(), seq: s.paramSeq.Add(1), over: glideFrames(seconds)}
	s.store(&s.now, c)
	return Landing{Pattern: pos.Pattern, Row: pos.Row, At: AtOnce}
}

// paramCmd is one parameter change. The two mailboxes are separate, so seq
// is what orders changes across them: the audio thread applies a change only
// if it is newer than the one playing, and so an immediate change can never
// undo a boundary change made after it, nor a late producer a newer one.
type paramCmd struct {
	p   Params // sanitized, and owning its scale
	seq uint64
	// the pattern a boundary change landed on, plus one; 0 until it does
	landed atomic.Int64
	// over is how many frames the change takes to arrive (glide.go); 0 lands
	// whole
	over int
}

// publish stores p in slot unless a concurrent producer has already put a
// newer change there. The copy and sanitizing happen here, on the caller's
// goroutine, so the audio thread neither allocates for them nor shares a
// slice the caller may go on editing.
func (s *Synth) publish(slot *atomic.Pointer[paramCmd], p Params) *paramCmd {
	c := &paramCmd{p: p.owned(), seq: s.paramSeq.Add(1)}
	s.store(slot, c)
	return c
}

// store puts c in slot unless a newer change is already there.
func (s *Synth) store(slot *atomic.Pointer[paramCmd], c *paramCmd) {
	for {
		old := slot.Load()
		if old != nil && old.seq > c.seq {
			return
		}
		if slot.CompareAndSwap(old, c) {
			return
		}
	}
}

// effective returns the newest change that has applied or is still on its
// way: what a one-shot fired now should be pitched against. A staged change
// counts, though it waits for the pattern boundary: the player is about to
// hear it, and the phrase that is ending is not worth pitching to. Safe to
// call from any goroutine.
func (s *Synth) effective() *paramCmd {
	// The mailboxes before cur: the audio thread swaps a change out of its
	// mailbox before publishing it as cur, so in this order one of the loads
	// sees it.
	pending := [...]*paramCmd{s.now.Load(), s.next.Load()}
	c := s.cur.Load()
	for _, m := range pending {
		if m != nil && m.seq > c.seq {
			c = m
		}
	}
	return c
}

// staged returns the boundary change that will still take effect, if any:
// one newer than both what is playing and any immediate change on its way,
// which would otherwise supersede it. Safe to call from any goroutine.
func (s *Synth) staged() *paramCmd {
	n := s.next.Load()
	if n == nil || n.seq <= s.cur.Load().seq {
		return nil
	}
	if w := s.now.Load(); w != nil && w.seq > n.seq {
		return nil
	}
	return n
}

// landsAtBoundary reports whether staged change c should apply at the
// pattern boundary: it is newer than the change playing, and than any
// immediate change waiting for its block, which would only replace it a few
// frames in after its row-0 notes had started. Audio thread only.
func (s *Synth) landsAtBoundary(c *paramCmd) bool {
	if c.seq <= s.applied {
		return false
	}
	w := s.now.Load()
	return w == nil || w.seq < c.seq
}

func (s *Synth) apply(c *paramCmd) {
	s.setParams(c.p)
	s.applied = c.seq
	s.cur.Store(c)
}

// setParams makes p the parameters playing, without the bookkeeping of
// which change they came from: a glide's parameters part-way are no
// change's own.
func (s *Synth) setParams(p Params) {
	s.params = p
	s.samplesPerRow = int(SampleRate * 60 / (p.BPM * 2)) // 2 rows per beat: ambient rows are long
	s.fitDelay(s.samplesPerRow * 3)
	s.setKnobs(p.Grit, p.Open)
	s.verb.setRoom(p.Room)
	for t := range s.voices {
		s.muted[t] = p.Mute&(1<<trackLayer[t]) != 0
	}
	s.drumsMuted = p.Mute&LayerDrums != 0
}

// nowBlock is how often, in frames, the synth looks for an AtOnce change:
// about 3 ms, well inside one output buffer.
const nowBlock = 128

// applyNow switches to p mid-pattern. The pattern and drums are redrawn
// for the pattern still playing (the previous one, if the last row has just
// stepped); generation is deterministic per pattern, so unchanged params
// redraw the same notes and nothing is retriggered.
func (s *Synth) applyNow(c *paramCmd) {
	if c.over > 0 {
		s.glide.begin(s, c)
		return
	}
	s.glide.c = nil // a newer change replaces one on its way
	s.switchNow(c.p)
	s.applied = c.seq
	s.cur.Store(c)
}

// switchNow makes p the parameters mid-pattern, at the tempo p has.
func (s *Synth) switchNow(p Params) {
	old := s.samplesPerRow
	s.setParams(p)
	s.rowLeft = max(1, s.rowLeft*s.samplesPerRow/old)
	s.rescaleDrums(old)
	s.redrawNow()
}

// redrawNow draws the pattern playing again from the parameters as they
// are, and moves each track to the note it would be sounding by now.
func (s *Synth) redrawNow() {
	if s.cut {
		// the cut pattern's remaining rows never sounded, so there is no
		// row to revoice as of; the pending row 0 redraws the pattern
		return
	}
	pat, row := s.pat, s.row-1
	if row < 0 {
		pat, row = pat-1, rows-1
	}
	if s.motif.started {
		s.motifNow(pat, row)
	} else {
		s.pats = buildPatterns(s.params, pat)
		s.drums = buildDrums(s.params, pat)
	}
	s.touch, s.lateBy = [2][rows]stroke{}, [2][rows]int{}
	for r := 0; r <= row; r++ {
		s.finishRow(pat, r)
	}
	s.redrawLate()
	for t := range s.voices {
		s.revoice(t, pat, row)
	}
}

// revoice moves track t to the note the redrawn pattern has sounding at row:
// the latest one there, if its gate has not run out.
func (s *Synth) revoice(t, pat, row int) {
	v := &s.voices[t]
	// This row's note may have yet to start (feel.go). What sounds is then
	// what came before, and it is about to be replaced: it takes a new level
	// if it is still the redrawn pattern's note, and is otherwise left to
	// ring until the waiting note starts. Striking it afresh, in a new
	// voice, would sound it for a few ms and push the waiting note back
	// behind a fade.
	from, waiting := row, s.waiting(t, row)
	if waiting {
		from--
	}
	for r := from; r >= 0; r-- {
		tr := s.pats[t][r]
		if tr.note == 0 {
			continue
		}
		left := tr.gateRows - (row - r)
		if left <= 0 {
			break
		}
		if v.active && v.gate && v.note == clampNote(tr.note) && samePatch(v.patch, tr.patch) {
			v.hold(left)
			if v.gainTo != tr.gain {
				v.glideGain(tr.gain)
			}
		} else if !waiting {
			s.setTouch(t, r)
			v.retrigger(tr.patch, tr.note, left, tr.gain, s.params.Seed+uint64(pat*rows+r))
			s.noteAt(t, NoteRevoice, tr.note, tr.gain, r, pat)
		}
		return
	}
	if waiting {
		return // nothing to release: the waiting note takes the voice over
	}
	v.release()
}

func (s *Synth) step() {
	s.endThemeAt()
	_, s.owner, s.runFrom = s.nextOwner()
	s.runStart.Store(int64(s.runFrom))
	s.cut = false
	if s.row == 0 {
		s.advanceTheme()
		// sweep is odd from before the mailbox is emptied until the change
		// taken, if any, knows its pattern: SetParameters answers from one
		// side of that or the other, never from inside
		s.sweep.Add(1)
		c := s.next.Swap(nil)
		lands := c != nil && s.landsAtBoundary(c)
		if lands {
			c.landed.Store(int64(s.pat) + 1)
		}
		s.swept.Store(int64(s.pat) + 1)
		s.sweep.Add(1)
		if lands {
			s.glide.c = nil // a newer change replaces one on its way
			s.apply(c)
		}
		s.touch, s.lateBy = [2][rows]stroke{}, [2][rows]int{}
	}
	if s.glide.c != nil {
		s.glide.row(s)
	}
	s.motifRow()
	// A bed layer gained mid-pattern, by SetGrid, a theme's grid or the end
	// of a theme, would otherwise wait for the next row 0: the drone and
	// fifth trigger only there and the pad at rows 0 and 8, and the grid
	// that left it out blanked those rows as they played (#192). Before
	// finishRow, so the arc shapes the re-sounded note like any other.
	bed := s.bedPlaying()
	if s.row != 0 && bed&^s.bedWas != 0 {
		s.resumeBed(s.bedWas | BedLayers&^bed)
	}
	s.bedWas = bed
	s.finishRow(s.pat, s.row)
	s.rowLog.add(s.nframe, s.row, s.pat, s.themeWord(), s.pat*rows+s.row-s.runFrom)
	s.stepRow, s.stepPat = s.row, s.pat
	s.stepDrums()
	s.strikeLate() // none can be left, a wait being shorter than a row; were one, it would not be lost
	for t := 0; t < nTracks; t++ {
		v := &s.voices[t]
		tr := s.pats[t][s.row]
		seed := s.params.Seed + uint64(s.pat*rows+s.row)
		if tr.note != 0 && s.holdLate(t, tr, seed) {
			// It starts in a moment and takes the voice over then. The note
			// sounding keeps its gate till it does: counted down here, a
			// note of one row would be let go at the step, and dip before
			// the next came in, where without Feel the two join.
			continue
		}
		switch {
		case tr.note != 0:
			s.strike(t, tr, seed, s.row, s.pat)
		default:
			v.tick()
		}
	}
	s.row++
	if s.row == rows {
		s.row = 0
		s.pat++
	}
}

// strike starts tr, the note at row of pat, on track t.
func (s *Synth) strike(t int, tr trackRow, seed uint64, row, pat int) {
	v := &s.voices[t]
	s.setTouch(t, row)
	if v.pend.note != 0 || v.gain != v.gainTo || v.active && !samePatch(v.patch, tr.patch) {
		// mid-fade, a trigger would step the gain; on a new patch it
		// would cut the old one off
		v.retrigger(tr.patch, tr.note, tr.gateRows, tr.gain, seed)
		s.noteAt(t, NoteRetrigger, tr.note, tr.gain, row, pat)
		return
	}
	v.trigger(tr.patch, tr.note, tr.gateRows, tr.gain, seed)
	s.noteAt(t, NoteOn, tr.note, tr.gain, row, pat)
}

func (s *Synth) frame() (int16, int16) {
	if s.nframe%nowBlock == 0 {
		if c := s.themeCmd.Swap(nil); c != nil {
			s.startTheme(c)
		}
		if c := s.endCmd.Swap(nil); c != nil {
			s.markThemeEnd(c)
		}
		s.takeRevisions()
		// after a theme staged in the same block, so that one starts from
		// its first grid either way
		if s.rewind.Swap(false) {
			s.startOver()
		}
	}
	if s.leadIn {
		// hold the row back so its flams' graces can sound first
		s.leadIn = false
		if s.rowLeft == 0 && s.flamsAhead(false) {
			s.rowLeft, s.graced = s.flamLead(), false
		}
	}
	if s.rowLeft == 0 {
		s.step()
		s.rowLeft, s.graced = s.samplesPerRow, false
	}
	if s.late[laneLead].left|s.late[laneBass].left != 0 {
		s.tickLate()
	}
	if s.nframe%nowBlock == 0 {
		if c := s.now.Swap(nil); c != nil && c.seq > s.applied {
			s.applyNow(c)
		}
		if s.glide.due {
			s.glide.redraw(s)
		}
	}
	// at or past the lead rather than on it: applyNow above can rescale
	// rowLeft across it in either direction
	if !s.graced && s.rowLeft <= s.flamLead() {
		s.graced = true
		s.flamsAhead(true)
	}
	s.rowLeft--
	s.tickDrums()
	return s.render()
}

// Read fills p with 16-bit little-endian stereo frames, four bytes each. A p
// that ends inside a frame gets that frame's first bytes, and the next Read
// starts with the rest: io.Reader allows any length, and a reader returning
// (0, nil) for a short tail leaves io.ReadFull looping forever.
func (s *Synth) Read(p []byte) (int, error) {
	n := copy(p, s.part[len(s.part)-s.partN:])
	s.partN -= n
	if n > 0 && s.partN == 0 {
		s.frames.Store(s.nframe) // the split frame is now delivered whole
	}
	whole := (len(p) - n) / 4 * 4
	tail := len(p) - n - whole
	frames := whole / 4
	if tail > 0 {
		frames++
	}
	if frames == 0 {
		return n, nil
	}
	t0 := s.clock.now()
	for i := n; i < n+whole; i += 4 {
		s.pcmFrame(p[i:])
	}
	if tail > 0 {
		s.pcmFrame(s.part[:])
		copy(p[n+whole:], s.part[:tail])
		s.partN = len(s.part) - tail
	}
	// Frames counts frames delivered, which a split one is not yet: a
	// playhead set by it would run a frame ahead of the bytes.
	s.frames.Store(s.nframe - int64(min(s.partN, 1)))
	s.publishLevels()
	s.chans.publish(int(s.nframe % layerFold))
	s.clock.record(t0, frames)
	return len(p), nil
}

// pcmFrame renders one frame into b's first four bytes.
func (s *Synth) pcmFrame(b []byte) {
	l, r := s.frame()
	binary.LittleEndian.PutUint16(b, uint16(l))
	binary.LittleEndian.PutUint16(b[2:], uint16(r))
}

// ---- output ----

// maxWAVData is the most PCM a WAV can hold: RIFF sizes are 32 bits, and the
// RIFF chunk's counts the 36 header bytes after it too.
const maxWAVData = math.MaxUint32 - 36

// WriteWAV renders seconds of src, a Synth or something reading through one,
// to a 16-bit stereo WAV at path: whole frames, a fraction of one dropped.
// It streams, so a long render needs no buffer its size. A duration that is
// negative, NaN or too long for a WAV is an error, and src is not read; so
// is src ending early, and then no file is left at path.
func WriteWAV(path string, src io.Reader, seconds float64) error {
	if !(seconds >= 0) || seconds*SampleRate*4 > maxWAVData {
		return fmt.Errorf("undertone: WAV duration %v s: want 0 to %d s", seconds, maxWAVData/4/SampleRate)
	}
	return writeWAV(path, src, int64(seconds*SampleRate))
}

// WritePCMWAV writes pcm, interleaved stereo frames as Take.Render returns
// them, to a WAV at path. It takes the length from pcm rather than seconds,
// which a frame count does not always survive the round trip through.
func WritePCMWAV(path string, pcm []int16) error {
	if int64(len(pcm))*2 > maxWAVData {
		return fmt.Errorf("undertone: WAV of %d samples: too long", len(pcm))
	}
	b := make([]byte, 2*len(pcm))
	for i, v := range pcm {
		binary.LittleEndian.PutUint16(b[2*i:], uint16(v))
	}
	return writeWAV(path, bytes.NewReader(b), int64(len(pcm)/2))
}

func writeWAV(path string, src io.Reader, frames int64) error {
	size := frames * 4
	f, err := os.Create(path)
	if err != nil {
		return err
	}
	bw := bufio.NewWriter(f)
	var werr error
	w := func(v any) {
		if werr == nil {
			werr = binary.Write(bw, binary.LittleEndian, v)
		}
	}
	ws := func(s string) {
		if werr == nil {
			_, werr = bw.WriteString(s)
		}
	}
	ws("RIFF")
	w(uint32(36 + size))
	ws("WAVEfmt ")
	w(uint32(16))
	w(uint16(1)) // PCM
	w(uint16(2))
	w(uint32(SampleRate))
	w(uint32(SampleRate * 4))
	w(uint16(4))
	w(uint16(16))
	ws("data")
	w(uint32(size))
	if werr == nil {
		if _, werr = io.CopyN(bw, src, size); werr == io.EOF {
			werr = io.ErrUnexpectedEOF
		}
	}
	if werr == nil {
		werr = bw.Flush()
	}
	// Close's error matters too: it is where a full disk often shows up.
	if err := errors.Join(werr, f.Close()); err != nil {
		os.Remove(path) // a truncated WAV would claim frames it lacks
		return err
	}
	return nil
}

// resolve settles the settings that come in layers, by one rule: the host's
// where the host set one, else the mood's, and the host's off switch over
// both. It is the one place the layers meet. After it Phrasing and Memory
// are what plays, and nothing downstream reads the mood's copies or the
// switches. (The trims are the other layered pair; they add, in trimGain.)
func (p *Params) resolve() {
	if p.Phrasing == nil && !p.NoPhrasing {
		p.Phrasing = p.MoodPhrasing
	}
	if p.Memory == nil && !p.NoMemory {
		p.Memory = p.MoodMemory
	}
}

// maxLevel bounds Params.Level either side of 0: further than any game goes, and small enough
// that a knob's level term stays a number a gain can be clamped from.
const maxLevel = 100

// sanitized makes p safe to play. Parameters arrive from lg code and pages,
// and a bad one used to panic the synth (a scale under 5 notes indexes past
// its end in the pad; a bpm of zero or NaN makes rows infinitely long), which
// in a browser kills the whole wasm module. Out-of-range values are clamped or
// replaced, never reported: the write-only contract has no way back.
func (p Params) sanitized() Params {
	if len(p.Scale) < 5 {
		p.Scale = scalesByBrightness[0]
	}
	if !(p.BPM >= 20) { // also catches NaN
		p.BPM = 20
	}
	p.BPM = min(p.BPM, 400)
	p.Root = max(24, min(p.Root, 96))
	for _, g := range []*float64{&p.DroneGain, &p.FifthGain, &p.PadDensity, &p.LeadDensity, &p.AirGain, &p.PulseGain} {
		if !(*g >= 0) {
			*g = 0
		}
		*g = min(*g, 4)
	}
	if p.LeadGate < 1 {
		p.LeadGate = 1
	}
	// a trim past +12 dB would clip the mix; under -60 dB it is silence anyway
	for _, d := range []*float64{&p.LeadDB, &p.PadDB, &p.BassDB, &p.MoodLeadDB, &p.MoodPadDB} {
		if *d != *d {
			*d = 0
		}
		*d = max(-60, min(*d, 12))
	}
	if !(p.DrumGain >= 0) {
		p.DrumGain = 0
	}
	p.DrumGain = min(p.DrumGain, 4)
	if !(p.DrumBusy >= 0) {
		p.DrumBusy = 0
	}
	p.DrumBusy = min(p.DrumBusy, 1)
	if !(p.Swing >= 0) {
		p.Swing = 0
	}
	p.Swing = min(p.Swing, 0.25)
	if !(p.Grit >= 0) {
		p.Grit = 0
	}
	p.Grit = min(p.Grit, 1)
	if !(p.Feel >= 0) {
		p.Feel = 0
	}
	p.Feel = min(p.Feel, 1)
	if math.IsNaN(p.Open) {
		p.Open = 0
	}
	// a level may be below 0 (the overworld's is an elevation), and the
	// mood's lines read it there, so a knob does too
	if p.Level != p.Level {
		p.Level = 0
	}
	p.Level = max(-maxLevel, min(p.Level, maxLevel))
	if !(p.Tension >= 0) {
		p.Tension = 0
	}
	p.Tension = min(p.Tension, 1)
	p.Open = max(-1, min(p.Open, 1))
	p.resolve()
	if m := p.Memory; m != nil {
		// a copy, so a caller's Memory is never changed under it
		c := *m
		for _, x := range []*float64{&c.Restlessness, &c.Leap, &c.ReturnDrift, &c.CycleChurn} {
			if !(*x >= 0) {
				*x = 0
			}
			*x = min(*x, 1)
		}
		if c != *m {
			p.Memory = &c
		}
	}
	if ph := p.Phrasing; ph != nil {
		// a copy, as for Memory. A section's colour reaches the bus stage,
		// which glides to it and feeds the delay and the room: a NaN there
		// never leaves, whatever settings follow.
		c := *ph
		unit := func(x *float64, lo, hi float64) {
			if math.IsNaN(*x) {
				*x = 0
			}
			*x = max(lo, min(*x, hi))
		}
		unit(&c.BreakChance, 0, 1)
		unit(&c.Ease, 0, 1)
		for i := range c.Shade {
			s := &c.Shade[i]
			unit(&s.Open, -2, 2) // an offset on an open of -1..1
			unit(&s.Grit, -1, 1)
			unit(&s.Dark, 0, 1)
			unit(&s.Wash, -1, 1)
			unit(&s.Room, -2, 2) // an offset on a size of -1..1
			unit(&s.Echo, -1, 4)
			unit(&s.Busy, -1, 1)
		}
		c.Drop = soundDrop(c.Drop)
		// Drop is a slice, so the structs do not compare: the fields that
		// can have changed do
		if c.BreakChance != ph.BreakChance || c.Ease != ph.Ease || c.Shade != ph.Shade || len(c.Drop) != len(ph.Drop) {
			p.Phrasing = &c
		}
	}
	for _, x := range []*float64{&p.Room.Size, &p.Room.Damp} {
		if math.IsNaN(*x) {
			*x = 0
		}
		*x = max(-1, min(*x, 1))
	}
	return p
}

// owned is p sanitized, with a copy of its scale: Params is passed by value,
// but the scale slice is not, and a caller editing the one it passed must
// not reach a synth already playing it.
func (p Params) owned() Params {
	p = p.sanitized()
	p.Scale = slices.Clone(p.Scale)
	return p
}

// flush zeroes values too small to hear, so a decaying feedback line never
// drifts into denormals, which are slow on some CPUs.
func flush(x float64) float64 {
	if x > -1e-20 && x < 1e-20 {
		return 0
	}
	return x
}

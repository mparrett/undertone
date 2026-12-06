package engine

import (
	"math"
	"sync/atomic"
)

// kernel is the sound engine inside a Synth: the voices that run patches,
// the delay and the room they send to, the one-shot lane, the two bus
// levels, the meters, and the count of frames rendered. It plays what it is
// handed and knows nothing of what decided it: no Params, no rows or
// patterns, no scale, no layer names. The music layer, the rest of Synth,
// sits over it and hands notes down.
//
// A frame is two steps: Synth.frame runs the music's clocks, which may start
// notes, and then render plays the frame.
//
// A note's length is a count of steps, and its caller says when one passes
// (Voice.tick): the kernel has no row, and so nothing to follow when the
// tempo moves.
//
// The music layer still starts a note by reaching for the voice, and reads
// what it is sounding. Each method here, though, is the kernel's alone, and
// TestKernelLine keeps a music word from being written into one.
type kernel struct {
	voices  []Voice       // the music's, one per track; which is which is the music layer's to know
	dvoices [nDrums]Voice // the drum lanes'
	// muted says which of voices play where they are not heard, and
	// drumsMuted whether the drum voices do: still run, so that unmuting
	// finds each where it would have been, and still metered
	muted      []bool
	drumsMuted bool
	// the meter channel each of voices reports to, and the drums' (chans)
	chanOf   []int
	drumChan int
	chans    chanMeter
	stage    busStage  // on the sequenced voices' mix, ahead of musicLevel
	dl, dr   []float64 // delay lines
	dpos     int
	bus      sends // this frame's delay and reverb sends
	verb     *reverb
	fx       sfx // one-shot lane (sfx.go); the sequencer never sees it

	// VU meter tap: read-only from the synthesis path's view — nothing
	// here feeds back into the samples, so renders stay byte-identical.
	mlp  [3]float64 // one-pole states at the band edges
	menv [4]float64 // per-band peak envelopes (attack instant, slow decay)
	mout [4]uint64  // envelopes published as float bits for cross-goroutine reads

	nframe int64        // frames rendered, synthesis-side
	frames atomic.Int64 // nframe as of the end of the last Read

	// The music and one-shot bus levels. Mixer controls rather than Params:
	// they never change what the score derives, only how loud the bed and
	// the one-shots sit against each other.
	musicLevel, sfxLevel level

	clock renderClock // times each Read (stats.go)

	// the frame a Read ended inside: its last partN bytes are still unread
	part  [4]byte
	partN int
}

// Frames is how many frames the synth has rendered.
func (s *kernel) Frames() int64 { return s.frames.Load() }

// setKnobs gives the sequenced voices the grit and open they glide to; a
// voice at rest takes them at once.
func (s *kernel) setKnobs(grit, open float64) {
	// The music's voices only: one-shots stay at grit 0, as SetMusicGain
	// leaves their level alone, so an sfx sounds the same in any fight.
	for _, vs := range [][]Voice{s.voices, s.dvoices[:]} {
		for i := range vs {
			vs[i].gritTo = grit
			if !vs[i].active {
				vs[i].grit = grit
			}
		}
	}
	// Open reaches the bed only: a drum's filters are its tuning, which a
	// level should not move.
	for i := range s.voices {
		s.voices[i].openTo = open
		if !s.voices[i].active {
			s.voices[i].open = open
		}
	}
}

// setStage gives the bus stage the colour it glides to.
func (s *kernel) setStage(dark, wash, echo float64) {
	s.stage.darkTo, s.stage.washTo, s.stage.echoTo = dark, wash, echo
}

// render plays one frame: the sequenced voices and the drums through the
// bus stage and their level, the shots at theirs, then the delay, the room
// and the soft clip.
func (s *kernel) render() (int16, int16) {
	s.nframe++
	var l, r float64
	s.bus = sends{}
	var ml, mr float64 // where a muted voice plays
	var mbus sends
	for i := range s.voices {
		if s.voices[i].active {
			if s.muted[i] {
				before := ml + mr
				s.voices[i].run(&ml, &mr, &mbus)
				s.chans.see(s.chanOf[i], ml+mr-before)
			} else {
				before := l + r
				s.voices[i].run(&l, &r, &s.bus)
				s.chans.see(s.chanOf[i], l+r-before)
			}
		}
	}
	if s.drumsMuted {
		before := ml + mr
		s.runDrums(&ml, &mr, &mbus)
		s.chans.see(s.drumChan, ml+mr-before)
	} else {
		before := l + r
		s.runDrums(&l, &r, &s.bus)
		s.chans.see(s.drumChan, l+r-before)
	}
	if s.nframe%layerFold == 0 {
		s.chans.fold(layerFoldDecay)
	}
	s.stage.run(&l, &r, &s.bus)
	if g := s.musicLevel.next(); g != 1 {
		l, r = l*g, r*g
		s.bus.delay, s.bus.verb = s.bus.delay*g, s.bus.verb*g
	}
	// At 1 the shots add straight into the mix: summing them apart first
	// would reorder the float additions and move every golden render.
	if g := s.sfxLevel.next(); g == 1 {
		s.runShots(&l, &r, &s.bus)
	} else {
		var sl, sr float64
		var sb sends
		s.runShots(&sl, &sr, &sb)
		l, r = l+sl*g, r+sr*g
		s.bus.delay, s.bus.verb = s.bus.delay+sb.delay*g, s.bus.verb+sb.verb*g
	}
	// cross-fed stereo delay
	wl, wr := s.dl[s.dpos], s.dr[s.dpos]
	s.dl[s.dpos] = flush(s.bus.delay + wr*0.5)
	s.dr[s.dpos] = flush(s.bus.delay*0.7 + wl*0.5)
	s.dpos = (s.dpos + 1) % len(s.dl)
	l += wl * 0.5
	r += wr * 0.5
	s.chans.see(chanEcho, (wl+wr)*0.5)
	vl, vr := s.verb.process(s.bus.verb)
	l, r = l+vl, r+vr
	l, r = math.Tanh(l*0.8), math.Tanh(r*0.8)
	s.meter(l, r)
	return int16(l * 32000), int16(r * 32000)
}

// runDrums renders the drum voices.
func (s *kernel) runDrums(l, r *float64, b *sends) {
	for d := range s.dvoices {
		if v := &s.dvoices[d]; v.active {
			v.run(l, r, b)
		}
	}
}

// meterChans is how many channels the channel meter has: one for each group
// of voices the music layer names (its layers), and one for the echo.
const meterChans = 9

// chanEcho is the echo's channel, after the voices': the delay's return,
// which every voice feeds and so none can own.
const chanEcho = meterChans - 1

// chanMeter is a peak meter per channel. The frame loop takes each
// channel's loudest dry sample, and every layerFold frames the envelopes
// decay over the block and take its peaks: decaying per sample, as the mix
// meter does, costs a multiply per channel per frame, and folding only once
// per Read would publish a peak from the start of a long Read (a native
// buffer, a WAV render) as if it had just happened.
type chanMeter struct {
	peak [meterChans]float64
	env  [meterChans]float64
	out  [meterChans]atomic.Uint64 // env as float bits, for other goroutines
}

// layerFold bounds how late a peak is decayed: by 256 frames, a peak reads
// at most 7% above where a per-sample envelope would be. The frame loop folds
// on its own frame count; a power of two makes that a mask.
const layerFold = 256

var layerFoldDecay = math.Pow(mdecay, layerFold)

// see notes channel i's dry output this frame: what its voices added to the
// mono sum. Before the bus level and whether or not the voices are muted, so
// a muted one still shows that it plays.
func (m *chanMeter) see(i int, added float64) {
	m.peak[i] = max(m.peak[i], math.Abs(added)/2)
}

// fold decays the envelopes by d, the decay over the frames since the last
// fold, and takes those frames' peaks.
func (m *chanMeter) fold(d float64) {
	for i := range m.env {
		m.env[i] = max(m.peak[i], flush(m.env[i]*d))
		m.peak[i] = 0
	}
}

// publish makes the envelopes readable from other goroutines, as they
// stand since frames into the current block. It leaves env alone: the
// block's own fold decays it over the whole block.
func (m *chanMeter) publish(since int) {
	d := math.Pow(mdecay, float64(since))
	for i := range m.env {
		m.out[i].Store(math.Float64bits(max(m.peak[i], flush(m.env[i]*d))))
	}
}

// busStage is a stage on the sequenced voices' mix, ahead of their level: a
// lowpass over it (dark), a send of it to the reverb or a cut of the
// patches' own reverb sends (wash), and a scale on the delay sends (echo).
// Each glides to the target setStage gives. With all three at 0 it passes
// the mix through bit for bit, which the reference renders hold it to.
type busStage struct {
	dark, wash, echo       float64
	darkTo, washTo, echoTo float64
	a                      float64 // the lowpass coefficient for dark
	lpL, lpR               float64
	tick                   int
}

// mixStep is the share of the way to a target covered every 64 frames: a
// time constant of about 0.15 s, smoothing targets set in steps.
const mixStep = 1.0 / 100

func (x *busStage) run(l, r *float64, b *sends) {
	if x.tick&63 == 0 {
		g := func(v *float64, to float64) {
			*v += (to - *v) * mixStep
			if math.Abs(to-*v) < 1e-4 {
				*v = to
			}
		}
		g(&x.dark, x.darkTo)
		g(&x.wash, x.washTo)
		g(&x.echo, x.echoTo)
		if x.dark == 0 {
			x.a = 1
		} else {
			fc := 20000 * math.Exp2(-6*x.dark)
			x.a = 1 - math.Exp(-2*math.Pi*fc/SampleRate)
		}
	}
	x.tick++
	if x.a == 1 {
		// no lowpass: the filter's own sum would round, so pass it as it is
		x.lpL, x.lpR = *l, *r
	} else {
		x.lpL += (*l - x.lpL) * x.a
		x.lpR += (*r - x.lpR) * x.a
		*l, *r = x.lpL, x.lpR
	}
	if x.wash > 0 {
		b.verb += (*l + *r) * 0.5 * x.wash
	} else {
		b.verb *= 1 + x.wash
	}
	b.delay *= 1 + x.echo
}

// stroke is how one note is struck, as offsets from the patch as written, so
// the zero stroke is the patch itself. Whoever starts a note decides it; the
// voice only plays it. The music layer's word for the stroke it gives a note
// is the note's touch (feel.go), and its tests keep that word.
type stroke struct {
	bright float64 // brightness - 1: upper partials' level and decay, a lowpass's cutoff
	ring   float64 // ring - 1: every envelope's decay
	detune float64 // semitones
}

// unit is the factor the stroke puts on a unit: an env's decay, a lowpass's
// cutoff, an out's gain. chain counts the outs before the unit, so chain 0
// is the patch's first partial, the fundamental, which brightness leaves
// alone.
//
// The rule is the listening mock's, and it reads a patch by its shape: an
// additive voice (chime, kalimba) gets quieter, shorter upper partials on a
// softer note, and a filtered one (pluck, reed) a lower cutoff. A voice
// with one partial and no filter (bell, clang) has no brightness to move,
// and takes only the level, ring and tuning. An svf is left alone: Open
// already glides its cutoff.
func (t stroke) unit(op, chain int) float64 {
	if t == (stroke{}) {
		return 1
	}
	b := 1 + t.bright
	switch op {
	case opEnv:
		if chain > 0 {
			return (1 + t.ring) * b
		}
		return 1 + t.ring
	case opLpf:
		return b * b
	case opOut:
		if chain > 0 {
			return b * b
		}
	}
	return 1
}

// queued is a note waiting for its voice: the one sounding fades to silence
// first, and the note starts then, from nothing. gate counts down while it
// waits, in the same steps a sounding note's does (tick), so a note that
// waits as long as it would have lasted is dropped. The zero value is no note.
type queued struct {
	patch Patch
	note  int
	gain  float64
	gate  int
	seed  uint64
}

// tick counts one of the caller's steps off the voice's note. A note still
// waiting counts too, and one that waits as long as it would have lasted is
// dropped.
func (v *Voice) tick() {
	if v.pend.note != 0 {
		v.pend.gate--
		if v.pend.gate <= 0 {
			v.pend = queued{}
		}
	}
	if v.active && v.gate {
		v.gateLeft--
		if v.gateLeft <= 0 {
			v.gate = false
		}
	}
}

// hold has the sounding note last steps more of the caller's steps.
func (v *Voice) hold(steps int) { v.gateLeft = steps }

// release lets the sounding note go now, to ring out as its patch does.
func (v *Voice) release() { v.gate = false }

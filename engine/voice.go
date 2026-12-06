package engine

import "math"

const SampleRate = 44100

// ---- unit VM ----

const (
	opEnv      = iota // p: attack s, decay s, sustain lvl, release s   -> push env
	opOsc             // p: transpose semis, shape, sweep semis, sweep decay s -> push sample
	opMul             // pop a, b -> push a*b
	opLpf             // p: cutoff Hz; pop x -> push lowpassed x
	opSend            // p: amount; peek top, add top*amount to delay bus
	opOut             // p: gain, pan 0..1; pop x -> accumulate to L/R
	opPluck           // p: transpose semis, feedback; Karplus-Strong string -> push sample
	opHpf             // p: cutoff Hz; pop x -> push highpassed x
	opSvf             // p: cutoff Hz, resonance 0..1, mode (0 low, 1 band, 2 high), depth octaves; [pop m;] pop x -> push filtered x
	opLfo             // p: rate Hz, shape (0 sine, 1 triangle, 2 sample-and-hold) -> push -1..1
	opDrive           // p: drive, bias -1..1; pop x -> push tanh(drive*x + bias) - tanh(bias)
	opCrush           // p: hold Hz, bits; pop x -> push x held and quantized
	opVerb            // p: amount; peek top, add top*amount to the reverb bus
	opScale           // p: gain, offset; top = top*gain + offset
	opPitch           // p: depth semis; pop m, bend every later osc by m*depth
	opDust            // p: rate Hz, bipolar 0|1, depth 0..1 -> push random impulses
	opComb            // p: transpose semis, feedback, damp; pop x -> push x resonated at the note
	opRoom            // p: freq Hz, feedback, damp; pop x -> push x resonated at freq
	opPluckRaw        // p: transpose semis, feedback; pluck without its tuning -> push sample
	// comb and room's p[3] is set by buildPatch, not given: 1 when the input
	// dies with an env, so the ring may keep the voice alive
)

const (
	shpSine = iota
	shpSaw
	shpPulse
	shpNoise
)

type Unit struct {
	op int
	p  [4]float64
}

type Patch []Unit

// maxUnits is the longest patch a voice runs: the bound on a registered
// shot's, and well past the longest built-in.
const maxUnits = 32

// per-voice, per-unit mutable state
type ustate struct {
	phase, env, lp, sweep float64 // comb, room: env follows the ring's level
	ic2                   float64 // svf: the second integrator (lp holds the first); comb, room: the damping lowpass
	stage                 int     // env: 0 attack, 1 decay, 2 sustain, 3 release
	rng                   uint64
	ks                    []float64 // pluck, comb, room: delay line, allocated on first sample
	kpos                  int       // pluck, comb, room: read position; swept svf and bent osc: control-rate counter
	k                     float64   // cached per-note coefficient: osc phase increment, lpf c, or an allpass's
	dk                    float64   // swept osc: k's step per sample
	tick                  int       // swept osc: control-rate counter (kpos is the bend's); comb, room: the line's length
	g, g1, g2             float64   // svf, drive, crush: constants derived from grit g; osc: g1 is its bend ratio
	gset                  bool      // g1 and g2 hold for grit g
	ko                    float64   // svf: the open its coefficient k was computed at
	kset                  bool
	// comb, room: retriggered legato, so the ring carries into the new note
	// rather than the line being emptied, which would cut it with a click
	held bool
	// tf is the note's stroke on this unit: an env's decay, a
	// lowpass's cutoff or an out's gain is multiplied by it. 1 for a note
	// with no stroke, which leaves every product the float it was.
	tf float64
	// tfTo is where an out's tf is gliding: a note struck over one still
	// ringing moves an upper partial's level there rather than stepping it.
	tfTo float64
}

type Voice struct {
	patch Patch
	// stroke is how the voice's next note is struck. Whoever starts a note
	// sets it before triggering or retriggering, and a note waiting in pend
	// is struck with it when it fires. Zero unless set.
	stroke  stroke
	touched bool    // the sounding note has a stroke
	detune  float64 // the sounding note's, in semitones: added to every osc and string
	note    int
	gain    float64
	gate    bool
	// gateLeft is how many of its caller's steps the note is still held
	// for (tick). What a step is, the caller knows: the sequencer's is a row.
	gateLeft int
	units    []ustate
	active   bool
	// grit roughens drive, crush and svf. It glides to gritTo, which apply
	// keeps at Params.Grit, so a sounding note roughens over about a tenth of
	// a second rather than stepping. gtick counts samples between glide steps.
	grit, gritTo float64
	open, openTo float64 // Params.Open, gliding the same way: scales svf cutoff
	gtick        int

	// A mid-pattern mood change (applyNow) moves gain linearly to gainTo over
	// fadeFrames rather than stepping it, which would click. A note it has to
	// replace waits in pend until the old one has faded to silence.
	gainTo, gainStep float64
	pend             queued

	// gateSamples is the one-shot lane's gate clock (sfx.go). A sequenced
	// voice is held for steps its caller counts (tick); one-shots have no
	// caller counting, so their gate expires in samples instead. Zero for
	// sequenced voices.
	gateSamples int

	// line is a Karplus-Strong line the voice was given with the synth
	// (NewSynth), maxPluckLine long, so its strings allocate nothing on the
	// audio thread. One pluck unit per note plays in it; lineOut says one
	// has taken it. A voice made without one, or a patch's second string,
	// allocates its own.
	line    []float64
	lineOut bool
}

func (v *Voice) trigger(patch Patch, note, steps int, gain float64, seed uint64) {
	// A voice retriggered with the patch it is already sounding carries its
	// phase, level and filter state into the new note and attacks from where
	// it is. Starting from zero cut a sounding drone to silence in one sample:
	// a click at every pattern boundary (a step of 2336 against a normal
	// largest of 402). A plucked string is struck afresh either way.
	legato := v.active && samePatch(v.patch, patch)
	// Touched notes differ in level, so one struck over another still
	// ringing would step the gain, and click; it glides there instead, as a
	// mood change's does. Untouched notes in a lane share a level, and step
	// as they always have.
	glide := legato && (v.touched || v.stroke != (stroke{}))
	v.touched = v.stroke != (stroke{})
	v.patch = patch
	v.note = clampNote(note)
	if glide {
		v.glideGain(gain)
	} else {
		v.gain = gain
		v.gainTo = gain
	}
	v.pend = queued{}
	v.gate = true
	v.gateLeft = steps
	v.active = true
	if cap(v.units) < len(patch) {
		v.units = make([]ustate, len(patch))
	}
	v.units = v.units[:len(patch)]
	v.lineOut = false
	v.detune = v.stroke.detune
	chain := 0 // the outs before this unit: chain 0 is the patch's first partial
	for i := range v.units {
		u := &v.units[i]
		// A unit keeps a line of its own for its next note, emptied so the
		// string is struck afresh. The voice's line it hands back: the patch
		// may have changed, and the string now be another unit.
		ks := u.ks[:0]
		if v.line != nil && cap(ks) > 0 && &ks[:1][0] == &v.line[0] {
			ks = nil
		}
		kpos, tick, tf := u.kpos, u.tick, u.tf
		if legato {
			*u = ustate{phase: u.phase, env: u.env, lp: u.lp, ic2: u.ic2, ks: ks}
		} else {
			*u = ustate{ks: ks}
		}
		if legato && (patch[i].op == opComb || patch[i].op == opRoom) {
			u.held, u.kpos, u.tick = true, kpos, tick
		}
		u.sweep = 1
		u.tf = v.stroke.unit(patch[i].op, chain)
		u.tfTo = u.tf
		if patch[i].op == opOut {
			chain++
			if glide {
				u.tf = tf
			}
		}
		u.rng = seed*2862933555777941757 + uint64(i) + 3037000493
		// a sample-and-hold lfo's first value; legato keeps the held one
		if !legato && patch[i].op == opLfo {
			u.lp = u.noise()
		}
	}
}

// noteInc is the phase an oscillator advances per sample at a pitch in
// semitones, 69 being 440 Hz.
func noteInc(semis float64) float64 {
	return 440 * math.Pow(2, (semis-69)/12) / SampleRate
}

// minLineSweep is the shortest sweep decay, in seconds, whose pitch is
// stepped in 16-sample lines; a quicker one bends too far within a line and
// is worked out every sample.
const minLineSweep = 0.01

// sine is sin(2πx) for a phase x in 0..1, within 1e-9: about 180 dB under
// the wave. There is a sine in most patches, and math.Sin is accurate to the
// last bit over the whole number line, which costs more than a phase already
// in one turn needs. The phase is folded onto
// the quarter wave either side of zero and the series summed there, where
// seven terms are enough.
func sine(x float64) float64 {
	x -= 0.5 // sin(2πx) = -sin(2π(x-0.5)), and x-0.5 is within a half turn of zero
	if x > 0.25 {
		x = 0.5 - x
	} else if x < -0.25 {
		x = -0.5 - x
	}
	z := 2 * math.Pi * x
	z2 := z * z
	return -z * (1 + z2*(-1.0/6+z2*(1.0/120+z2*(-1.0/5040+z2*(1.0/362880+z2*(-1.0/39916800+z2*(1.0/6227020800)))))))
}

// noise steps the unit's LCG and returns a sample in -1..1.
func (s *ustate) noise() float64 {
	s.rng = s.rng*6364136223846793005 + 1442695040888963407
	return float64(int64(s.rng>>11))/(1<<52) - 1
}

// u01 steps the unit's LCG and returns a value in 0..1.
func (s *ustate) u01() float64 {
	s.rng = s.rng*6364136223846793005 + 1442695040888963407
	return float64(s.rng>>11) / (1 << 53)
}

// level is the voice's loudest envelope, or ring that keeps it alive,
// times its gain: how much it would be missed if cut.
func (v *Voice) level() float64 {
	l := 0.0
	for i := range v.units {
		switch u := v.patch[i]; {
		case u.op == opEnv, (u.op == opComb || u.op == opRoom) && u.p[3] != 0:
			l = max(l, v.units[i].env)
		}
	}
	return l * v.gain
}

// stealLevel is level as the shot pool compares it when choosing a voice to
// steal. A voice still in an attack counts at its gain, where the attack is
// heading: one started this instant has an envelope of 0, so a chord
// triggered against a full pool stole its own notes, each new note taking
// the voice the previous one had just been given. retrigger keeps level: it
// asks whether a fade would be heard now, not what is about to be.
func (v *Voice) stealLevel() float64 {
	for i := range v.units {
		if v.patch[i].op == opEnv && v.units[i].stage == 0 {
			return v.gain
		}
	}
	return v.level()
}

// glideKnobs moves grit and open a step toward their targets every 16
// samples, so the units they scale recompute their constants at control
// rate, not every sample.
func (v *Voice) glideKnobs() {
	v.gtick = (v.gtick + 1) & 15
	if v.gtick != 0 {
		return
	}
	glide := func(x *float64, to float64) {
		*x += (to - *x) * 0.02
		if math.Abs(to-*x) < 1e-3 {
			*x = to
		}
	}
	glide(&v.grit, v.gritTo)
	glide(&v.open, v.openTo)
}

// A voice's note is held to minNote..maxNote. Notes reach a voice from a
// game's arithmetic (a trigger's :note, a scale's intervals, a lead lift, a
// grid's degrees), and nothing in the write-only contract can refuse one, so
// the voice bounds what it is given. Past the top an oscillator's frequency
// overflows, and the NaN that makes circulates in the delay and reverb lines
// for good. The range is wide of anything played: the generator's lowest
// note is its pulse, a few semitones under note 0, and its highest a lifted
// lead near 140.
const (
	minNote = -48
	maxNote = 180
)

func clampNote(n int) int { return max(minNote, min(n, maxNote)) }

// maxPluckLine is the longest Karplus-Strong line, in samples: a string at
// 16 Hz, just under note 12. The line is a period long, so without a bound a
// note far enough down asked for megabytes, and further down for a slice too
// long to make, which panicked. No built-in plucks below note 12.
const maxPluckLine = SampleRate / 16

// pluckTuning sizes a string for freq: a line of n samples, and the
// coefficient c of the one-pole allpass in its loop. Averaging each sample
// with the next makes the loop the line less half a sample, so a line of
// whole samples alone plays sharp, by tens of cents and up to most of a
// tone in the top octaves, and rounds a detune of a few cents away. With the
// allpass's delay d the loop is n - 1/2 + d, so n is the period's whole
// samples and d = period - n + 1/2.
//
// d stays in 1/2..3/2, away from 0 as Jaffe and Smith advise: near 0 the
// allpass's pole nears the unit circle and it rings on each strike. c is the
// exact coefficient for delay d at the fundamental, not the low-frequency
// (1-d)/(1+d): the two differ by several cents in the top octaves, where a
// period is a dozen samples. A period is held to at least 4 samples (a note
// near 11 kHz), above which c would near -1 and the loop ring forever; it is
// bounded as a float, since converting a period too long for an int gives a
// different answer on each architecture.
func pluckTuning(freq float64) (n int, c float64) {
	period := max(4, min(SampleRate/freq, maxPluckLine))
	n = int(period)
	d := period - float64(n) + 0.5
	return n, allpassCoef(d, 2*math.Pi/period)
}

// allpassCoef is the coefficient of a one-pole allpass that delays a sine of
// w radians a sample by d samples.
func allpassCoef(d, w float64) float64 {
	return math.Sin(w*(1-d)/2) / math.Sin(w*(1+d)/2)
}

// resonatorTuning sizes a comb or room's loop for freq: a line of n whole samples,
// then an allpass of coefficient c for the fraction, as a string's is
// (pluckTuning). The loop's damping lowpass, coefficient damp, also delays
// the fundamental, by up to a sample or two at the usual damps, so the line
// is that much shorter and the ring stays in tune however damped. The
// allpass's delay is kept in 1/2..3/2 for the reason a string's is. Past
// what the line can give (a damp near 1 on a short period, whose lowpass
// delays more than the period), the loop is as short as it goes and plays
// flat; a note that high, that damped, has little left to hear.
func resonatorTuning(freq, damp float64) (n int, c float64) {
	period := max(4, min(SampleRate/freq, maxPluckLine))
	w := 2 * math.Pi / period
	lag := math.Atan2(damp*math.Sin(w), 1-damp*math.Cos(w)) / w
	line := max(1.5, period-lag)
	n = int(line - 0.5)
	return n, allpassCoef(line-float64(n), w)
}

// fadeFrames is how long a gain glide takes: about 5 ms, short enough to
// sound like a switch and long enough not to click.
const fadeFrames = 220

func (v *Voice) glideGain(to float64) {
	v.gainTo = to
	v.gainStep = (to - v.gain) / fadeFrames
}

// stepGain moves gain one sample toward gainTo, and starts a pending note
// once the old one is silent.
func (v *Voice) stepGain() {
	if math.Abs(v.gainTo-v.gain) <= math.Abs(v.gainStep) {
		v.gain = v.gainTo
	} else {
		v.gain += v.gainStep
	}
	if v.gain == 0 && v.pend.note != 0 {
		v.firePend()
	}
}

// firePend starts the pending note from silence: the old note has faded out
// or died, so nothing of it carries over.
func (v *Voice) firePend() {
	q := v.pend
	v.active = false
	v.trigger(q.patch, q.note, q.gate, q.gain, q.seed)
	v.gain = 0
	v.glideGain(q.gain)
}

// retrigger starts a note on v without a click: a sounding voice fades out
// first, and the new note fades in. A voice already below -60 dB, such as a
// release tail, has nothing left to click, so the note starts at once.
func (v *Voice) retrigger(patch Patch, note, steps int, gain float64, seed uint64) {
	if !v.active || v.level() < 1e-3 {
		v.trigger(patch, note, steps, gain, seed)
		return
	}
	v.pend = queued{patch, note, gain, steps, seed}
	v.glideGain(0)
}

// samePatch reports whether a and b are the same patch value. Patches are
// package-level tables, so identity is the first unit's address.
func samePatch(a, b Patch) bool {
	return len(a) == len(b) && len(a) > 0 && &a[0] == &b[0]
}

// run executes the patch for one sample, accumulating into l/r.
func (v *Voice) run(l, r *float64, b *sends) {
	if v.grit != v.gritTo || v.open != v.openTo {
		v.glideKnobs()
	}
	if v.gain != v.gainTo {
		v.stepGain()
	}
	var stack [8]float64
	sp := 0
	alive := false
	bend := 0.0 // semitones from the last pitch unit, for the oscs after it
	for i := range v.patch {
		u := &v.patch[i]
		s := &v.units[i]
		switch u.op {
		case opEnv:
			switch s.stage {
			case 0:
				s.env += 1 / (u.p[0]*SampleRate + 1)
				if s.env >= 1 {
					s.env, s.stage = 1, 1
				}
			case 1:
				s.env += (u.p[2] - s.env) / (u.p[1] * s.tf * SampleRate)
				if s.env-u.p[2] < 1e-3 {
					s.stage = 2
				}
			case 3:
				s.env -= s.env / (u.p[3] * SampleRate)
			}
			if !v.gate && s.stage < 3 {
				s.stage = 3
			}
			if s.stage < 3 || s.env > 1e-4 {
				alive = true
			}
			stack[sp] = s.env
			sp++
		case opOsc:
			if int(u.p[1]) == shpNoise {
				// noise has no pitch to work out
				stack[sp] = s.noise()
				sp++
				break
			}
			var inc float64
			if u.p[2] == 0 {
				// no sweep: pitch is fixed for the note's life, so pow runs once
				if !s.kset {
					s.k = noteInc(float64(v.note) + u.p[0] + v.detune)
					s.kset = true
				}
				inc = s.k
			} else if u.p[3] < minLineSweep {
				// too quick a sweep for the line below to follow: a shot
				// spec may ask for one that is over within a few samples
				inc = noteInc(float64(v.note) + u.p[0] + v.detune + u.p[2]*s.sweep)
				s.sweep -= s.sweep / (u.p[3]*SampleRate + 1)
			} else {
				// A sweep's pitch is worked out every 16th sample and runs
				// in a straight line between, sparing a pow every sample
				// (the kick, the pulse and most one-shots sweep).
				// TestSweepFollowsItsCurve holds the line to the curve;
				// s.sweep is the sweep at the end of the line, and falls
				// by the same factor each sample as it did when it was
				// stepped each sample.
				if s.tick == 0 {
					base := float64(v.note) + u.p[0] + v.detune
					if !s.kset {
						s.k = noteInc(base + u.p[2]*s.sweep)
						s.kset = true
					}
					r := 1 - 1/(u.p[3]*SampleRate+1)
					r *= r
					r *= r
					r *= r
					r *= r // 16 samples on
					s.sweep *= r
					s.dk = (noteInc(base+u.p[2]*s.sweep) - s.k) / 16
				}
				s.tick = (s.tick + 1) & 15
				inc = s.k
				s.k += s.dk
			}
			if bend != 0 {
				// exp2 every 16th sample, as a swept svf does: vibrato
				// and drift are slow enough not to step audibly
				if s.kpos == 0 {
					s.g1 = math.Exp2(bend / 12)
				}
				s.kpos = (s.kpos + 1) & 15
				inc *= s.g1
			}
			s.phase += inc
			s.phase -= math.Floor(s.phase)
			var x float64
			switch int(u.p[1]) {
			case shpSine:
				x = sine(s.phase)
			case shpSaw:
				x = 2*s.phase - 1
			case shpPulse:
				if s.phase < 0.5 {
					x = 1
				} else {
					x = -1
				}
			}
			stack[sp] = x
			sp++
		case opMul:
			sp--
			stack[sp-1] *= stack[sp]
		case opLpf:
			if !s.kset {
				s.k = 1 - math.Exp(-2*math.Pi*u.p[0]*s.tf/SampleRate)
				s.kset = true
			}
			c := s.k
			s.lp += c * (stack[sp-1] - s.lp)
			stack[sp-1] = s.lp
		case opHpf:
			// one pole: what the lowpass leaves out. Drums need it, because
			// noise lowpassed is a hiss and noise highpassed is a shaker.
			if !s.kset {
				s.k = 1 - math.Exp(-2*math.Pi*u.p[0]/SampleRate)
				s.kset = true
			}
			s.lp += s.k * (stack[sp-1] - s.lp)
			stack[sp-1] -= s.lp
		case opSvf:
			// A state-variable filter in the trapezoidal form (Zavalishin,
			// Simper), which stays stable while its cutoff moves every
			// sample. A nonzero depth takes a modulation value from the
			// top of the stack and moves the cutoff by that many octaves
			// per unit, so an env or lfo pushed before it sweeps it.
			fc := u.p[0]
			if u.p[3] != 0 {
				// tan and exp2 every 16th sample (0.36 ms) halve a swept
				// filter's cost; a sweep that fast is still smooth
				sp--
				if s.kpos == 0 {
					fc *= math.Exp2(stack[sp]*u.p[3] + 2*v.open)
					fc = max(20, min(fc, 0.45*SampleRate))
					s.k = math.Tan(math.Pi * fc / SampleRate)
				}
				s.kpos = (s.kpos + 1) & 15
			} else if !s.kset || s.ko != v.open {
				// open moves the cutoff up to two octaves either way
				fc *= math.Exp2(2 * v.open)
				s.k = math.Tan(math.Pi * max(20, min(fc, 0.45*SampleRate)) / SampleRate)
				s.kset, s.ko = true, v.open
			}
			// resonance 1 leaves k at 0.2, a Q of 5: it rings and whistles
			// but never self-oscillates, so a voice still dies with its env,
			// and the lowpass peak at the cutoff stays within 14 dB
			if !s.gset || s.g != v.grit {
				res := u.p[1] + (1-u.p[1])*0.6*v.grit
				s.g, s.g1, s.gset = v.grit, 2-1.8*res, true
			}
			g, k := s.k, s.g1
			a1 := 1 / (1 + g*(g+k))
			a2 := g * a1
			x := stack[sp-1]
			v3 := x - s.ic2
			v1 := a1*s.lp + a2*v3
			v2 := s.ic2 + a2*s.lp + g*a2*v3
			s.lp, s.ic2 = flush(2*v1-s.lp), flush(2*v2-s.ic2)
			switch int(u.p[2]) {
			case 0:
				stack[sp-1] = v2
			case 1:
				// scaled by k for unity gain at the cutoff, whatever
				// the resonance: narrower, not louder
				stack[sp-1] = k * v1
			default:
				stack[sp-1] = x - k*v1 - v2
			}
		case opLfo:
			var x float64
			switch int(u.p[1]) {
			case 0:
				x = sine(s.phase)
			case 1:
				x = 1 - 4*math.Abs(s.phase-0.5)
			default:
				x = s.lp
			}
			s.phase += u.p[0] / SampleRate
			if s.phase >= 1 {
				s.phase -= 1
				s.lp = s.noise()
			}
			stack[sp] = x
			sp++
		case opDrive:
			// Grit up to triples the drive, scaled back so a full-scale input
			// peaks where it did at grit 0: grit squares the wave off rather
			// than raising its peak. The bias makes the curve lopsided, for
			// the even harmonics of an overdriven amp, and is subtracted
			// back out so silence stays silent.
			if !s.gset || s.g != v.grit {
				k := u.p[0] * (1 + 2*v.grit)
				s.g, s.g1, s.g2, s.gset = v.grit, k, math.Tanh(u.p[0])/math.Tanh(k), true
			}
			stack[sp-1] = (math.Tanh(s.g1*stack[sp-1]+u.p[1]) - math.Tanh(u.p[1])) * s.g2
		case opCrush:
			// Sample-rate reduction then bit depth, both computed only when
			// a new sample is held. Grit takes off up to four bits and
			// lowers the hold rate by up to an octave and a half.
			if !s.kset { // a new note holds its first sample at once
				s.phase, s.kset = 1, true
			}
			if !s.gset || s.g != v.grit {
				s.g, s.gset = v.grit, true
				s.g1 = u.p[0] * math.Exp2(-1.5*v.grit) / SampleRate
				s.g2 = math.Exp2(max(1, u.p[1]-4*v.grit) - 1)
			}
			s.phase += s.g1
			if s.phase >= 1 {
				s.phase -= math.Floor(s.phase)
				s.lp = math.Round(stack[sp-1]*s.g2) / s.g2
			}
			stack[sp-1] = s.lp
		case opScale:
			// an lfo's -1..1 made into a range: gain 0.3, offset 0.7 swings
			// 0.4..1, a tremolo once multiplied into a signal
			stack[sp-1] = stack[sp-1]*u.p[0] + u.p[1]
		case opPitch:
			// clamped: chained scales can grow a modulator past what
			// validation sees, and exp2 of a huge bend would overflow
			sp--
			bend = max(-24, min(stack[sp]*u.p[0], 24))
		case opPluck, opPluckRaw:
			// Karplus-Strong: a noise burst circulating in a delay line
			// the length of the period, averaged (lowpassed) each pass,
			// with an allpass making up the period's fraction of a sample
			// (pluckTuning).
			//
			// pluckraw is the string as undertone played it to v0.2.0, the
			// original Karplus-Strong: a line of whole samples and no
			// allpass, so it plays sharp, by a few cents low down and most
			// of a tone in the top octave. Kept so a sound made with it can
			// still be had; TestPluckRawIsV020 holds it to that code.
			if len(s.ks) == 0 { // a new note: strike the string
				freq := 440 * math.Pow(2, (float64(v.note)+u.p[0]+v.detune-69)/12)
				var n int
				if u.op == opPluckRaw {
					// bounded as a float: converting a period too long for
					// an int gives a different answer on each architecture
					n = int(max(2, min(SampleRate/freq, maxPluckLine)))
				} else {
					n, s.k = pluckTuning(freq)
				}
				// lp is the allpass's state: a legato retrigger keeps lp,
				// and a new string starts from rest
				s.lp = 0
				// The voice's line if it has one free, else the unit's own.
				// One it has to make takes room for the longest, so no
				// later note makes another: sized to its own note, a lead
				// allocated again each time it walked lower than it had.
				switch {
				case v.line != nil && !v.lineOut:
					s.ks, v.lineOut = v.line[:n], true
				case cap(s.ks) >= n:
					s.ks = s.ks[:n]
				default:
					s.ks = make([]float64, n, maxPluckLine)
				}
				for i := range s.ks {
					s.ks[i] = s.noise()
				}
			}
			x := s.ks[s.kpos]
			next := s.ks[(s.kpos+1)%len(s.ks)]
			a := (x + next) * 0.5 * u.p[1]
			if u.op == opPluck {
				// one-pole allpass, transposed direct form II: a delay of a
				// fraction of a sample at the fundamental, and gain 1 at every
				// frequency, so the string decays as it would without it
				y := a
				a = s.k*y + s.lp
				s.lp = flush(y - s.k*a) // recursive, so kept out of subnormals as the svf's state is
			}
			s.ks[s.kpos] = a
			s.kpos = (s.kpos + 1) % len(s.ks)
			stack[sp] = x
			sp++
		case opDust:
			// Each sample fires with probability rate/SampleRate, so the
			// impulses average rate a second with Poisson spacing: irregular,
			// never a pulse. depth lets the music's grit make it up to three
			// times as busy; one-shots play at grit 0, so it is a bed's knob.
			x := 0.0
			if s.u01() < u.p[0]*(1+2*u.p[2]*v.grit)/SampleRate {
				x = s.u01()
				if u.p[1] != 0 && s.u01() < 0.5 {
					x = -x
				}
			}
			stack[sp] = x
			sp++
		case opComb, opRoom:
			// A feedback comb: the line a period long, fed back through a
			// one-pole lowpass so high partials die first, as in a tube or
			// a room, with an allpass for the period's fraction of a sample
			// (resonatorTuning). The period is fixed for the note's life.
			if len(s.ks) == 0 {
				freq := u.p[0]
				if u.op == opComb {
					freq = 440 * math.Pow(2, (float64(v.note)+u.p[0]-69)/12)
				}
				var n int
				n, s.k = resonatorTuning(freq, u.p[2])
				// The voice's line if free, else the unit's own, as a
				// string takes one. A new note starts silent; a legato one
				// keeps what the line held, retuned, so the ring goes on.
				switch {
				case v.line != nil && !v.lineOut:
					s.ks, v.lineOut = v.line[:n], true
				case cap(s.ks) >= n:
					s.ks = s.ks[:n]
				default:
					s.ks = make([]float64, n, maxPluckLine)
					s.held = false // a fresh line has nothing to carry
				}
				if s.held {
					// a lower note lengthens the line: what lies past the
					// old length is an earlier note's, or another unit's
					if n > s.tick {
						clear(s.ks[s.tick:])
					}
					s.kpos %= n
				} else {
					clear(s.ks)
					s.lp, s.ic2, s.kpos, s.env = 0, 0, 0, 0
				}
				s.tick = n
			}
			r := s.ks[s.kpos]
			y := s.k*r + s.lp // allpass, as pluck's
			s.lp = flush(r - s.k*y)
			s.ic2 = flush(s.ic2 + (1-u.p[2])*(y-s.ic2))
			s.ks[s.kpos] = flush(stack[sp-1] + u.p[1]*s.ic2)
			s.kpos = (s.kpos + 1) % len(s.ks)
			stack[sp-1] = y
			// The ring outlives the env that struck it: at feedback 0.99 a
			// low one takes seconds to fall 60 dB. Cutting it when the env
			// is spent clicked, so a ring whose input has died with an env
			// keeps the voice while it is heard. Its level falls by e a
			// period between peaks, so it doesn't drop out between them.
			s.env = max(math.Abs(y), s.env*(1-1/float64(len(s.ks))))
			if u.p[3] != 0 && s.env > 1e-4 {
				alive = true
			}
		case opSend:
			b.delay += stack[sp-1] * u.p[0] * v.gain
		case opVerb:
			b.verb += stack[sp-1] * u.p[0] * v.gain
		case opOut:
			sp--
			// tf scales the unit's gain first, so that the last product,
			// the one arm64 fuses into the add, is the one it always was
			if s.tf != s.tfTo {
				// about 3 ms to arrive, then exactly there
				if d := s.tfTo - s.tf; math.Abs(d) < 1e-4 {
					s.tf = s.tfTo
				} else {
					s.tf += d / 32
				}
			}
			g := u.p[0] * s.tf
			*l += stack[sp] * g * (1 - u.p[1]) * v.gain
			*r += stack[sp] * g * u.p[1] * v.gain
		}
	}
	v.active = alive
	if !alive && v.pend.note != 0 {
		v.firePend() // the old note died before its fade finished
	}
}

// strike starts a note afresh, for one step, whatever the voice is sounding.
// trigger's legato path suits drones but not drums: a lane that hits every
// 16th is still active at its next hit, and carrying its envelope and phase
// over would soften every transient and start the clap's re-hits mid-burst.
func (v *Voice) strike(patch Patch, note int, gain float64, seed uint64) {
	v.active = false
	v.trigger(patch, note, 1, gain, seed)
}

# The synth VM

How undertone makes a sample, what it cannot do yet, and what it would take to
reach darker, rougher ambience: industrial scores in the vein of *The Downward
Spiral* ("Hurt", "Closer") and *Ghosts I–IV*. This describes the engine as of
2026-10-17; `engine/voice.go` (the opcodes and the VM) and `engine/patches.go` (the patch tables) are the source of truth.

## How a sample is made

A **patch** is a list of units, each an op and up to four parameters. A
**voice** runs its patch once per sample, left to right, on a stack of eight
floats, in the style of sointu and 4klang.

| op | parameters | stack |
|---|---|---|
| `env` | attack s, decay s, sustain, release s | push the envelope |
| `osc` | transpose, shape (sine, saw, pulse, noise), sweep semis, sweep decay s | push a sample |
| `pluck` | transpose, feedback | push a Karplus-Strong string |
| `pluckraw` | transpose, feedback | `pluck` without its tuning allpass: the original Karplus–Strong on a line of whole samples, sharp by up to most of a tone in the top octave; the string of v0.2.0 and before |
| `dust` | rate Hz, bipolar 0 or 1, depth | push random single-sample impulses, about rate a second; depth lets grit make them up to three times as busy |
| `mul` | | pop two, push the product |
| `lpf`, `hpf` | cutoff Hz | one-pole filter on the top |
| `svf` | cutoff Hz, resonance, mode (0 low, 1 band, 2 high), depth octaves | filter the top; a nonzero depth first pops a modulation value |
| `lfo` | rate Hz, shape (0 sine, 1 triangle, 2 sample-and-hold) | push -1..1 |
| `drive` | drive, bias -1..1 | overdrive the top: `tanh(drive·x + bias) − tanh(bias)` |
| `crush` | hold Hz, bits | sample-hold the top and round it to the bit depth |
| `comb` | transpose, feedback −0.99..0.99, damp | resonate the top at the voice's note: a feedback comb with a lowpass in its loop; negative feedback rings hollow, an octave down |
| `room` | freq Hz 16..4000, feedback, damp | `comb` at a fixed frequency, for a place rather than a key |
| `send` | amount | add the top to the delay bus |
| `verb` | amount | add the top to the reverb bus |
| `scale` | gain, offset | top = top·gain + offset: an `lfo` made into a range; an offset only on an env or lfo, never on signal (it would be DC) |
| `pitch` | depth semis | pop m; bend every later `osc` by m·depth semitones, at most two octaves |
| `out` | gain, pan | pop and mix |

In a `ShotSpec`, an `osc` names its shape in `Shape`, and `Args` holds the
other three.

Layering needs no add op: each `env → osc → mul → out` chain mixes on its own,
so a patch with two such chains is two detuned layers (`drone`, `pad`).

A frame runs, in order:

1. the seven sequencer tracks (drone, fifth, pad, lead, air, pulse, and a grid's bass), one voice each;
2. the three drum lanes;
3. the music gain, then the one-shot pool of `nShots` voices, which sits above it;
4. a cross-fed stereo delay, three rows long, fed by every `send`;
5. a Freeverb-style reverb fed by every `verb`, skipped while nothing has sent
   to it for 12 seconds;
6. `tanh(0.8x)` on the mix.

The **sequencer** builds 16-row patterns from the params at each pattern
boundary, from a seeded rng. Moods turn level and tension into those params
(`mood.go`): tension raises the tempo, fades in the pulse, sours the fifth,
thins the pad and lead, and drives the drums.

A mood's scale has five to seven tones. Every degree, in the generator, in a
grid or theme, and in a one-shot, is the nth tone of the scale playing,
wrapping into the next octave, so a grid's 8 rows span an octave and a step in
a seven-note mood and about 1.6 octaves in a five-note one. The pad stacks
every other tone, which gives a triad in seven tones and the open pentatonic
voicings in five.

## Limits

**Modulation reaches cutoff, pitch and level, not timbre.** An `lfo` or `env`
can sweep an `svf`; `pitch` bends the oscillators after it, for vibrato and
drift; `scale` turns a modulator into a range that `mul` applies as tremolo.
Pulse width, drive and the delay and reverb sends cannot be modulated yet.

**Resonance stops short of self-oscillation.** The `svf` tops out at a Q of
5, so a voice always dies with its envelope; a filter that sings on its own
would need a voice that outlives its env.

**Distortion is a tanh.** `drive` overdrives a voice and `crush` degrades it,
but there is no wavefolding or hard clipping, and the final `tanh` on the mix
stays a safety limiter.

**Noise is one color.** `osc noise` is white noise from an LCG. Pink, brown and
crackle (sparse impulses) all need a filter or a new source.

**Space is one delay and one room.** The delay is three rows long, following
the tempo, and has no damping. The reverb is a single room (Freeverb's combs
and allpasses), long and dark unless a mood's `Room` (`:room {:size s :damp
d}`) moves its size or damping; one room serves the whole mix, one-shots
included. Only patches with a `verb` send reach it, so `void` (a large, dark
room) and `stratosphere` (an open, bright one) have palettes that send.

**The sequencer is a fixed grid.** A pattern is 16 rows at two rows per beat,
so two bars. Drums play 16th notes within it, with swing, probability steps,
ratchets, flams and polymetric lanes (see [Groove notation](#groove-notation));
the melodic tracks fire on rows only, and every pattern is the same length.

### Groove notation

A groove lane, or a grid's drum lane, is a string of 16ths:

| step | plays |
|---|---|
| `X` `x` `o` | accent, hit, ghost |
| `.` | rest |
| `?` | a hit with probability `DrumBusy` |
| `f` | a fill hit with probability 0.15 + 0.6 × tension |
| `r` | a ratchet: three hits within the 16th, each quieter |
| `R` | a ratchet with probability tension, else a plain hit |
| `g` | a flam: a grace hit 25 ms before the 16th at half its level, then the hit |
| `G` | a flam with probability tension, else a plain hit |

A grid plays the fixed steps only (`X x o g .`); anything else rests.

**Flams** lead their beat by 25 ms, capped at half a 16th for very fast
tempos. Played flams sit 15 to 40 ms apart: closer and the two strokes fuse
into one thick hit, further and they read as two notes. The grace is at half
the hit's level, about a ghost note under a hit. Since the grace sounds before
its row steps, the scheduler looks ahead a lead before every row, into the
next pattern or the first row of a grid when that comes next. A row with no
row before it, the synth's first or a theme's, is held back by the lead when
it flams, so the grace still comes first. A grid set less than the lead
before its first row misses that row's graces.

**Polymetric lanes** end in `|`: the steps before it loop at their own
length instead of filling the pattern, so `x..|` hits every third 16th and
drifts against the bar. A lane without the `|` is read as before: one
pattern, and in a grid a short lane rests for the remainder. A polymetric
lane runs on across pattern boundaries rather than restarting each pattern,
counted in 16ths from where its run began:

- a groove's lanes count from the synth's first pattern, so the phase in any
  pattern follows from the seed and the start;
- a grid's lanes count from the row its run began: a theme starting, or the
  drums passing between the generator, a `SetGrid` grid and a theme. Edits
  through `SetGrid` and a theme moving to its next grid or looping keep it
  running.

**Patches are code.** Built-in patches are Go tables. A game can add one-shots
through `ShotSpec` (validated, fuzzed), and palettes and leads through
`PaletteSpec` and `LeadSpec`, checked as a shot is but with a bed's release
and gain.

## What sointu has that we lack

sointu's unit types (from `patch.go` upstream), grouped by what they would give
us:

| need | sointu units | ours |
|---|---|---|
| modulation | `send` to any parameter of any unit, `oscillator` with `lfo`, `loadval` | `lfo` or `env` into `svf` cutoff |
| resonant filtering | `filter` (state-variable: frequency, resonance, low/band/high) | `svf` |
| grit | `distort` (drive), `hold` (sample-rate reduction), `crush` (bit depth), `clip` | `drive`, `crush` |
| space | `delay` (feedback, damp, note tracking, many taps, reverb by combs) | one delay bus |
| richer sources | `oscillator` color, shape, detune, unison; `noise` shape | four shapes |
| dynamics | `compressor`, `belleq` | none |
| routing | `add`, `push`, `pop`, `xch`, `aux`, `receive` | `mul` only |

sointu is a full tracker synth. We need far less of it: the rows marked
modulation, resonant filtering and grit cover most of the gap.

## What the industrial sound needs

| move | where you hear it | what it takes |
|---|---|---|
| a detuned, slowly sweeping drone | the bed under "Hurt" | resonant lowpass with a slow LFO on cutoff |
| a noise bed with a shape | tape hiss and air across *Ghosts* | bandpass noise, LFO on band and level |
| noise played as a drum or texture | the snares and metal hits of "Closer" | driven, filtered noise with fast envelopes |
| an acid-style bass | the bassline under "Closer" | resonant filter with an envelope on cutoff, plus drive |
| decay and damage | throughout | sample hold and bit crush, amount on a knob |
| syncopation and stutter | drum programming everywhere | ratchets and off-grid hits in the grooves |
| a dark room | the long tails of "Hurt" | a damped reverb send |

## Additions

`svf`, `lfo`, `drive`, `crush` and the reverb are in, with the `rust` mood as
their first user: resonant saws swept by slow lfos and overdriven, a
sample-and-hold noise bed through a crusher, a driven filter-envelope pulse,
and a dark room around all of it. The rest are candidates. Each keeps the VM's shape: data patches, a fixed stack, no
allocation on the audio thread, and validation that `ShotSpec` and the fuzz
test can extend.

1. **`svf`: a state-variable filter** (done). Cutoff, resonance, mode (low, band,
   high) and a modulation depth in octaves, which fills the unit's four
   parameters. It uses the trapezoidal form from Zavalishin and Simper below,
   which stays stable under fast cutoff changes. With a nonzero depth it pops a
   value `m` from the stack and runs at `cutoff × 2^(m × depth)` Hz, so an `env`
   or `lfo` pushed before it becomes a filter envelope or a sweep.
2. **`lfo`: a slow source** (done, in Hz; rows would keep it on the grid). Shape
   sine, triangle or sample-and-hold. It pushes a value in -1..1. Random steps
   from sample-and-hold are a staple of the industrial sound.
3. **`drive`: a waveshaper** (done). `tanh(k·x)` with a bias for even harmonics.
4. **`crush`: hold and bit depth** (done). Mid-tread, so silence stays silent.
5. **A reverb bus** beside the delay (done): a damped Freeverb-style network,
   with a Dattorro plate as the next step if it falls short.
6. **Groove ratchets, flams and polymeters** (done), as groove syntax, so
   syncopation stays data. Rust plays
   them in its `machine` groove on the industrial kit (`slam`, `clank`,
   `tick`, built from the grit ops), which a palette can now carry in place of
   the village kit. Its drums come only with tension: `tenseDrums` brings in
   drums the level leaves silent, from a quarter tension up. `forge` plays
   the same groove and kit at rest.

The cost to watch is per-sample math. A fixed `svf` computes its coefficient
once per note, as `lpf` does; a swept one recomputes it every 16 samples. On
2026-10-17 that rendered `rust` at about the cost of `dungeon` natively, where a
coefficient every sample doubled it. The reverb then took `rust` to about
1.6 times `dungeon`'s cost (measured 2026-10-17, native). The new ops left the
golden renders of the other moods byte-identical.

## Fitting the knobs

Patches stay fixed tables; the knobs scale them at run time, as `v.gain` already
scales every `out` and `send`.

**Grit** (`Params.Grit`, `:grit`) is in. Moods derive it from tension, and a
game can set it on its own. From 0 to 1 it triples `drive`, scaled back so a
full-scale input peaks where it did; it takes four bits off `crush` and lowers
its hold rate by an octave and a half; and it moves `svf` resonance 60% of the
way to its maximum. A sounding note glides to a new grit over about a tenth
of a second, and the units recompute their constants only as it moves.
One-shots stay at grit 0, as they stay at full level under the music gain.
Patches without those units ignore it, so the other moods render as before.

**Open** (`Params.Open`, `:open`) is in too: a mood line in level, clamped to
-1..1, that moves every `svf` cutoff up to two octaves either way, gliding as
grit does. A level can then open or close the filters instead of only adding
layers; `rust` closes them as it sinks. Moods without the line leave it at 0.

An industrial mood is then a palette that uses the new ops and a set of lines
like any other mood. The tension story stays the same and only sounds harsher.

## Sources

- Gordon Reid, [*Synth Secrets*](https://www.soundonsound.com/series/synth-secrets-sound-sound)
  (Sound On Sound, 1999–2004): subtractive synthesis from first principles, and
  recipes for drums, bells, strings and more out of oscillators, filters and
  envelopes.
- Andy Farnell, *Designing Sound* (MIT Press, 2010): procedural sound design,
  every sound from code and nothing sampled, as undertone works.
- Miller Puckette, [*The Theory and Technique of Electronic Music*](http://msp.ucsd.edu/techniques.htm):
  free; modulation, waveshaping, filters and delay-based effects with the math.
- Vadim Zavalishin, *The Art of VA Filter Design* (Native Instruments, free
  PDF), and Andrew Simper's [Cytomic technical papers](https://cytomic.com/technical-papers/):
  the trapezoidal SVF that suits `svf`.
- Julius O. Smith, [online books at CCRMA](https://ccrma.stanford.edu/~jos/):
  digital filters, and Schroeder and Freeverb reverbs in *Physical Audio Signal
  Processing*.
- Jon Dattorro, "Effect Design, Part 1" (JAES, 1997): the plate reverb most small
  engines copy.
- [sointu](https://github.com/vsariola/sointu): the closest ancestor, with an
  opcode set that shows what a tiny engine found worth adding.
- On the records themselves, interviews give technique rather than recipes:
  MusicTech's [Landmark Productions: *The Downward Spiral*](https://www.musictech.com/guides/essential-guide/nine-inch-nails-the-downward-spiral/)
  covers the samplers, drum machines and computer-built loops.

package engine

// ---- instruments (compact opcode tables, sointu-patch style) ----
// Two env→osc→out chains in one patch = two detuned layers; opOut
// accumulates, so layering needs no add opcode.

var drone = Patch{
	{opEnv, [4]float64{2.5, 2, 1, 4}},
	{opOsc, [4]float64{-0.06, shpSaw, 0, 1}},
	{opMul, [4]float64{}},
	{opLpf, [4]float64{280, 0, 0, 0}},
	{opOut, [4]float64{0.5, 0.42}},
	{opEnv, [4]float64{2.5, 2, 1, 4}},
	{opOsc, [4]float64{0.06, shpSaw, 0, 1}},
	{opMul, [4]float64{}},
	{opLpf, [4]float64{280, 0, 0, 0}},
	{opOut, [4]float64{0.5, 0.58}},
}

var pad = Patch{
	{opEnv, [4]float64{1.2, 1.5, 0.6, 1.8}},
	{opOsc, [4]float64{-0.04, shpSine, 0, 1}},
	{opMul, [4]float64{}},
	{opOut, [4]float64{0.5, 0.35}},
	{opEnv, [4]float64{1.4, 1.5, 0.6, 1.8}},
	{opOsc, [4]float64{0.04, shpSine, 0, 1}},
	{opMul, [4]float64{}},
	{opOut, [4]float64{0.5, 0.65}},
}

var bell = Patch{
	{opEnv, [4]float64{0.003, 1.4, 0, 0.5}},
	{opOsc, [4]float64{0, shpSine, 0, 1}},
	{opMul, [4]float64{}},
	{opSend, [4]float64{0.7, 0, 0, 0}},
	{opOut, [4]float64{0.5, 0.6}},
}

// ---- lead instruments (the lead track) ----
// Different species, same opcodes: inharmonic partials read as metal,
// ring-mod as clang, filtered pulse as wood/breath.

// chime: three sine partials at non-integer ratios (1, ~2.29, ~3.01)
var chime = Patch{
	{opEnv, [4]float64{0.002, 1.6, 0, 0.6}},
	{opOsc, [4]float64{0, shpSine, 0, 1}},
	{opMul, [4]float64{}},
	{opSend, [4]float64{0.6, 0, 0, 0}},
	{opOut, [4]float64{0.35, 0.6}},
	{opEnv, [4]float64{0.002, 1.1, 0, 0.5}},
	{opOsc, [4]float64{14.35, shpSine, 0, 1}},
	{opMul, [4]float64{}},
	{opOut, [4]float64{0.18, 0.4}},
	{opEnv, [4]float64{0.002, 0.7, 0, 0.4}},
	{opOsc, [4]float64{19.08, shpSine, 0, 1}},
	{opMul, [4]float64{}},
	{opOut, [4]float64{0.1, 0.65}},
}

// clang: ring-modulated sine pair (env x osc x osc) — eerie metal
var clang = Patch{
	{opEnv, [4]float64{0.002, 1.2, 0, 0.5}},
	{opOsc, [4]float64{0, shpSine, 0, 1}},
	{opOsc, [4]float64{16.9, shpSine, 0, 1}},
	{opMul, [4]float64{}},
	{opMul, [4]float64{}},
	{opSend, [4]float64{0.5, 0, 0, 0}},
	{opOut, [4]float64{0.4, 0.55}},
}

// kalimba: struck sine with a brief bright partial — woody
var kalimba = Patch{
	{opEnv, [4]float64{0.001, 0.35, 0, 0.15}},
	{opOsc, [4]float64{0, shpSine, 0, 1}},
	{opMul, [4]float64{}},
	{opSend, [4]float64{0.4, 0, 0, 0}},
	{opOut, [4]float64{0.45, 0.55}},
	{opEnv, [4]float64{0.001, 0.08, 0, 0.05}},
	{opOsc, [4]float64{19, shpSine, 0, 1}},
	{opMul, [4]float64{}},
	{opOut, [4]float64{0.2, 0.45}},
}

// pluck: Karplus-Strong string — harp/lute, the sound the osc set can't fake
var pluck = Patch{
	{opEnv, [4]float64{0.001, 2.5, 0, 0.4}},
	{opPluck, [4]float64{0, 0.996, 0, 0}},
	{opMul, [4]float64{}},
	{opLpf, [4]float64{2600, 0, 0, 0}},
	{opSend, [4]float64{0.45, 0, 0, 0}},
	{opOut, [4]float64{0.55, 0.55}},
}

// reed: filtered pulse, slow attack, sustained — breath, needs a longer gate
var reed = Patch{
	{opEnv, [4]float64{0.15, 0.5, 0.5, 0.25}},
	{opOsc, [4]float64{0, shpPulse, 0, 1}},
	{opMul, [4]float64{}},
	{opLpf, [4]float64{900, 0, 0, 0}},
	{opSend, [4]float64{0.3, 0, 0, 0}},
	{opOut, [4]float64{0.22, 0.5}},
}

// aurora pad: the pad's sine pair, swelling slowly and fading long, with a
// send so the delay bus smears it into a sky-wide wash
var veil = Patch{
	{opEnv, [4]float64{3, 2, 0.7, 4}},
	{opOsc, [4]float64{-0.07, shpSine, 0, 1}},
	{opMul, [4]float64{}},
	{opSend, [4]float64{0.2, 0, 0, 0}},
	{opOut, [4]float64{0.25, 0.3}},
	{opEnv, [4]float64{3.4, 2, 0.7, 4}},
	{opOsc, [4]float64{0.07, shpSine, 0, 1}},
	{opMul, [4]float64{}},
	{opSend, [4]float64{0.2, 0, 0, 0}},
	{opOut, [4]float64{0.25, 0.7}},
}

// overworld drone: sine pair — a bed, not a weight
var bed = Patch{
	{opEnv, [4]float64{3, 2, 1, 4}},
	{opOsc, [4]float64{-0.05, shpSine, 0, 1}},
	{opMul, [4]float64{}},
	{opOut, [4]float64{0.6, 0.45}},
	{opEnv, [4]float64{3, 2, 1, 4}},
	{opOsc, [4]float64{0.05, shpSine, 0, 1}},
	{opMul, [4]float64{}},
	{opOut, [4]float64{0.6, 0.55}},
}

// overworld air: same shape as air, opened up — wind, not rumble
var breeze = Patch{
	{opEnv, [4]float64{2, 2, 0.5, 3}},
	{opOsc, [4]float64{0, shpNoise, 0, 1}},
	{opMul, [4]float64{}},
	{opLpf, [4]float64{1400, 0, 0, 0}},
	{opLpf, [4]float64{1400, 0, 0, 0}},
	{opOut, [4]float64{0.9, 0.5}},
}

// ---- the void palette (below the dungeon) ----
// The dungeon's shapes taken lower and darker: lowpasses an octave or more
// down, slower swells, and a reverb send on the bed, so a mood's room
// (a large, dark one) has something to ring.

// abyss: the drone's detuned saws through two lowpass stages at 140 Hz,
// where the drone has one at 280, so only the fundamental and a hint of the
// next partial get through
var abyss = Patch{
	{opEnv, [4]float64{4, 2, 1, 6}},
	{opOsc, [4]float64{-0.06, shpSaw, 0, 1}},
	{opMul, [4]float64{}},
	{opLpf, [4]float64{140, 0, 0, 0}},
	{opLpf, [4]float64{140, 0, 0, 0}},
	{opVerb, [4]float64{0.15}},
	{opOut, [4]float64{0.4, 0.42}},
	{opEnv, [4]float64{4, 2, 1, 6}},
	{opOsc, [4]float64{0.06, shpSaw, 0, 1}},
	{opMul, [4]float64{}},
	{opLpf, [4]float64{140, 0, 0, 0}},
	{opLpf, [4]float64{140, 0, 0, 0}},
	{opVerb, [4]float64{0.15}},
	{opOut, [4]float64{0.4, 0.58}},
}

// murk: the pad's sine pair an octave down, swelling as slowly as the veil
// and sent to the reverb instead of the delay
var murk = Patch{
	{opEnv, [4]float64{3, 2, 0.7, 4}},
	{opOsc, [4]float64{-12.05, shpSine, 0, 1}},
	{opMul, [4]float64{}},
	{opVerb, [4]float64{0.3}},
	{opOut, [4]float64{0.2, 0.35}},
	{opEnv, [4]float64{3.4, 2, 0.7, 4}},
	{opOsc, [4]float64{-11.95, shpSine, 0, 1}},
	{opMul, [4]float64{}},
	{opVerb, [4]float64{0.3}},
	{opOut, [4]float64{0.2, 0.65}},
}

// rumble: the air's noise under two lowpasses at 180 Hz, a pressure more
// than a sound, raised to make up the level the lower cutoff takes away
var rumble = Patch{
	{opEnv, [4]float64{3, 3, 0.4, 4.5}},
	{opOsc, [4]float64{0, shpNoise, 0, 1}},
	{opMul, [4]float64{}},
	{opLpf, [4]float64{180, 0, 0, 0}},
	{opLpf, [4]float64{180, 0, 0, 0}},
	{opVerb, [4]float64{0.25}},
	{opOut, [4]float64{2.5, 0.5}},
}

// ---- the stratosphere's patch ----

// haze: the veil thinned to a single sine with a reverb send beside its
// delay send, so the mood's bright room carries the wash
var haze = Patch{
	{opEnv, [4]float64{3.5, 2, 0.6, 5}},
	{opOsc, [4]float64{0, shpSine, 0, 1}},
	{opMul, [4]float64{}},
	{opSend, [4]float64{0.25, 0, 0, 0}},
	{opVerb, [4]float64{0.4}},
	{opOut, [4]float64{0.3, 0.5}},
}

// ---- the drum kit (rhythmic moods) ----
// Each drum is played at a fixed note on its own track, so its trim is
// baked into its output gain rather than kept in a table like leadTrim.
// Balanced solo (2026-10-11): the clap within 4 dB of the kick while
// sounding, the shaker about 9 dB under, as hats sit. TestKitBalance holds
// looser bounds (6 dB, and 6 to 18 dB under) so retuning a patch has room;
// re-measure and redate this when a patch changes.

// kick: the pulse's swept sine, falling fast from about 300 Hz to its note
// (play it near 62 Hz, which leaves the sub to a game's own impacts), plus a
// few milliseconds of highpassed noise so it still reads on a phone speaker,
// which cannot play the thump
var kick = Patch{
	{opEnv, [4]float64{0.001, 0.22, 0, 0.08}},
	{opOsc, [4]float64{0, shpSine, 28, 0.02}},
	{opMul, [4]float64{}},
	{opOut, [4]float64{0.9, 0.5}},
	{opEnv, [4]float64{0.0005, 0.005, 0, 0.004}},
	{opOsc, [4]float64{0, shpNoise, 0, 1}},
	{opMul, [4]float64{}},
	{opHpf, [4]float64{2000, 0, 0, 0}},
	{opOut, [4]float64{0.5, 0.5}},
}

// clap: three or four quick re-hits (noise under a squared 50 Hz sine, which
// peaks every 10 ms and falls silent between) for the first 30 ms, then a
// noise tail and a short swept sine that both swell in after them.
// Closer to a frame drum than a backbeat snare.
var clap = Patch{
	{opEnv, [4]float64{0.001, 0.025, 0, 0.01}},
	{opOsc, [4]float64{0, shpNoise, 0, 1}},
	{opMul, [4]float64{}},
	{opOsc, [4]float64{-21.65, shpSine, 0, 1}}, // 50 Hz from the clap's note
	{opMul, [4]float64{}},
	{opOsc, [4]float64{-21.65, shpSine, 0, 1}}, // twice: sin² keeps the bursts apart
	{opMul, [4]float64{}},
	{opHpf, [4]float64{900, 0, 0, 0}},
	{opOut, [4]float64{1.1, 0.42}},
	{opEnv, [4]float64{0.05, 0.16, 0, 0.08}},
	{opOsc, [4]float64{0, shpNoise, 0, 1}},
	{opMul, [4]float64{}},
	{opHpf, [4]float64{1000, 0, 0, 0}},
	{opLpf, [4]float64{6000, 0, 0, 0}},
	{opSend, [4]float64{0.15, 0, 0, 0}},
	{opOut, [4]float64{0.6, 0.42}},
	{opEnv, [4]float64{0.04, 0.07, 0, 0.04}},
	{opOsc, [4]float64{0, shpSine, 7, 0.02}},
	{opMul, [4]float64{}},
	{opOut, [4]float64{0.45, 0.45}},
}

// shaker: noise band-passed to about 4-8 kHz, 24 dB/octave on the top side
// (four one-pole lowpasses). Highpassing alone is not enough: white noise puts most of its energy in the top octaves, so without
// the lowpasses it is a hiss centred near 14 kHz.
var shaker = Patch{
	{opEnv, [4]float64{0.004, 0.035, 0, 0.025}},
	{opOsc, [4]float64{0, shpNoise, 0, 1}},
	{opMul, [4]float64{}},
	{opHpf, [4]float64{4000, 0, 0, 0}},
	{opHpf, [4]float64{4000, 0, 0, 0}},
	{opLpf, [4]float64{8000, 0, 0, 0}},
	{opLpf, [4]float64{8000, 0, 0, 0}},
	{opLpf, [4]float64{8000, 0, 0, 0}},
	{opLpf, [4]float64{8000, 0, 0, 0}},
	{opOut, [4]float64{1.7, 0.62}},
}

// tension pulse: a soft swept-sine tom, descendant of the techno kick
var pulse = Patch{
	{opEnv, [4]float64{0.002, 0.15, 0, 0.08}},
	{opOsc, [4]float64{0, shpSine, 18, 0.05}},
	{opMul, [4]float64{}},
	{opOut, [4]float64{0.7, 0.5}},
}

var air = Patch{
	{opEnv, [4]float64{2.5, 2.5, 0.4, 3.5}},
	{opOsc, [4]float64{0, shpNoise, 0, 1}},
	{opMul, [4]float64{}},
	// two one-pole stages: a single pole leaks enough top end that the
	// air track *brightened* with depth instead of darkening
	{opLpf, [4]float64{300, 0, 0, 0}},
	{opLpf, [4]float64{300, 0, 0, 0}},
	{opOut, [4]float64{1.1, 0.5}},
}

// ---- the rust palette (industrial) ----
// Resonant filters that move within a note, so the bed breathes and grinds
// instead of sitting still, and drive and crush for grit to work on: as
// tension rises the saws overdrive, the hiss degrades and the pulse snarls.
// Everything sends to the reverb: a large, dark room around the whole bed.

// rust: detuned saws through a resonant lowpass, each side swept by its own
// slow lfo at a different rate, so the pair drifts in and out of phase
var rust = Patch{
	{opEnv, [4]float64{3, 2, 1, 4}},
	{opOsc, [4]float64{-0.08, shpSaw, 0, 1}},
	{opMul, [4]float64{}},
	{opLfo, [4]float64{0.07, 0}},
	{opSvf, [4]float64{260, 0.75, 0, 1.2}},
	{opDrive, [4]float64{1.5, 0.1}},
	{opSend, [4]float64{0.15, 0, 0, 0}},
	{opVerb, [4]float64{0.35}},
	{opOut, [4]float64{0.45, 0.35}},
	{opEnv, [4]float64{3, 2, 1, 4}},
	{opOsc, [4]float64{0.08, shpSaw, 0, 1}},
	{opMul, [4]float64{}},
	{opLfo, [4]float64{0.05, 1}},
	{opSvf, [4]float64{260, 0.75, 0, 1.2}},
	{opDrive, [4]float64{1.5, 0.1}},
	{opSend, [4]float64{0.15, 0, 0, 0}},
	{opVerb, [4]float64{0.35}},
	{opOut, [4]float64{0.45, 0.65}},
}

// smear: a pulse pad in a wandering bandpass, more vowel than chord
var smear = Patch{
	{opEnv, [4]float64{1.5, 2, 0.5, 2.5}},
	{opOsc, [4]float64{0, shpPulse, 0, 1}},
	{opMul, [4]float64{}},
	{opLfo, [4]float64{0.2, 1}},
	{opSvf, [4]float64{700, 0.6, 1, 1}},
	{opSend, [4]float64{0.35, 0, 0, 0}},
	{opVerb, [4]float64{0.5}},
	{opOut, [4]float64{0.5, 0.5}},
}

// hiss: noise as an instrument, a tape-hiss bed whose band jumps somewhere
// new a couple of times a second
var hiss = Patch{
	{opEnv, [4]float64{2, 2.5, 0.5, 3.5}},
	{opOsc, [4]float64{0, shpNoise, 0, 1}},
	{opMul, [4]float64{}},
	{opLfo, [4]float64{2.3, 2}},
	{opSvf, [4]float64{1500, 0.7, 1, 1.3}},
	{opCrush, [4]float64{11025, 10}},
	{opSend, [4]float64{0.4, 0, 0, 0}},
	{opVerb, [4]float64{0.4}},
	{opOut, [4]float64{0.55, 0.5}},
}

// grind: the tension pulse with teeth, a saw whose resonant lowpass snaps
// open on each hit and closes as it decays: a filter envelope
var grind = Patch{
	{opEnv, [4]float64{0.002, 0.18, 0, 0.08}},
	{opOsc, [4]float64{0, shpSaw, 0, 1}},
	{opMul, [4]float64{}},
	{opEnv, [4]float64{0.001, 0.09, 0, 0.05}},
	{opSvf, [4]float64{90, 0.8, 0, 4}},
	{opDrive, [4]float64{2, 0.2}},
	{opVerb, [4]float64{0.2}},
	// 0.6, not 0.8: on rust's downbeats it lands with the kick and the
	// drone, and at 0.8 the three peaked over -2 dBFS (#73)
	{opOut, [4]float64{0.6, 0.5}},
}

// ---- the industrial kit (rust's drums) ----
// The kick, backbeat and top rebuilt from the grit ops, so tension, which
// brings them in, also roughens them.

// slam: the kick's falling sine overdriven into a square-ish punch
var slam = Patch{
	{opEnv, [4]float64{0.001, 0.26, 0, 0.1}},
	{opOsc, [4]float64{0, shpSine, 30, 0.03}},
	{opMul, [4]float64{}},
	{opDrive, [4]float64{3, 0.15}},
	{opOut, [4]float64{0.75, 0.5}},
	{opEnv, [4]float64{0.0005, 0.006, 0, 0.004}},
	{opOsc, [4]float64{0, shpNoise, 0, 1}},
	{opMul, [4]float64{}},
	{opHpf, [4]float64{2500, 0, 0, 0}},
	{opOut, [4]float64{0.5, 0.5}},
}

// clank: a snare of crushed noise through a ringing bandpass, over a
// ring-modulated body that sounds struck rather than skinned
var clank = Patch{
	{opEnv, [4]float64{0.001, 0.14, 0, 0.08}},
	{opOsc, [4]float64{0, shpNoise, 0, 1}},
	{opMul, [4]float64{}},
	{opSvf, [4]float64{1900, 0.55, 1, 0}},
	{opCrush, [4]float64{9000, 7}},
	{opVerb, [4]float64{0.3}},
	{opOut, [4]float64{1.2, 0.45}},
	{opEnv, [4]float64{0.001, 0.07, 0, 0.04}},
	{opOsc, [4]float64{0, shpSine, 0, 1}},
	{opOsc, [4]float64{13.7, shpSine, 0, 1}},
	{opMul, [4]float64{}},
	{opMul, [4]float64{}},
	{opOut, [4]float64{0.45, 0.55}},
}

// tick: a metallic hat, two pulse waves ring-modulated at an inharmonic
// ratio and highpassed, very short
var tick = Patch{
	{opEnv, [4]float64{0.001, 0.035, 0, 0.02}},
	{opOsc, [4]float64{0, shpPulse, 0, 1}},
	{opOsc, [4]float64{11.6, shpPulse, 0, 1}},
	{opMul, [4]float64{}},
	{opMul, [4]float64{}},
	{opHpf, [4]float64{6000, 0, 0, 0}},
	{opHpf, [4]float64{6000, 0, 0, 0}},
	{opOut, [4]float64{0.9, 0.6}},
}

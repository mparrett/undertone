package engine

import "sync/atomic"

// kernel is the sound engine inside a Synth: the voices that run patches,
// the delay and the room they send to, the one-shot lane, the two bus
// levels, the meters, and the count of frames rendered. It plays what it is
// handed and knows nothing of what decided it: no Params, no rows or
// patterns, no scale, no layer names. The music layer, the rest of Synth,
// sits over it and hands notes down.
//
// The line is not yet clean: a voice still counts a note's length in rows
// and holds a waiting note as the sequencer's trackRow, and Synth.frame runs
// both sides. Each method here, though, is the kernel's alone, and
// TestKernelLine keeps a music word from being written into one.
type kernel struct {
	voices  []Voice       // the music's, one per track; which is which is the music layer's to know
	dvoices [nDrums]Voice // the drum lanes'
	dl, dr  []float64     // delay lines
	dpos    int
	bus     sends // this frame's delay and reverb sends
	verb    *reverb
	fx      sfx // one-shot lane (sfx.go); the sequencer never sees it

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

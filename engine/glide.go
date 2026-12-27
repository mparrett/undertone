package engine

// A glide is a parameter change that takes time: the music moves from the
// parameters playing to the ones asked for over a number of frames, where
// SetParameters lands them whole at one moment (GlideParameters).
//
// What part-way means depends on the setting:
//
//   - Levels and tone (the layers' gains, grit, open, the dB trims) move
//     every row. The pattern is drawn again at the new levels, as an AtOnce
//     change draws it, so notes already sounding fade to them.
//   - Chances and the tempo (the densities, drum busy, swing, feel, the
//     room, BPM, and the level and tension an arrangement's knobs read)
//     move at each pattern boundary: a pattern is drawn whole from
//     one set of them, and a tempo that moved mid-pattern would move the
//     boundary a game may be counting to.
//   - Everything else is one thing or another (the key and scale, the lead,
//     the palette, the groove, the seed, the fifth's interval, the mutes, the
//     temperament) and changes once, at the first pattern boundary: where a
//     change that does not glide would land it. Later in the glide, half-way
//     say, never comes for a caller that keeps replacing its glide with a
//     newer one, as a driver following a falling tension does.
//
// The levels reach the target's when the frames run out. The glide itself
// ends at the first pattern boundary at or past that, where the parameters
// become the target's exactly: a glide shorter than what is left of its
// pattern still changes the key and the tempo where a pattern begins, and
// nowhere else.
//
// Progress is counted in rendered frames, so a glide renders the same every
// time. All of it runs on the audio thread and none of it allocates: the
// target is the change's own copy, and the start is kept here by value.
type glide struct {
	c        *paramCmd // the change on its way, nil when there is none
	from     Params    // the parameters playing as it began
	start    int64     // the frame it began at
	switched bool      // whether the one-or-the-other settings are the target's yet
	due      bool      // a row has stepped since the pattern was last drawn at its levels
}

// begin starts c's glide from the parameters playing, which are another
// glide's part-way when c replaces one.
func (g *glide) begin(s *Synth, c *paramCmd) {
	*g = glide{c: c, from: s.params, start: s.nframe}
	// from here an older change waiting for the boundary must not land over
	// it. It is taken out of its mailbox too, where it would otherwise go on
	// being reported as pending, and one-shots pitched to it, until the
	// boundary it will never land at. A newer one put there meanwhile stays.
	s.applied = c.seq
	if n := s.next.Load(); n != nil && n.seq < c.seq {
		s.next.CompareAndSwap(n, nil)
	}
}

// at is how far along the glide is, 0..1.
func (g *glide) at(s *Synth) float64 {
	return min(1, float64(s.nframe-g.start)/float64(g.c.over))
}

// row is the glide's part in a row's step. At a pattern boundary it sets the
// parameters the pattern is about to be drawn from; on any other row it only
// asks for the redraw, which waits for the block as an AtOnce change does,
// so the row steps from the pattern as it stands.
func (g *glide) row(s *Synth) {
	if s.row != 0 {
		g.due = true
		return
	}
	f := g.at(s)
	if f >= 1 {
		s.setParams(g.finish(s))
		return
	}
	if !g.switched {
		g.switched = true
		// the key a one-shot is pitched against is the target's from here
		s.cur.Store(g.c)
	}
	p := g.c.p
	blendChances(&p, &g.from, &g.c.p, f)
	blendLevels(&p, &g.from, &g.c.p, f)
	s.setParams(p)
}

// redraw moves the levels to where the glide is and draws the pattern
// playing again from them.
func (g *glide) redraw(s *Synth) {
	g.due = false
	if g.c == nil {
		return
	}
	f := g.at(s)
	p := s.params
	blendLevels(&p, &g.from, &g.c.p, f)
	s.setParams(p)
	s.redrawNow()
}

// finish ends the glide and returns its target, which is the change playing
// from here and the caller's to set.
func (g *glide) finish(s *Synth) Params {
	c := g.c
	*g = glide{}
	s.cur.Store(c)
	return c.p
}

// lerp is f of the way from a to b, and b itself at the end: the sum would
// miss it by a rounding.
func lerp(a, b, f float64) float64 {
	if f >= 1 {
		return b
	}
	return a + (b-a)*f
}

// blendLevels sets p's levels and tone to f of the way from a's to b's.
func blendLevels(p, a, b *Params, f float64) {
	p.DroneGain = lerp(a.DroneGain, b.DroneGain, f)
	p.FifthGain = lerp(a.FifthGain, b.FifthGain, f)
	p.AirGain = lerp(a.AirGain, b.AirGain, f)
	p.PulseGain = lerp(a.PulseGain, b.PulseGain, f)
	p.DrumGain = lerp(a.DrumGain, b.DrumGain, f)
	p.Grit = lerp(a.Grit, b.Grit, f)
	p.Open = lerp(a.Open, b.Open, f)
	p.LeadDB = lerp(a.LeadDB, b.LeadDB, f)
	p.PadDB = lerp(a.PadDB, b.PadDB, f)
	p.BassDB = lerp(a.BassDB, b.BassDB, f)
	p.MoodLeadDB = lerp(a.MoodLeadDB, b.MoodLeadDB, f)
	p.MoodPadDB = lerp(a.MoodPadDB, b.MoodPadDB, f)
}

// blendChances sets what a pattern is drawn from, and its tempo, to f of the
// way from a's to b's.
func blendChances(p, a, b *Params, f float64) {
	p.BPM = lerp(a.BPM, b.BPM, f)
	p.PadDensity = lerp(a.PadDensity, b.PadDensity, f)
	p.LeadDensity = lerp(a.LeadDensity, b.LeadDensity, f)
	p.DrumBusy = lerp(a.DrumBusy, b.DrumBusy, f)
	p.Swing = lerp(a.Swing, b.Swing, f)
	p.Feel = lerp(a.Feel, b.Feel, f)
	p.Room.Size = lerp(a.Room.Size, b.Room.Size, f)
	p.Room.Damp = lerp(a.Room.Damp, b.Room.Damp, f)
	// an arrangement's knobs read these for gains and chances alike, and a
	// chance moves only where a pattern is drawn whole
	p.Level = lerp(a.Level, b.Level, f)
	p.Tension = lerp(a.Tension, b.Tension, f)
}

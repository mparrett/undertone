package engine

import "testing"

// A bed layer a grid takes on mid-pattern sounds from the row it lands on, as
// SetGrid promises, not from the next pattern: the drone and fifth trigger
// only at row 0 and the pad at rows 0 and 8, and a grid without them blanked
// those rows as they played (#192). Handing back to the generator with
// SetGrid(nil) is the same case with every layer gained.
//
// What should sound is what the generator alone plays at that row, so each
// case is checked against a synth that never had a grid: with the arc off,
// where every bed layer plays, and with it on, where a layer the arc has
// taken out must stay out.
func TestBedLayerGainedMidPatternSounds(t *testing.T) {
	bed := []int{0, trackFifth, 2}
	sounding := func(s *Synth) map[int]bool {
		on := map[int]bool{}
		for _, tr := range bed {
			on[tr] = s.voices[tr].active && s.voices[tr].gate
		}
		return on
	}
	for _, arc := range []bool{false, true} {
		p, _ := DeriveMood("village", 3, 2, 0)
		p.NoPhrasing = !arc
		control := NewSynth(p)
		if !stepTo(control, 6) {
			t.Fatal("never reached row 6")
		}
		alone := sounding(control)
		if !arc && (!alone[0] || !alone[trackFifth] || !alone[2]) {
			t.Fatalf("without the arc the generator alone does not sound the drone, fifth and pad at row 5 (%v): the test proves nothing", alone)
		}
		for _, c := range []struct {
			name string
			to   *Grid
			gain []int // the tracks the change hands back to the generator
		}{
			{"drone and pad", &Grid{Generated: LayerDrone | LayerPad}, []int{0, 2}},
			{"back to the generator", nil, bed},
		} {
			s := NewSynth(p)
			s.SetGrid(&Grid{}) // no bed: the drone, fifth and pad are blanked as rows play
			if !stepTo(s, 5) {
				t.Fatal("never reached row 5")
			}
			for tr, on := range sounding(s) {
				if on {
					t.Fatalf("arc %v, %s: track %d sounds under a grid without a bed", arc, c.name, tr)
				}
			}
			s.SetGrid(c.to)
			if !stepTo(s, 6) { // row 5 has stepped
				t.Fatal("never reached row 6")
			}
			got := sounding(s)
			for _, tr := range bed {
				want := alone[tr]
				gained := false
				for _, g := range c.gain {
					gained = gained || g == tr
				}
				if !gained {
					want = false
				}
				if got[tr] != want {
					t.Errorf("arc %v, %s: track %d sounding %v at row 5, where the change landed; want %v", arc, c.name, tr, got[tr], want)
				}
			}
		}
	}
}

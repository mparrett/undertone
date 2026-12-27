package engine

import (
	"runtime"
	"testing"
)

// A change says where it will land, and lands there: on the first row of the
// next pattern for AtNextPattern, whichever row it was asked on.
func TestSetParametersLandsWhereItSays(t *testing.T) {
	for _, askAt := range []float64{0, 0.02, 0.5, 0.97, 2.999} {
		p := DeriveDungeon(7, 2, 0)
		s := NewSynth(p)
		row := float64(s.samplesPerRow) / SampleRate
		playedRMS(s, askAt*rows*row)
		q := p
		q.LeadDB = -7 // a value to know the change by
		l := s.SetParameters(q, AtNextPattern)
		if l.Row != 0 || l.At != AtNextPattern || l.Bounded {
			t.Errorf("asked %v patterns in: landing %+v, want row 0 at the next pattern, unbounded", askAt, l)
		}
		// row by row, to the first that plays the change
		for range 3 * rows {
			if s.params.LeadDB == -7 {
				break
			}
			playedRMS(s, row)
		}
		pos, _ := s.Position()
		if pos.Pattern != l.Pattern || pos.Row != 0 {
			t.Errorf("asked %v patterns in: landed at pattern %d row %d, the landing said pattern %d row 0", askAt, pos.Pattern, pos.Row, l.Pattern)
		}
	}
}

// Parameters have no row, grid or loop boundary of their own, so a request
// for one is bounded to the next pattern, and says so. AtOnce reports the row
// sounding.
func TestSetParametersBoundsWhatItCannotHonour(t *testing.T) {
	p := DeriveDungeon(7, 2, 0)
	s := NewSynth(p)
	playedRMS(s, 1.3*float64(rows*s.samplesPerRow)/SampleRate)
	for _, at := range []At{AtNextRow, AtNextGrid, AtNextLoop} {
		if l := s.SetParameters(p, at); !l.Bounded || l.At != AtNextPattern || l.Pattern != 2 || l.Row != 0 {
			t.Errorf("At %d: landing %+v, want bounded to the next pattern, 2", at, l)
		}
	}
	pos, _ := s.Position()
	if l := s.SetParameters(p, AtOnce); l.Bounded || l.At != AtOnce || l.Pattern != pos.Pattern || l.Row != pos.Row {
		t.Errorf("AtOnce: landing %+v, want the row sounding, pattern %d row %d", l, pos.Pattern, pos.Row)
	}
}

// A landing asked for before the synth has played a row is the first row.
func TestSetParametersBeforeTheFirstRow(t *testing.T) {
	p := DeriveDungeon(7, 2, 0)
	s := NewSynth(p)
	if l := s.SetParameters(p, AtNextPattern); l.Pattern != 0 || l.Row != 0 {
		t.Errorf("landing %+v before any row, want pattern 0 row 0", l)
	}
}

// The landing holds while the audio thread runs beside the caller: each
// change lands on the pattern it was told, however the call falls against a
// boundary. Run with -race.
func TestSetParametersLandingUnderARunningSynth(t *testing.T) {
	p := DeriveDungeon(7, 2, 0)
	p.BPM = 200 // short patterns, so boundaries come often
	s := NewSynth(p)
	stop := make(chan struct{})
	done := make(chan struct{})
	go func() {
		defer close(done)
		buf := make([]byte, 256)
		for {
			select {
			case <-stop:
				return
			default:
				s.Read(buf)
			}
		}
	}()
	for k := 1; k <= 40; k++ {
		q := p
		q.LeadDB = -float64(k) / 100 // a value to know this change by
		l := s.SetParameters(q, AtNextPattern)
		var c *paramCmd
		for c = s.cur.Load(); c.p.LeadDB != q.LeadDB; c = s.cur.Load() {
			runtime.Gosched()
		}
		if got := int(c.landed.Load()) - 1; got != l.Pattern {
			t.Errorf("change %d landed on pattern %d, its landing said %d", k, got, l.Pattern)
		}
	}
	close(stop)
	<-done
}

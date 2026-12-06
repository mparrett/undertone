package engine

import (
	"math"
	"testing"
)

// A phrasing arrives from a page or a game as numbers nothing has checked.
// One that is not a number, or is far out of range, must not reach the mix:
// the bus stage glides to it and the delay and room feed back on themselves,
// so a bad value there outlasts the settings that brought it.
func TestPhrasingIsSanitized(t *testing.T) {
	for name, spoil := range map[string]func(*Shade){
		"dark NaN":  func(s *Shade) { s.Dark = math.NaN() },
		"wash NaN":  func(s *Shade) { s.Wash = math.NaN() },
		"echo huge": func(s *Shade) { s.Echo = 1e300 },
		"echo +Inf": func(s *Shade) { s.Echo = math.Inf(1) },
		"room NaN":  func(s *Shade) { s.Room = math.NaN() },
		"open NaN":  func(s *Shade) { s.Open = math.NaN() },
	} {
		t.Run(name, func(t *testing.T) {
			p, ok := DeriveMood("dungeon", 1, 0, 1)
			if !ok || p.MoodPhrasing == nil {
				t.Fatal("dungeon has no phrasing to spoil")
			}
			ph := *p.MoodPhrasing
			for i := range ph.Shade {
				spoil(&ph.Shade[i])
			}
			p.Phrasing = &ph
			s := NewSynth(p)
			buf := make([]byte, 4*SampleRate*4)
			s.Read(buf)
			for _, x := range []float64{s.stage.dark, s.stage.wash, s.stage.echo, s.stage.lpL, s.stage.lpR} {
				if math.IsNaN(x) || math.IsInf(x, 0) {
					t.Fatalf("the bus stage holds %v", x)
				}
			}
			for i, x := range s.dl {
				if math.IsNaN(x) || math.IsInf(x, 0) {
					t.Fatalf("the delay line holds %v at %d", x, i)
				}
			}
		})
	}
}

func TestPhrasingSanitizedLeavesTheCallersAlone(t *testing.T) {
	p, _ := DeriveMood("dungeon", 1, 0, 1)
	ph := *p.MoodPhrasing
	ph.Ease, ph.BreakChance = math.NaN(), 7
	p.Phrasing = &ph
	q := p.sanitized()
	if !math.IsNaN(ph.Ease) || ph.BreakChance != 7 {
		t.Fatalf("the caller's phrasing was changed: %+v", ph)
	}
	if q.Phrasing.Ease != 0 || q.Phrasing.BreakChance != 1 {
		t.Fatalf("ease %v, break chance %v: want 0 and 1", q.Phrasing.Ease, q.Phrasing.BreakChance)
	}
	// a sound phrasing is passed through as it is, not copied
	p2, _ := DeriveMood("dungeon", 1, 0, 1)
	if p2.sanitized().Phrasing != p2.MoodPhrasing {
		t.Fatal("a sound phrasing was copied")
	}
}

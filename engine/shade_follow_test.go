package engine

import "testing"

// The colour the arc is heading to is the playing phrasing's for the section
// it is in. A change of mood, or of a phrasing's own colours or depth, that
// leaves the arc running must move it: the section's layers already follow
// the new phrasing, and its colour stayed the old mood's until the section
// ended.
func TestSectionColourFollowsTheSettings(t *testing.T) {
	for _, at := range []At{AtOnce, AtNextPattern} {
		for _, to := range []string{"meadow", "rust", "aurora"} {
			p, _ := DeriveMood("dungeon", 1, 0, 1)
			s := NewSynth(p)
			pattern := make([]byte, 4*s.samplesPerRow*rows)
			// into a section the dungeon colours
			found := false
			for i := 0; i < 64 && !found; i++ {
				s.Read(pattern)
				found = s.motif.started && s.motif.to != (Shade{}) && s.motif.secPos == 0
			}
			if !found {
				t.Fatal("the dungeon never reached a coloured section")
			}
			sec := s.motif.sec
			q, _ := DeriveMood(to, 1, 0, 1)
			if q.MoodPhrasing == nil || q.MoodPhrasing.Shade[sec] == p.MoodPhrasing.Shade[sec] {
				continue // nothing to tell apart
			}
			s.SetParameters(q, at)
			if at == AtOnce {
				s.Read(pattern[:4*s.samplesPerRow*2])
			} else {
				s.Read(pattern)
			}
			m := &s.motif
			if !m.started || !m.phr {
				t.Fatalf("%s: the arc is not running", to)
			}
			if want := m.shade(m.sec); m.to != want {
				t.Errorf("to %s, %v: in section %d the arc heads to %+v, want the mood's %+v", to, at, m.sec, m.to, want)
			}
		}
	}
}

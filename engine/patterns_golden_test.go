package engine

import (
	"crypto/sha256"
	"encoding/hex"
	"flag"
	"fmt"
	"hash"
	"io"
	"os"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"sync"
	"testing"
)

// The pattern golden pins what the generator draws and what the synth plays,
// row by row, so the generator's rules can be rewritten (docs/layers.md) and
// shown to play exactly what they did. derive.golden pins the derivation and
// render.golden a few renders within tolerances; neither would show a note
// moved or a gain changed in its last bit.
//
// It is written per architecture: drawPattern's gains contain products Go
// may fuse into multiply-adds on arm64 and not on amd64, so a trace can
// differ in a gain's last bit between them (the pulse's gain at pulse-gain
// 0.7 does). Each line is a fixture and a hash of its trace; run
// with -patterns.dump=DIR to write the traces themselves, and diff two dumps
// to see what moved.
var patternsDump = flag.String("patterns.dump", "", "write each pattern-golden fixture's full trace to this directory")

func patternsGoldenPath() string {
	return filepath.Join("testdata", "patterns_"+runtime.GOARCH+".golden")
}

// traceRows prints every sounding row of a pattern: track, row, note, gain as
// exact hex bits, gate and patch name.
func traceRows(w io.Writer, out *[nTracks][rows]trackRow) {
	for t := range out {
		for r, tr := range out[t] {
			if tr.note == 0 && tr.gain == 0 && tr.gateRows == 0 {
				continue
			}
			name := patchName(tr.patch)
			if name == "" && len(tr.patch) > 0 {
				name = fmt.Sprintf("anon%d", len(tr.patch))
			}
			fmt.Fprintf(w, " t%d.%d=%d/%s/%d/%s", t, r, tr.note, strconv.FormatFloat(tr.gain, 'x', -1, 64), tr.gateRows, name)
		}
	}
	fmt.Fprintln(w)
}

func traceDrums(w io.Writer, d *[nDrums][rows]drumHit) {
	for k := range d {
		for r, h := range d[k] {
			if h != (drumHit{}) {
				fmt.Fprintf(w, " d%d.%d=%v", k, r, h)
			}
		}
	}
	fmt.Fprintln(w)
}

// fixture is one line of the golden: a name and a trace written to a hash
// (and, with -patterns.dump, to a file).
type fixture struct {
	name string
	h    hash.Hash
	w    io.Writer
	f    *os.File
}

func newFixture(t *testing.T, name string) *fixture {
	x := &fixture{name: name, h: sha256.New()}
	x.w = x.h
	if *patternsDump != "" {
		f, err := os.Create(filepath.Join(*patternsDump, strings.ReplaceAll(name, "/", "_")+".txt"))
		if err != nil {
			t.Fatal(err)
		}
		x.f = f
		x.w = io.MultiWriter(x.h, f)
	}
	return x
}

func (x *fixture) line(extra string) string {
	if x.f != nil {
		x.f.Close()
	}
	return fmt.Sprintf("%s %s%s", x.name, hex.EncodeToString(x.h.Sum(nil))[:16], extra)
}

// rawEdges are host settings a mood's derivation never produces but a host
// may send afterwards, each at an edge of a rule in drawPattern.
var rawEdges = []struct {
	name string
	set  func(*Params)
}{
	{"density0", func(p *Params) { p.PadDensity, p.LeadDensity = 0, 0 }},
	{"density1", func(p *Params) { p.PadDensity, p.LeadDensity = 1, 1 }},
	{"density1.5", func(p *Params) { p.PadDensity, p.LeadDensity = 1.5, 1.5 }},
	{"gains-at-cut", func(p *Params) { p.DroneGain, p.FifthGain, p.PulseGain = 0.01, 0.01, 0.01 }},
	{"gains-past-cut", func(p *Params) { p.DroneGain, p.FifthGain, p.PulseGain = 0.0101, 0.0101, 0.0101 }},
	{"air0", func(p *Params) { p.AirGain = 0 }},
	{"pulse0.7", func(p *Params) { p.PulseGain = 0.7 }},
	{"pulse0.71", func(p *Params) { p.PulseGain = 0.71 }},
	{"pulse1", func(p *Params) { p.PulseGain = 1 }},
	{"pulse2", func(p *Params) { p.PulseGain = 2 }},
	{"no-lead", func(p *Params) { p.LeadName = ""; p.LeadDensity = 0.8 }},
	{"fifth+7", func(p *Params) { p.FifthOffset = 7 }},
	{"lift+5", func(p *Params) { p.LeadLift = 5 }},
}

// rawGenerator traces drawPattern and the voicing of its lines, with no
// synth: the chord drawn, the lead's and pad's lines, and the voiced rows,
// for patterns 0..3 on the pattern's own chord and 0..1 on each forced one.
func rawGenerator(w io.Writer, p Params) {
	for pat := range 4 {
		for c := -1; c < 4; c++ {
			if c >= 0 && pat > 1 {
				break
			}
			var end uint64
			drawTap = func(r rng) { end = r.s }
			out, l := drawPattern(p, pat, c)
			drawTap = nil
			// the pad's strikes as on and voice: their rows and gates show in
			// the voiced rows below
			pad := struct {
				on    [2]bool
				voice [2]int8
			}{l.pad.on, l.pad.voice}
			fmt.Fprintf(w, "pat %d chord %d drew %d lead %v pad %v rng %x\n", pat, c, l.chord, l.lead, pad, end)
			l.voice(&p, &out)
			traceRows(w, &out)
		}
		d := buildDrums(p, pat)
		traceDrums(w, &d)
	}
}

// playTrace runs s for n patterns, tracing each pattern as it finished playing
// (after grids, feel and the arc) and hashing every sample rendered. at, if
// set, runs as row row of pattern pat is about to step.
//
// It reads up to each row boundary rather than a frame at a time: rowLeft
// counts the frames before the next Read steps a row, and output does not
// depend on how Reads are sized.
func playTrace(w io.Writer, s *Synth, n int, at func(s *Synth, pat, row int)) string {
	pcm := sha256.New()
	buf := make([]byte, 4*1024)
	for {
		if s.rowLeft == 0 {
			// pats still holds the pattern that finished when the row about
			// to step is a new pattern's first; the last pattern ends here,
			// its final row read out whole
			if s.row == 0 && s.pat > 0 {
				fmt.Fprintf(w, "pat %d\n", s.pat-1)
				traceRows(w, &s.pats)
				traceDrums(w, &s.drums)
				if s.pat == n {
					break
				}
			}
			if at != nil {
				at(s, s.pat, s.row)
			}
		}
		// to the boundary, or one frame when at it: that frame steps the row
		k := min(max(s.rowLeft, 1), 1024)
		s.Read(buf[:4*k])
		pcm.Write(buf[:4*k])
	}
	return hex.EncodeToString(pcm.Sum(nil))[:16]
}

func TestPatternGolden(t *testing.T) {
	if *patternsDump != "" {
		if err := os.MkdirAll(*patternsDump, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	var lines []string

	// Every built-in mood, over seeds, levels and tensions that cross the
	// derivation's bands (the fifth steps at 0.4 and 0.75).
	for _, mood := range MoodNames() {
		for _, seed := range []uint64{1, 0x5eed1234} {
			for _, level := range []int{0, 5, 9} {
				for _, tension := range []float64{0, 0.4, 0.75, 1} {
					p, ok := DeriveMood(mood, seed, level, tension)
					if !ok {
						t.Fatalf("no mood %q", mood)
					}
					x := newFixture(t, fmt.Sprintf("raw/%s/%d/%d/%v", mood, seed, level, tension))
					rawGenerator(x.w, p)
					lines = append(lines, x.line(""))
				}
			}
		}
		for _, e := range rawEdges {
			p, _ := DeriveMood(mood, 7, 5, 0.5)
			e.set(&p)
			x := newFixture(t, fmt.Sprintf("edge/%s/%s", mood, e.name))
			rawGenerator(x.w, p)
			lines = append(lines, x.line(""))
		}
	}

	// The play fixtures render minutes of audio between them, so they run
	// side by side; each line keeps its fixture's place.
	played := make([]string, len(playFixtures))
	var wg sync.WaitGroup
	for i, c := range playFixtures {
		x := newFixture(t, "play/"+c.name)
		wg.Go(func() {
			s := NewSynth(c.params())
			if c.setup != nil {
				c.setup(s)
			}
			pcm := playTrace(x.w, s, c.patterns, c.at)
			played[i] = x.line(" pcm=" + pcm)
		})
	}
	wg.Wait()
	lines = append(lines, played...)

	got := strings.Join(lines, "\n") + "\n"
	path := patternsGoldenPath()
	if *update {
		if err := os.WriteFile(path, []byte(got), 0o644); err != nil {
			t.Fatal(err)
		}
		return
	}
	want, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("%v: write it with go test -run TestPatternGolden -update on %s", err, runtime.GOARCH)
	}
	if string(want) == got {
		return
	}
	wl := strings.Split(string(want), "\n")
	gl := strings.Split(got, "\n")
	bad := 0
	for i := 0; i < max(len(wl), len(gl)); i++ {
		var w, g string
		if i < len(wl) {
			w = wl[i]
		}
		if i < len(gl) {
			g = gl[i]
		}
		if w != g {
			if bad < 20 {
				t.Errorf("line %d:\n  want %s\n  got  %s", i+1, w, g)
			}
			bad++
		}
	}
	t.Errorf("%d fixtures differ from %s; -patterns.dump=DIR writes their traces", bad, path)
}

func moodParams(mood string, seed uint64, level int, tension float64) Params {
	p, _ := DeriveMood(mood, seed, level, tension)
	return p
}

// playFixtures run a synth long enough for memory and the arc to reach their
// branches: a phrase's fresh lines, repeats, varies, redraws and homes, chord
// drift and breaks, and the hand-offs between grids and the generator.
var playFixtures = []struct {
	name     string
	params   func() Params
	patterns int
	setup    func(s *Synth)
	at       func(s *Synth, pat, row int)
}{
	{name: "village/full", params: func() Params { return moodParams("village", 3, 5, 0.3) }, patterns: 32},
	{name: "village/no-memory", params: func() Params {
		p := moodParams("village", 3, 5, 0.3)
		p.NoMemory = true
		return p
	}, patterns: 16},
	{name: "village/no-phrasing", params: func() Params {
		p := moodParams("village", 3, 5, 0.3)
		p.NoPhrasing = true
		return p
	}, patterns: 16},
	{name: "village/bare", params: func() Params {
		p := moodParams("village", 3, 5, 0.3)
		p.NoMemory, p.NoPhrasing = true, true
		return p
	}, patterns: 8},
	{name: "dungeon/low", params: func() Params { return moodParams("dungeon", 11, 2, 0.1) }, patterns: 32},
	{name: "rust/tense", params: func() Params { return moodParams("rust", 5, 8, 0.9) }, patterns: 24},
	{name: "village/muted-pad", params: func() Params {
		p := moodParams("village", 3, 5, 0.3)
		p.Mute = LayerPad
		return p
	}, patterns: 4},
	{name: "village/written-lead", params: func() Params { return moodParams("village", 3, 5, 0.3) }, patterns: 16,
		setup: func(s *Synth) {
			g := Grid{Generated: BedLayers | LayerPulse, Varies: LayerLead, Arc: LayerLead}
			copy(g.Lead[:], []int{1, 0, 3, 0, 5, 0, 0, 4, 3, 0, 2, 0, 1, 0, 0, 0})
			s.SetGrid(&g)
		}},
	{name: "village/written-hand-back", params: func() Params { return moodParams("village", 3, 5, 0.3) }, patterns: 12,
		setup: func(s *Synth) {
			g := Grid{Generated: BedLayers | LayerPulse, Varies: LayerLead, Arc: LayerLead | LayerBass}
			for r, d := range []int{1, 0, 3, 0, 5, 0, 0, 4, 3, 0, 2, 0, 1, 0, 0, 0} {
				g.Lead[r] = d
				g.Bass[r] = d
			}
			s.SetGrid(&g)
		},
		at: func(s *Synth, pat, row int) {
			if pat == 6 && row == 5 {
				s.SetGrid(nil)
			}
		}},
	{name: "village/dense-written", params: func() Params { return moodParams("village", 3, 5, 0.6) }, patterns: 16,
		setup: func(s *Synth) {
			g := Grid{Generated: BedLayers | LayerPulse, Varies: LayerLead}
			for r := range rows {
				g.Lead[r] = 1 + r%5
			}
			s.SetGrid(&g)
		}},
	{name: "village/sparse-lead", params: func() Params {
		p := moodParams("village", 9, 5, 0.5)
		p.LeadDensity = 0.15
		return p
	}, patterns: 24},
	{name: "village/memory-off-at-once", params: func() Params { return moodParams("village", 3, 5, 0.3) }, patterns: 4,
		at: func(s *Synth, pat, row int) {
			if pat == 1 && row == 5 {
				p := moodParams("village", 3, 5, 0.3)
				p.NoMemory, p.NoPhrasing = true, true
				s.SetParameters(p, AtOnce)
			}
		}},
	{name: "village/hand-back", params: func() Params { return moodParams("village", 3, 5, 0.3) }, patterns: 4,
		setup: func(s *Synth) { s.SetGrid(&Grid{}) },
		at: func(s *Synth, pat, row int) {
			if pat == 1 && row == 5 {
				s.SetGrid(nil)
			}
		}},
	{name: "village/at-once", params: func() Params { return moodParams("village", 3, 5, 0.3) }, patterns: 4,
		at: func(s *Synth, pat, row int) {
			if pat == 1 && row == 5 {
				s.SetParameters(moodParams("village", 3, 5, 0.8), AtOnce)
			}
		}},
	{name: "village/next-pattern", params: func() Params { return moodParams("village", 3, 5, 0.3) }, patterns: 4,
		at: func(s *Synth, pat, row int) {
			if pat == 1 && row == 5 {
				s.SetParameters(moodParams("village", 3, 5, 0.8), AtNextPattern)
			}
		}},
	{name: "village/glide", params: func() Params { return moodParams("village", 3, 5, 0.6) }, patterns: 6,
		at: func(s *Synth, pat, row int) {
			if pat == 1 && row == 0 {
				s.GlideParameters(moodParams("village", 3, 5, 0.85), 4)
			}
		}},
}

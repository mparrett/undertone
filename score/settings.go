package score

import (
	"fmt"
	"slices"
	"strconv"

	"github.com/mparrett/undertone/engine"
)

// Settings lays a partial settings map, the one undertone/set-parameters
// takes, over p. A key it does not know is passed over, so an older host
// plays a newer map, and an absent key keeps its value, so live-coding is
// calling it again with what changed. What would leave the wrong thing
// playing unnoticed is an error instead, checked before p changes: a
// :palette or :bass that names nothing, a :mute layer that is no layer's.
func Settings(p *engine.Params, v any) error {
	m, ok := asMap(v)
	if !ok {
		return fmt.Errorf("settings are a map, got %s", show(v))
	}
	if err := retiredKey(m, "bell-density", "bell-lift"); err != nil {
		return err
	}
	// the names a settings map refers to, namespaced (:palette/dungeon,
	// :lead/reed), read before p changes so a wrong one leaves nothing behind
	var pal *engine.Palette
	if m["palette"] != nil {
		s, err := ref(m["palette"], "palette")
		if err != nil {
			return fmt.Errorf(":palette: %w", err)
		}
		bank, ok := engine.PaletteByName(s)
		if !ok {
			return fmt.Errorf("unknown palette :palette/%s", s)
		}
		pal = &bank
	}
	mood, setMood, err := refOrNone(m, "mood", "mood")
	if err != nil {
		return err
	}
	groove, setGroove, err := refOrNone(m, "groove", "groove")
	if err != nil {
		return err
	}
	lead, setLead, err := refOrNone(m, "lead", "lead")
	if err != nil {
		return err
	}
	bass, err := bassName(m)
	if err != nil {
		return err
	}
	// an arrangement other than the built-in six: experimental, and checked
	// before p changes like :palette
	arr, setArr, err := refOrNone(m, "arrangement", "arrangement")
	if err != nil {
		return err
	}
	if arr != "" && !slices.Contains(engine.ArrangementNames(), arr) {
		return fmt.Errorf("unknown arrangement :arrangement/%s", arr)
	}
	// the mood's own layers, as a derived map hands them on: a name a derive
	// registered, or :none for a mood with none; absent keeps the current
	moodArr, setMoodArr, err := refOrNone(m, "mood-arrangement", "arrangement")
	if err != nil {
		return err
	}
	if _, ok := engine.ArrangementSpecByName(moodArr); moodArr != "" && !ok {
		return fmt.Errorf("unknown mood arrangement :arrangement/%s", moodArr)
	}
	// The mood's temperament, as a derived map hands it on: present and nil
	// is a mood with none, absent keeps the current one. Read before p
	// changes, like :palette, so a bad entry leaves nothing behind.
	phr, mem := p.MoodPhrasing, p.MoodMemory
	_, setPhr := m["mood-phrasing"]
	if setPhr {
		if phr, err = Phrasing(m["mood-phrasing"]); err != nil {
			return err
		}
	}
	_, setMem := m["mood-memory"]
	if setMem {
		if mem, err = Memory(m["mood-memory"]); err != nil {
			return err
		}
	}
	// :phrasing and :memory say whether to play the mood's; the fields say
	// whether not to
	off := []struct {
		key string
		dst *bool
	}{{"phrasing", &p.NoPhrasing}, {"memory", &p.NoMemory}}
	for _, o := range off {
		if v := m[o.key]; v != nil {
			if _, ok := v.(bool); !ok {
				return fmt.Errorf(":%s must be true or false", o.key)
			}
		}
	}
	mute, setMute := p.Mute, false
	if v := m["mute"]; v != nil { // absent keeps the current mute, as every key does
		if mute, err = Layers("mute", v); err != nil {
			return err
		}
		setMute = true
	}
	// :mood selects the patch palette, which is the one thing not expressible
	// as a scalar in the map. Deriving a throwaway params for the mood is how
	// the host gets that palette without exporting the patch tables.
	if setMood && mood != "" {
		if d, ok := engine.DeriveMood(mood, 1, 0, 0); ok {
			// The palette's lead track holds the mood's seed-1 lead, so its name and
			// gate come too; a :lead below still overrides all three.
			p.Palette = d.Palette
			p.LeadName, p.LeadGate = d.LeadName, d.LeadGate
			// and its temperament, which plays by default: the last mood's
			// under this one's palette would be neither. An explicit
			// :mood-phrasing or :mood-memory in the same map still wins.
			if !setPhr {
				phr = d.MoodPhrasing
			}
			if !setMem {
				mem = d.MoodMemory
			}
			if !setMoodArr {
				moodArr, setMoodArr = d.MoodArrangement, true
			}
		}
	}
	// :palette names a bank directly, for a mood the host has no row for. The
	// bank's lead track takes the current lead, since a partial map
	// need not carry :lead.
	if pal != nil {
		p.Palette = *pal
		engine.ApplyLead(p, p.LeadName)
	}
	for _, f := range settingNumbers {
		if n, ok := number(m[f.key]); ok {
			*f.dst(p) = n
		}
	}
	for _, f := range settingIntegers {
		if n, ok := integer(m[f.key]); ok {
			*f.dst(p) = n
		}
	}
	if vec, ok := m["scale"].([]any); ok {
		if sc, ok := integers(vec); ok {
			p.Scale = sc
		}
	}
	if setGroove {
		p.Groove = groove
	}
	if setMute {
		p.Mute = mute
	}
	if setArr {
		p.Arrangement = arr
	}
	if setMoodArr {
		p.MoodArrangement = moodArr
	}
	p.MoodPhrasing, p.MoodMemory = phr, mem
	// the game's switches for the mood's temperament; absent keeps them
	for _, o := range off {
		if on, ok := m[o.key].(bool); ok {
			*o.dst = !on
		}
	}
	if setLead {
		if lead == "" {
			// As a lead-less mood derives: no name, so the generator plays
			// nothing, and the bell lead back on the lead track, where a
			// grid's authored lead plays. Every bank, registered ones too, starts
			// on the bell lead, so with no :palette here any bank's will do.
			bank, _ := engine.PaletteByName("dungeon")
			if pal != nil {
				bank = *pal
			}
			p.LeadName, p.LeadGate, p.Palette.Lead = "", 0, bank.Lead
		} else {
			engine.ApplyLead(p, lead)
		}
	}
	// After :mood and :palette, which bring their own bass: a :bass in the
	// same map is the one heard.
	if bass != "" {
		engine.ApplyBass(p, bass)
	}
	if n, ok := Seed(m["seed"]); ok {
		p.Seed = n
	}
	return nil
}

// The settings that are a number each, by key. Room's two are the only ones
// not a field of Params itself.
var settingNumbers = []struct {
	key string
	dst func(*engine.Params) *float64
}{
	{"bpm", func(p *engine.Params) *float64 { return &p.BPM }},
	{"drone-gain", func(p *engine.Params) *float64 { return &p.DroneGain }},
	{"fifth-gain", func(p *engine.Params) *float64 { return &p.FifthGain }},
	{"pad-density", func(p *engine.Params) *float64 { return &p.PadDensity }},
	{"lead-density", func(p *engine.Params) *float64 { return &p.LeadDensity }},
	{"air-gain", func(p *engine.Params) *float64 { return &p.AirGain }},
	{"pulse-gain", func(p *engine.Params) *float64 { return &p.PulseGain }},
	{"grit", func(p *engine.Params) *float64 { return &p.Grit }},
	{"open", func(p *engine.Params) *float64 { return &p.Open }},
	{"room-size", func(p *engine.Params) *float64 { return &p.Room.Size }},
	{"room-damp", func(p *engine.Params) *float64 { return &p.Room.Damp }},
	{"drum-gain", func(p *engine.Params) *float64 { return &p.DrumGain }},
	{"drum-busy", func(p *engine.Params) *float64 { return &p.DrumBusy }},
	{"swing", func(p *engine.Params) *float64 { return &p.Swing }},
	{"lead-db", func(p *engine.Params) *float64 { return &p.LeadDB }},
	{"pad-db", func(p *engine.Params) *float64 { return &p.PadDB }},
	{"bass-db", func(p *engine.Params) *float64 { return &p.BassDB }},
	{"feel", func(p *engine.Params) *float64 { return &p.Feel }},
	{"level", func(p *engine.Params) *float64 { return &p.Level }},
	{"tension", func(p *engine.Params) *float64 { return &p.Tension }},
	{"mood-lead-db", func(p *engine.Params) *float64 { return &p.MoodLeadDB }},
	{"mood-pad-db", func(p *engine.Params) *float64 { return &p.MoodPadDB }},
}

var settingIntegers = []struct {
	key string
	dst func(*engine.Params) *int
}{
	{"root", func(p *engine.Params) *int { return &p.Root }},
	{"fifth-offset", func(p *engine.Params) *int { return &p.FifthOffset }},
	{"lead-lift", func(p *engine.Params) *int { return &p.LeadLift }},
}

// Derived is p as a settings map, the one a derivation hands to Settings:
// every level and chance a mood sets, so one mood's map clears the last
// mood's. palette is the bank to name, "" for none, which leaves the host's
// patches alone; phrasing and memory are the mood's temperament as its entry
// wrote them, nil for a mood with none, which clears the last mood's.
func Derived(p engine.Params, palette string, phrasing, memory any) Pairs {
	scale := make([]any, len(p.Scale))
	for i, d := range p.Scale {
		scale[i] = int64(d)
	}
	// a name as a settings map refers to it, :lead/reed; "" is :none
	or := func(ns, s string) any {
		if s == "" {
			return Keyword("none")
		}
		return Keyword(ns + "/" + s)
	}
	var pal any
	if palette != "" {
		pal = Keyword("palette/" + palette)
	}
	return Pairs{
		// a seed is 64 bits, and written as lg holds one, signed
		{"seed", int64(p.Seed)},
		{"bpm", p.BPM},
		{"root", int64(p.Root)},
		{"scale", scale},
		{"drone-gain", p.DroneGain},
		{"fifth-gain", p.FifthGain},
		{"pad-density", p.PadDensity},
		{"lead-density", p.LeadDensity},
		{"air-gain", p.AirGain},
		{"pulse-gain", p.PulseGain},
		{"grit", p.Grit},
		{"open", p.Open},
		{"room-size", p.Room.Size},
		{"room-damp", p.Room.Damp},
		{"fifth-offset", int64(p.FifthOffset)},
		{"lead-lift", int64(p.LeadLift)},
		{"lead", or("lead", p.LeadName)},
		{"groove", or("groove", p.Groove)},
		{"drum-gain", p.DrumGain},
		{"drum-busy", p.DrumBusy},
		{"swing", p.Swing},
		// always present, so a mood with no trims clears the last mood's
		{"mood-lead-db", p.MoodLeadDB},
		{"mood-pad-db", p.MoodPadDB},
		// where the game stands, for an arrangement's knobs; the mood's
		// lines have read them already
		{"level", p.Level},
		{"tension", p.Tension},
		// a mood's layers, or :none, which clears the last mood's
		{"mood-arrangement", or("arrangement", p.MoodArrangement)},
		{"mood-phrasing", phrasing},
		{"mood-memory", memory},
		{"palette", pal},
	}
}

// DeriveSpec derives a mood's settings for a seed, a level and a tension:
// the map Settings takes. mood is a mood's entry, as the moods table has
// one, or the name of a built-in mood, whose map then carries :mood, which
// is how Settings picks a built-in mood's patches.
func DeriveSpec(mood any, seed uint64, level int, tension float64) (Pairs, error) {
	if n, ok := name(mood); ok {
		s, ok := engine.MoodByName(n)
		if !ok {
			return nil, fmt.Errorf("no mood %s", n)
		}
		p, err := s.Derive(seed, level, tension)
		if err != nil {
			return nil, err
		}
		entry, _ := asMap(MoodValue(s))
		return append(Derived(p, "", entry["phrasing"], entry["memory"]), Pair{"mood", Keyword("mood/" + n)}), nil
	}
	s, err := Mood(mood)
	if err != nil {
		return nil, err
	}
	palette := s.Palette
	if s.Palette == "" {
		s.Palette = "dungeon" // only Params.Palette reads it, and the map does not carry that
	}
	p, err := s.Derive(seed, level, tension)
	if err != nil {
		return nil, err
	}
	// the entry's own, so Settings reads what Mood checked
	entry, _ := asMap(mood)
	return Derived(p, palette, entry["phrasing"], entry["memory"]), nil
}

// When is when a settings change lands: at a boundary, or over a number of
// seconds from now.
type When struct {
	At   engine.At
	Over float64
}

// Send hands p to the synth as w says, and answers where it will land.
func (w When) Send(s *engine.Synth, p engine.Params) engine.Landing {
	if w.Over > 0 {
		return s.GlideParameters(p, w.Over)
	}
	return s.SetParameters(p, w.At)
}

// maxGlideSeconds is the longest glide the engine runs (engine.glideFrames).
const maxGlideSeconds = 60

// SettingsWhen reads when a settings change lands: :pattern, which nil is
// too, :now, or {:over seconds} for a glide.
func SettingsWhen(v any) (When, error) {
	if v == nil {
		return When{At: engine.AtNextPattern}, nil
	}
	switch s, _ := name(v); s {
	case "pattern":
		return When{At: engine.AtNextPattern}, nil
	case "now":
		return When{At: engine.AtOnce}, nil
	}
	if m, ok := asMap(v); ok && len(m) == 1 && m["over"] != nil {
		secs, ok := number(m["over"])
		if !ok {
			return When{}, fmt.Errorf(":over must be a number of seconds, got %s", show(m["over"]))
		}
		if !(secs >= 0 && secs <= maxGlideSeconds) { // also catches NaN
			return When{}, fmt.Errorf(":over must be 0 to %d seconds, got %v", maxGlideSeconds, secs)
		}
		return When{At: engine.AtOnce, Over: secs}, nil
	}
	return When{}, fmt.Errorf("when must be :pattern, :now or {:over seconds}, got %s", show(v))
}

// LandingValue is where a change will land, as a host is answered.
func LandingValue(l engine.Landing) Pairs {
	at := "pattern"
	if l.At == engine.AtOnce {
		at = "now"
	}
	return Pairs{
		{"pattern", int64(l.Pattern)},
		{"row", int64(l.Row)},
		{"at", Keyword(at)},
		{"bounded?", l.Bounded},
	}
}

// Seed reads a seed. One is 64 bits: lg holds it signed, and it is kept as
// its bits. JavaScript's numbers lose one past 2^53, so a host there writes
// it as a decimal string.
func Seed(v any) (uint64, bool) {
	switch n := v.(type) {
	case string:
		if i, err := strconv.ParseInt(n, 10, 64); err == nil {
			return uint64(i), true
		}
		u, err := strconv.ParseUint(n, 10, 64)
		return u, err == nil
	case float64:
		// past 2^53 a float has already lost the seed it was written as:
		// refused, so the host writes it as a string and plays the seed it meant
		if n <= -1<<53 || n >= 1<<53 {
			return 0, false
		}
	}
	n, ok := integer(v)
	return uint64(n), ok
}

// bassName reads a :bass, a lead instrument for a theme's bass lane: ""
// when absent. An unknown name is an error, as an unknown :palette is, rather
// than the string bass playing on unnoticed.
func bassName(m map[string]any) (string, error) {
	if m["bass"] == nil {
		return "", nil
	}
	if _, ok := name(m["bass"]); !ok {
		// a patch map here is a palette's :bass, which register-palette takes
		return "", fmt.Errorf(":bass names a lead instrument, as :lead/reed, got %s", show(m["bass"]))
	}
	s, err := ref(m["bass"], "lead")
	if err != nil {
		return "", fmt.Errorf(":bass: %w", err)
	}
	if !slices.Contains(engine.LeadNames(), s) {
		return "", fmt.Errorf(":bass :lead/%s is not a lead instrument (%v)", s, engine.LeadNames())
	}
	return s, nil
}

// number reads a number, whole or not, so a derivation may write :bpm 60.
func number(v any) (float64, bool) {
	switch n := v.(type) {
	case float64:
		return n, true
	case int64:
		return float64(n), true
	case int:
		return float64(n), true
	}
	return 0, false
}

// integers reads a vector of whole numbers.
func integers(vec []any) ([]int, bool) {
	out := make([]int, 0, len(vec))
	for _, e := range vec {
		n, ok := integer(e)
		if !ok {
			return nil, false
		}
		out = append(out, n)
	}
	return out, true
}

// refOrNone reads m[k] as a name in namespace ns, or :none, which is "":
// set reports whether k was given at all. :none is bare in every namespace,
// since it names nothing.
func refOrNone(m map[string]any, k, ns string) (n string, set bool, err error) {
	v := m[k]
	if v == nil {
		return "", false, nil
	}
	if s, ok := name(v); ok && s == "none" {
		return "", true, nil
	}
	if _, ok := name(v); !ok {
		return "", false, fmt.Errorf(":%s wants a name or :none, got %s", k, show(v))
	}
	n, err = ref(v, ns)
	if err != nil {
		return "", false, fmt.Errorf(":%s: %w", k, err)
	}
	return n, true, nil
}

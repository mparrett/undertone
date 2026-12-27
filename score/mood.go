package score

import (
	"fmt"
	"math"

	"github.com/mparrett/undertone/engine"
)

// Mood reads a mood's entry, as the moods table has one. It is strict,
// unlike Settings: an entry is authored data, so a misspelt key is a bug to
// report, not a field to leave at zero.
func Mood(v any) (engine.MoodSpec, error) {
	var s engine.MoodSpec
	m, ok := asMap(v)
	if !ok {
		return s, fmt.Errorf("wants a mood map, got %s", show(v))
	}
	// first, or an old entry would fail on the missing :lead-density instead
	if err := retiredKey(m, "bell", "bell-lift"); err != nil {
		return s, err
	}
	known := map[string]bool{"palette": true, "leads": true, "grooves": true, "scales": true, "room": true,
		"phrasing": true, "memory": true, "layers": true, "knobs": true}
	// the lines that set a knob are written as that knob's curve since
	// 2026-12-17; the old key says where its line went
	for _, k := range []struct{ old, knob string }{{"drone", "drone-gain"}, {"fifth", "fifth-gain"},
		{"pad", "pad-density"}, {"lead-density", "lead-density"}, {"air", "air-gain"}} {
		if m[k.old] != nil {
			return s, fmt.Errorf(":%s is now a knob's curve: :knobs {:knob/%s {:base … :level …}}", k.old, k.knob)
		}
	}
	own, err := moodKnobs(&s, m["knobs"])
	if err != nil {
		return s, fmt.Errorf(":knobs: %w", err)
	}
	for _, f := range []struct {
		k   string
		dst *int
	}{{"root-base", &s.RootBase}, {"root-step", &s.RootStep}, {"calm", &s.Calm}, {"lead-lift", &s.LeadLift}} {
		known[f.k] = true
		n, ok := integer(m[f.k])
		if !ok {
			return s, fmt.Errorf(":%s must be an integer", f.k)
		}
		*f.dst = n
	}
	for _, f := range []struct {
		k        string
		dst      *engine.Line
		required bool
	}{{"bpm", &s.BPM, true}, {"drums", &s.Drums, false}, {"busy", &s.Busy, false}, {"open", &s.Open, false}} {
		known[f.k] = true
		// An absent line is the zero line, unclamped, as MoodByName exports it.
		*f.dst = engine.Line{Lo: math.Inf(-1), Hi: math.Inf(1)}
		if m[f.k] == nil && !f.required {
			continue
		}
		if err := moodLine(f.dst, m[f.k], false); err != nil {
			return s, fmt.Errorf(":%s: %w", f.k, err)
		}
	}
	for _, f := range []struct {
		k   string
		dst *float64
	}{{"swing", &s.Swing}, {"tense-drums", &s.TenseDrums}, {"lead-db", &s.LeadDB}, {"pad-db", &s.PadDB}} {
		known[f.k] = true
		if !optional(m, f.k, f.dst) {
			return s, fmt.Errorf(":%s must be a number", f.k)
		}
	}
	// An absent room, or an absent field in one, is the default: Room is
	// offsets from the room every mood had before.
	if m["room"] != nil {
		r, ok := asMap(m["room"])
		if !ok {
			return s, fmt.Errorf(":room must be a map, {:size s :damp d}")
		}
		for k, dst := range map[string]*float64{"size": &s.Room.Size, "damp": &s.Room.Damp} {
			if !optional(r, k, dst) {
				return s, fmt.Errorf(":room's :%s must be a number", k)
			}
		}
		if err := onlyKeys(r, "size", "damp"); err != nil {
			return s, fmt.Errorf(":room: %w", err)
		}
	}

	if s.Phrasing, err = Phrasing(m["phrasing"]); err != nil {
		return s, err
	}
	if s.Memory, err = Memory(m["memory"]); err != nil {
		return s, err
	}
	if m["layers"] != nil {
		l, err := MoodLayers(m["layers"])
		if err != nil {
			return s, fmt.Errorf(":layers: %w", err)
		}
		l.Knobs = own
		s.Layers = &l
	} else if len(own) > 0 {
		for n := range own {
			return s, fmt.Errorf(":knobs: :knob/%s is a knob of the mood's own, which only its :layers read, and it has none", n)
		}
	}
	if m["palette"] != nil {
		if s.Palette, err = ref(m["palette"], "palette"); err != nil {
			return s, fmt.Errorf(":palette: %w", err)
		}
	}
	if s.Leads, err = refs(m, "leads", "lead"); err != nil {
		return s, err
	}
	if m["grooves"] != nil {
		if s.Grooves, err = refs(m, "grooves", "groove"); err != nil {
			return s, err
		}
	}
	scales, ok := m["scales"].([]any)
	if !ok {
		return s, fmt.Errorf(":scales must be a vector of scales")
	}
	for _, e := range scales {
		vec, isVec := e.([]any)
		sc, ok := integers(vec)
		if !isVec || !ok {
			return s, fmt.Errorf(":scales must be a vector of vectors of integers")
		}
		s.Scales = append(s.Scales, sc)
	}
	for k := range m {
		if !known[k] {
			return s, fmt.Errorf("unknown key :%s", k)
		}
	}
	return s, nil
}

// MoodValue is a mood's entry as Mood reads it. The engine writes an entry
// as text, for the moods table, and this is that text read back.
func MoodValue(s engine.MoodSpec) any {
	v, err := Read("{" + s.EDN() + "}")
	if err != nil {
		panic("score: the engine's own mood entry does not read: " + err.Error())
	}
	table, _ := asMap(v)
	return table[s.Name]
}

// Phrasing reads a mood's :phrasing; nil is none. Strict like the rest of
// an entry: an unknown key, layer or section is an error.
func Phrasing(v any) (*engine.Phrasing, error) {
	if v == nil {
		return nil, nil
	}
	m, ok := asMap(v)
	if !ok {
		return nil, fmt.Errorf(":phrasing must be a map")
	}
	var t engine.Phrasing
	lo, ok1 := integer(m["phrase-min"])
	hi, ok2 := integer(m["phrase-max"])
	if !ok1 || !ok2 {
		return nil, fmt.Errorf(":phrasing's :phrase-min and :phrase-max must be integers")
	}
	t.PhraseMin, t.PhraseMax = lo, hi
	if !optional(m, "break-chance", &t.BreakChance) {
		return nil, fmt.Errorf(":phrasing's :break-chance must be a number")
	}
	if v, set := m["build"]; set {
		on, ok := v.(bool)
		if !ok {
			return nil, fmt.Errorf(":phrasing's :build must be true or false")
		}
		t.Build = on
	}
	if m["drop"] != nil {
		vec, ok := m["drop"].([]any)
		if !ok {
			return nil, fmt.Errorf(":phrasing's :drop must be a vector of layer names")
		}
		for _, e := range vec {
			// the layers it may take out are slots, :slot/pad
			n, err := ref(e, "slot")
			if err != nil {
				return nil, fmt.Errorf(":phrasing's :drop: %w", err)
			}
			l, err := engine.LayersNamed(n)
			if err != nil || n == "" {
				return nil, fmt.Errorf(":phrasing's :drop: unknown layer %s (:slot/drone :slot/fifth :slot/pad :slot/lead :slot/air :slot/pulse :slot/drums)", show(e))
			}
			t.Drop = append(t.Drop, l)
		}
	}
	if m["shade"] != nil {
		sm, ok := asMap(m["shade"])
		if !ok {
			return nil, fmt.Errorf(":phrasing's :shade must be a map of sections")
		}
		sections := engine.SectionNames()
		for i, section := range sections {
			if err := shade(sm[section], &t.Shade[i]); err != nil {
				return nil, fmt.Errorf(":phrasing's :shade :%s: %w", section, err)
			}
		}
		if err := onlyKeys(sm, sections...); err != nil {
			return nil, fmt.Errorf(":phrasing's :shade: %w", err)
		}
	}
	if err := onlyKeys(m, "phrase-min", "phrase-max", "break-chance", "build", "drop", "shade"); err != nil {
		return nil, fmt.Errorf(":phrasing: %w", err)
	}
	return &t, nil
}

// shade reads one section's colour; an absent field is no change.
func shade(v any, sh *engine.Shade) error {
	if v == nil {
		return nil
	}
	m, ok := asMap(v)
	if !ok {
		return fmt.Errorf("must be a map")
	}
	known := []string{"lift", "pad", "fill"}
	for _, f := range []struct {
		k   string
		dst *float64
	}{{"open", &sh.Open}, {"grit", &sh.Grit}, {"dark", &sh.Dark}, {"wash", &sh.Wash}, {"room", &sh.Room}, {"echo", &sh.Echo}, {"busy", &sh.Busy}} {
		known = append(known, f.k)
		if !optional(m, f.k, f.dst) {
			return fmt.Errorf(":%s must be a number", f.k)
		}
	}
	for _, f := range []struct {
		k   string
		dst *int
	}{{"lift", &sh.Lift}, {"pad", &sh.Pad}} {
		if m[f.k] != nil {
			n, ok := integer(m[f.k])
			if !ok {
				return fmt.Errorf(":%s must be an integer", f.k)
			}
			*f.dst = n
		}
	}
	switch fill := m["fill"].(type) {
	case nil:
	case bool:
		sh.Fill = fill
	default:
		return fmt.Errorf(":fill must be true or false")
	}
	return onlyKeys(m, known...)
}

// Memory reads a mood's :memory; nil is none. An absent knob takes
// engine.NewMemory's default for the restlessness given.
func Memory(v any) (*engine.Memory, error) {
	if v == nil {
		return nil, nil
	}
	m, ok := asMap(v)
	if !ok {
		return nil, fmt.Errorf(":memory must be a map")
	}
	var r float64
	if !optional(m, "restlessness", &r) {
		return nil, fmt.Errorf(":memory's :restlessness must be a number")
	}
	mem := engine.NewMemory(r)
	for _, f := range []struct {
		k   string
		dst *float64
	}{{"leap", &mem.Leap}, {"return-drift", &mem.ReturnDrift}, {"cycle-churn", &mem.CycleChurn}} {
		if !optional(m, f.k, f.dst) {
			return nil, fmt.Errorf(":memory's :%s must be a number", f.k)
		}
	}
	if err := onlyKeys(m, "restlessness", "leap", "return-drift", "cycle-churn"); err != nil {
		return nil, fmt.Errorf(":memory: %w", err)
	}
	return &mem, nil
}

// optional reads a number that may be absent, which leaves dst as it was.
// It is false for a value that is there and no number.
func optional(m map[string]any, k string, dst *float64) bool {
	if m[k] == nil {
		return true
	}
	n, ok := number(m[k])
	if ok {
		*dst = n
	}
	return ok
}

// names reads a vector of names. An empty one reads as nil, as MoodByName
// exports a mood without leads.
// refs reads m[k] as a vector of names in namespace ns, as ref reads one.
func refs(m map[string]any, k, ns string) ([]string, error) {
	vec, ok := m[k].([]any)
	if !ok {
		return nil, fmt.Errorf(":%s must be a vector of names, [:%s/…]", k, ns)
	}
	if len(vec) == 0 {
		return nil, nil
	}
	out := make([]string, len(vec))
	for i, e := range vec {
		var err error
		if out[i], err = ref(e, ns); err != nil {
			return nil, fmt.Errorf(":%s: %w", k, err)
		}
	}
	return out, nil
}

// onlyKeys reports a key of m that is none of known.
func onlyKeys(m map[string]any, known ...string) error {
	for k := range m {
		found := false
		for _, n := range known {
			found = found || n == k
		}
		if !found {
			return fmt.Errorf("unknown key :%s", k)
		}
	}
	return nil
}

// retired maps keys the lead rename retired to what replaced them. Each is
// an error rather than an alias: they had no users outside the repo to keep
// working, and a silent no-op in a partial map is the worse failure.
var retired = map[string]string{
	"bell-density": "it is :lead-density",
	"bell-lift":    "it is :lead-lift",
	"bell":         "the line is :knob/lead-density, in :knobs",
}

// retiredKey reports the first of keys that m still uses.
func retiredKey(m map[string]any, keys ...string) error {
	for _, k := range keys {
		if m[k] != nil {
			return fmt.Errorf(":%s was renamed: %s", k, retired[k])
		}
	}
	return nil
}

// moodLines are the knobs a mood sets from a line, in the order the
// :knobs map lists them; the first five every mood has.
var moodLines = []struct {
	knob string
	dst  func(*engine.MoodSpec) *engine.Line
}{
	{"drone-gain", func(s *engine.MoodSpec) *engine.Line { return &s.Drone }},
	{"fifth-gain", func(s *engine.MoodSpec) *engine.Line { return &s.Fifth }},
	{"pad-density", func(s *engine.MoodSpec) *engine.Line { return &s.Pad }},
	{"lead-density", func(s *engine.MoodSpec) *engine.Line { return &s.LeadDensity }},
	{"air-gain", func(s *engine.MoodSpec) *engine.Line { return &s.Air }},
	{"pulse-gain", func(s *engine.MoodSpec) *engine.Line { return &s.Pulse }},
}

// moodKnobs reads a mood's :knobs into s's knob lines, and returns the
// knobs of the mood's own, which its :layers read.
func moodKnobs(s *engine.MoodSpec, v any) (map[string]engine.KnobSpec, error) {
	m, ok := asMap(v)
	if !ok {
		return nil, fmt.Errorf("want a map of knob curves, {:knob/drone-gain {:base b :level l} …}, got %s", show(v))
	}
	byName := map[string]any{}
	for k, kv := range m {
		n, err := refKey(k, "knob")
		if err != nil {
			return nil, err
		}
		if _, dup := byName[n]; dup {
			return nil, fmt.Errorf(":knob/%s is written twice", n)
		}
		byName[n] = kv
	}
	for i, ml := range moodLines {
		l := ml.dst(s)
		*l = engine.Line{Lo: math.Inf(-1), Hi: math.Inf(1)}
		kv, has := byName[ml.knob]
		if !has {
			if i < 5 {
				return nil, fmt.Errorf("a mood needs :knob/%s", ml.knob)
			}
			continue
		}
		delete(byName, ml.knob)
		if err := moodLine(l, kv, true); err != nil {
			return nil, fmt.Errorf(":knob/%s: %w", ml.knob, err)
		}
	}
	own := map[string]engine.KnobSpec{}
	for n, kv := range byName {
		ks, err := knobCurve(n, kv)
		if err != nil {
			return nil, err
		}
		own[n] = ks
	}
	return own, nil
}

// moodLine reads {:base b :level l :lo lo :hi hi} into l, and a :tension
// term where tensed allows one: a knob's line takes one, a mood's own
// settings (bpm, drums, busy, open) do not.
func moodLine(l *engine.Line, v any, tensed bool) error {
	m, ok := asMap(v)
	if !ok {
		return fmt.Errorf("must be a line, {:base b :level l}")
	}
	if m["step"] != nil {
		return fmt.Errorf(":step is now :level, as a knob's curve has it")
	}
	base, ok1 := number(m["base"])
	level, ok2 := number(m["level"])
	if !ok1 || !ok2 {
		return fmt.Errorf("needs a :base and a :level")
	}
	l.Base, l.Step = base, level
	for k, dst := range map[string]*float64{"lo": &l.Lo, "hi": &l.Hi} {
		if x, has := m[k]; has {
			n, ok := number(x)
			if !ok {
				return fmt.Errorf(":%s must be a number", k)
			}
			*dst = n
		}
	}
	keys := []string{"base", "level", "lo", "hi"}
	if tensed {
		keys = append(keys, "tension")
		if x, has := m["tension"]; has {
			t, ok := number(x)
			if !ok {
				return fmt.Errorf(":tension must be a number")
			}
			l.Tension = &t
			// a curve of its own is clamped as an arrangement's knob is,
			// to 0..1 where it does not say; the engine's rule, which it
			// replaces, kept the knob in range
			if _, has := m["lo"]; !has {
				l.Lo = 0
			}
			if _, has := m["hi"]; !has {
				l.Hi = 1
			}
		}
	}
	return onlyKeys(m, keys...)
}

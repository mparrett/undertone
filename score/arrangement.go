package score

import (
	"fmt"

	"github.com/mparrett/undertone/engine"
)

// Arrangement reads an arrangement's spec, in the shape
// engine.ArrangementSpec.EDN writes; engine.RegisterArrangement judges it.
// Experimental, as arrangements are:
//
//	{:name :tidepool
//	 :knobs {:knob/swell {:base 0.3 :tension 0.5}}
//	 :slot/drone {:steps [{:row 0 :pitch {:root -12} :gate 7 :gain 0.7}
//	                      {:row 8 :pitch {:root -12} :gate 7 :gain 0.6}]}
//	 :slot/pad   {:steps [{:row 0 :pitch {:strike 3} :gate 16 :chance :knob/pad-density}]}
//	 :slot/air   {:level :knob/swell
//	              :steps [{:row 4 :pitch {:degree [0 2 4] :octave 1} :gate 2 :gain 0.6}]}
//	 :slot/pulse {:steps [{:row 0 :pitch {:chord -24} :gate 1}
//	                      {:row 13 :pitch {:chord -12} :gate 1 :gain 0.5
//	                       :chance :knob/accent-chance :when {:knob/pulse-gain 0.7}}]}}
//
// Names are namespaced (names.go): a slot is :slot/drone, a knob
// :knob/pad-density, a slot's sound :sound/drone (a layer's :sound). A slot
// it leaves out plays the built-in layer. A step's :gain is 1 unless given;
// a pad strike takes none. A knob is {:base b :level l :tension t :lo lo
// :hi hi}: its terms are 0 and its clamp 0..1 unless given, and a layer
// names it as it names one of the engine's (:level :knob/swell).
func Arrangement(v any) (engine.ArrangementSpec, error) {
	var s engine.ArrangementSpec
	m, ok := asMap(v)
	if !ok {
		return s, fmt.Errorf("want a map, got %s", show(v))
	}
	if s.Name, ok = name(m["name"]); !ok {
		return s, fmt.Errorf("want :name as a keyword or string")
	}
	return arrangementBody(s, m, "name")
}

// MoodLayers reads a mood entry's :layers: an arrangement's map without a
// name, since the mood's layers are the mood's.
func MoodLayers(v any) (engine.ArrangementSpec, error) {
	m, ok := asMap(v)
	if !ok {
		return engine.ArrangementSpec{}, fmt.Errorf("want a map, got %s", show(v))
	}
	if m["name"] != nil {
		return engine.ArrangementSpec{}, fmt.Errorf("a mood's layers take no :name: they are the mood's")
	}
	if m["knobs"] != nil {
		return engine.ArrangementSpec{}, fmt.Errorf("a mood's own knobs go in the mood's :knobs, beside drone-gain and the rest")
	}
	return arrangementBody(engine.ArrangementSpec{}, m, "")
}

// arrangementBody reads the rest of an arrangement's map into s; named is
// the key holding its name, "" for none.
func arrangementBody(s engine.ArrangementSpec, in map[string]any, named string) (engine.ArrangementSpec, error) {
	// the slots' keys are names, :slot/drone; the rest are the map's own
	m := make(map[string]any, len(in))
	for k, v := range in {
		if k == named || k == "knobs" {
			m[k] = v
			continue
		}
		sl, err := refKey(k, "slot")
		if err != nil {
			return s, fmt.Errorf("unknown key :%s (want :name :knobs :slot/drone :slot/fifth :slot/pad :slot/air :slot/pulse)", k)
		}
		switch sl {
		case "drone", "fifth", "pad", "air", "pulse":
		case "lead":
			return s, fmt.Errorf("an arrangement can't replace :slot/lead: its line is a walk no step can stand in for yet")
		default:
			return s, fmt.Errorf("unknown key :%s (want :name :knobs :slot/drone :slot/fifth :slot/pad :slot/air :slot/pulse)", k)
		}
		if _, dup := m[sl]; dup {
			return s, fmt.Errorf(":slot/%s is written twice", sl)
		}
		m[sl] = v
	}
	if m["knobs"] != nil {
		ks, err := arrangementKnobs(m["knobs"])
		if err != nil {
			return s, fmt.Errorf(":knobs: %w", err)
		}
		s.Knobs = ks
	}
	for _, sl := range []struct {
		key string
		l   **engine.LayerSpec
	}{{"drone", &s.Drone}, {"fifth", &s.Fifth}, {"pad", &s.Pad}, {"air", &s.Air}, {"pulse", &s.Pulse}} {
		if m[sl.key] == nil {
			continue
		}
		ls, err := arrangementLayer(m[sl.key])
		if err != nil {
			return s, fmt.Errorf(":slot/%s: %w", sl.key, err)
		}
		*sl.l = &ls
	}
	return s, nil
}

func arrangementKnobs(v any) (map[string]engine.KnobSpec, error) {
	m, ok := asMap(v)
	if !ok {
		return nil, fmt.Errorf("want a map of knobs by name, got %s", show(v))
	}
	out := make(map[string]engine.KnobSpec, len(m))
	for k, kv := range m {
		n, err := refKey(k, "knob")
		if err != nil {
			return nil, err
		}
		if _, dup := out[n]; dup {
			return nil, fmt.Errorf(":knob/%s is written twice", n)
		}
		ks, err := knobCurve(n, kv)
		if err != nil {
			return nil, err
		}
		out[n] = ks
	}
	return out, nil
}

// knobCurve reads the curve of the knob named n: {:base b :level l :tension t},
// clamped to :lo..:hi, 0..1 unless written.
func knobCurve(n string, kv any) (engine.KnobSpec, error) {
	km, ok := asMap(kv)
	if !ok {
		return engine.KnobSpec{}, fmt.Errorf(":%s: want {:base b :level l :tension t}, got %s", n, show(kv))
	}
	ks := engine.KnobSpec{Hi: 1}
	for k, x := range km {
		f, ok := number(x)
		if !ok {
			return ks, fmt.Errorf(":%s: :%s wants a number, got %s", n, k, show(x))
		}
		switch k {
		case "base":
			ks.Base = f
		case "level":
			ks.Level = f
		case "tension":
			ks.Tension = f
		case "lo":
			ks.Lo = f
		case "hi":
			ks.Hi = f
		default:
			return ks, fmt.Errorf(":%s: unknown key :%s (want :base :level :tension :lo :hi)", n, k)
		}
	}
	return ks, nil
}

func arrangementLayer(v any) (engine.LayerSpec, error) {
	var ls engine.LayerSpec
	m, ok := asMap(v)
	if !ok {
		return ls, fmt.Errorf("want a map with :steps, got %s", show(v))
	}
	for k, x := range m {
		switch k {
		case "level":
			var err error
			if ls.Level, err = ref(x, "knob"); err != nil {
				return ls, fmt.Errorf(":level: %w", err)
			}
		case "patch":
			return ls, fmt.Errorf(":patch is now :sound, :sound/drone")
		case "sound":
			var err error
			if ls.Patch, err = ref(x, "sound"); err != nil {
				return ls, fmt.Errorf(":sound: %w", err)
			}
		case "every":
			if ls.Every, ok = integer(x); !ok {
				return ls, fmt.Errorf(":every wants a whole number, got %s", show(x))
			}
		case "steps":
			steps, ok := x.([]any)
			if !ok {
				return ls, fmt.Errorf(":steps wants a vector of step maps, got %s", show(x))
			}
			for i, sv := range steps {
				st, err := arrangementStep(sv)
				if err != nil {
					return ls, fmt.Errorf("step %d: %w", i, err)
				}
				ls.Steps = append(ls.Steps, st)
			}
		default:
			return ls, fmt.Errorf("unknown key :%s (want :steps :level :sound :every)", k)
		}
	}
	return ls, nil
}

func arrangementStep(v any) (engine.StepSpec, error) {
	var st engine.StepSpec
	m, ok := asMap(v)
	if !ok {
		return st, fmt.Errorf("want a map, got %s", show(v))
	}
	gain := false
	for k, x := range m {
		switch k {
		case "row", "gate":
			n, ok := integer(x)
			if !ok {
				return st, fmt.Errorf(":%s wants a whole number, got %s", k, show(x))
			}
			if k == "row" {
				st.Row = n
			} else {
				st.Gate = n
			}
		case "gain":
			if st.Gain, ok = number(x); !ok {
				return st, fmt.Errorf(":gain wants a number, got %s", show(x))
			}
			gain = true
		case "chance":
			st.Drawn = true
			if _, isName := name(x); isName {
				var err error
				if st.ChanceKnob, err = ref(x, "knob"); err != nil {
					return st, fmt.Errorf(":chance: %w", err)
				}
			} else if st.Chance, ok = number(x); !ok {
				return st, fmt.Errorf(":chance wants a number or a knob, :knob/pad-density, got %s", show(x))
			}
		case "when":
			w, ok := asMap(x)
			if !ok || len(w) != 1 {
				return st, fmt.Errorf(":when wants one knob and its threshold, {:knob/pulse-gain 0.5}, got %s", show(x))
			}
			for kn, th := range w {
				var err error
				if st.When, err = refKey(kn, "knob"); err != nil {
					return st, fmt.Errorf(":when: %w", err)
				}
				if st.Above, ok = number(th); !ok {
					return st, fmt.Errorf(":when's threshold wants a number, got %s", show(th))
				}
			}
		case "pitch":
			p, err := arrangementPitch(x)
			if err != nil {
				return st, err
			}
			st.Pitch = p
		default:
			return st, fmt.Errorf("unknown key :%s (want :row :pitch :gate :gain :chance :when)", k)
		}
	}
	if m["pitch"] == nil {
		return st, fmt.Errorf("want a :pitch, {:chord 0}")
	}
	if !gain && st.Pitch.From != "strike" {
		st.Gain = 1
	}
	return st, nil
}

func arrangementPitch(v any) (engine.PitchSpec, error) {
	var p engine.PitchSpec
	m, ok := asMap(v)
	if !ok {
		return p, fmt.Errorf(":pitch wants a map, {:chord 0}, got %s", show(v))
	}
	from := ""
	for _, k := range []string{"chord", "root", "note", "degree", "strike"} {
		if m[k] != nil {
			if from != "" {
				return p, fmt.Errorf(":pitch wants one of :chord :root :note :degree :strike, got both :%s and :%s", from, k)
			}
			from = k
		}
	}
	if from == "" {
		return p, fmt.Errorf(":pitch wants one of :chord :root :note :degree :strike, got %s", show(v))
	}
	p.From = from
	x := m[from]
	n, isInt := integer(x)
	ds, isVec := x.([]any)
	switch {
	case from == "degree" && isVec:
		for _, dv := range ds {
			dg, ok := integer(dv)
			if !ok {
				return p, fmt.Errorf(":degree wants a whole number or a vector of them, got %s", show(dv))
			}
			p.Degrees = append(p.Degrees, dg)
		}
	case from == "degree" && isInt:
		p.Degrees = []int{n}
	case from == "chord" && !isInt:
		kn, err := ref(x, "knob")
		if err != nil {
			return p, fmt.Errorf(":chord wants semitones or an interval knob, :knob/fifth-offset: %w", err)
		}
		p.SemisKnob = kn
	case !isInt:
		return p, fmt.Errorf(":%s wants a whole number, got %s", from, show(x))
	case from == "note":
		p.Note = n
	case from == "strike":
		p.Tones = n
	default:
		p.Semis = n
	}
	for k, y := range m {
		switch k {
		case from:
		case "octave":
			if from != "degree" {
				return p, fmt.Errorf(":octave goes with :degree only; write semitones in :chord or :root")
			}
			o, ok := integer(y)
			if !ok {
				return p, fmt.Errorf(":octave wants a whole number, got %s", show(y))
			}
			p.Semis = 12 * o
		case "plus":
			if from != "chord" {
				return p, fmt.Errorf(":plus goes with :chord only")
			}
			kn, err := ref(y, "knob")
			if err != nil {
				return p, fmt.Errorf(":plus wants an interval knob, :knob/fifth-offset: %w", err)
			}
			p.SemisKnob = kn
		default:
			return p, fmt.Errorf("unknown key :%s in :pitch", k)
		}
	}
	return p, nil
}

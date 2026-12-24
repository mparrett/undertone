package score

import (
	"fmt"

	"github.com/mparrett/undertone/engine"
)

// Shot reads a shot's spec, the map undertone/register-shot takes;
// engine.RegisterShot judges the patch.
func Shot(v any) (engine.ShotSpec, error) {
	var s engine.ShotSpec
	m, ok := asMap(v)
	if !ok {
		return s, fmt.Errorf("want a map, got %s", show(v))
	}
	if s.Name, ok = name(m["name"]); !ok {
		return s, fmt.Errorf("want :name as a keyword or string")
	}
	if s.GateMS, ok = number(m["gate-ms"]); !ok {
		return s, fmt.Errorf("want :gate-ms as a number")
	}
	var err error
	s.Units, err = units(m["patch"])
	return s, err
}

// Lead reads a lead's spec, in the shape LeadSpec.EDN writes;
// engine.RegisterLead judges it. Its :patch is a units vector, or a patch's
// name (:patch/tess-felt), built-in or registered with
// undertone/register-patch.
func Lead(v any) (engine.LeadSpec, error) {
	var s engine.LeadSpec
	m, ok := asMap(v)
	if !ok {
		return s, fmt.Errorf("want a map, got %s", show(v))
	}
	if s.Name, ok = name(m["name"]); !ok {
		return s, fmt.Errorf("want :name as a keyword or string")
	}
	if s.Gate, ok = integer(m["gate"]); !ok {
		return s, fmt.Errorf("want :gate as an integer, in rows")
	}
	if _, ok := name(m["patch"]); ok {
		var err error
		if s.Patch, err = ref(m["patch"], "patch"); err != nil {
			return s, fmt.Errorf(":patch: %w", err)
		}
		return s, nil
	}
	var err error
	s.Units, err = units(m["patch"])
	return s, err
}

// Patch reads a patch to register on its own, {:name :tess-felt :patch
// [units]}, the shape PatchSpec.EDN writes; engine.RegisterPatch judges it.
func Patch(v any) (engine.PatchSpec, error) {
	var s engine.PatchSpec
	m, ok := asMap(v)
	if !ok {
		return s, fmt.Errorf("want a map, got %s", show(v))
	}
	if s.Name, ok = name(m["name"]); !ok {
		return s, fmt.Errorf("want :name as a keyword or string")
	}
	var err error
	s.Units, err = units(m["patch"])
	return s, err
}

// Palette reads a palette's spec, in the shape PaletteSpec.EDN writes;
// engine.RegisterPalette judges it. Each slot's sound is keyed by the slot,
// :sound/drone, and holds a patch: :patch/organ, units, or {:name :x :patch
// [units]}. An absent :kit is left zero, the default kit. The lead track
// takes no patch here: its sound is a lead.
//
//	{:name :musicbox-pal :base :palette/dungeon :sound/air :patch/kalimba}
func Palette(v any) (engine.PaletteSpec, error) {
	var s engine.PaletteSpec
	in, ok := asMap(v)
	if !ok {
		return s, fmt.Errorf("want a map, got %s", show(v))
	}
	// the slots' keys are names, :sound/drone; the rest are the map's own
	m := make(map[string]any, len(in))
	for k, x := range in {
		switch k {
		case "name", "base", "kit":
			m[k] = x
			continue
		}
		key := k
		if k == "bell" || k == "lead" {
			key = "sound/" + k // the retired bell, and the lead, get the message below
		}
		sl, err := refKey(key, "sound")
		if err != nil {
			return s, fmt.Errorf("unknown key :%s (want :name :base :kit :sound/drone :sound/fifth :sound/pad :sound/air :sound/pulse :sound/bass)", k)
		}
		switch sl {
		case "drone", "fifth", "pad", "air", "pulse", "bass":
		case "bell", "lead":
			// Refused, not ignored: a palette that brought its own bell would
			// otherwise register and play the bell lead instead, with no error.
			return s, fmt.Errorf("a palette has no :sound/lead: the lead track plays a lead, so register your sound with undertone/register-lead")
		default:
			return s, fmt.Errorf("unknown key :%s (want :name :base :kit :sound/drone :sound/fifth :sound/pad :sound/air :sound/pulse :sound/bass)", k)
		}
		if _, dup := m[sl]; dup {
			return s, fmt.Errorf(":sound/%s is written twice", sl)
		}
		m[sl] = x
	}
	if s.Name, ok = name(m["name"]); !ok {
		return s, fmt.Errorf("want :name as a keyword or string")
	}
	if m["base"] != nil {
		var err error
		if s.Base, err = ref(m["base"], "palette"); err != nil {
			return s, fmt.Errorf(":base wants a palette, :palette/aurora: %w", err)
		}
	}
	for _, t := range []struct {
		key string
		ps  *engine.PatchSpec
	}{
		{"drone", &s.Drone}, {"fifth", &s.Fifth}, {"pad", &s.Pad},
		{"air", &s.Air}, {"pulse", &s.Pulse}, {"bass", &s.Bass},
	} {
		if m[t.key] == nil {
			continue // RegisterPalette says which a palette can't leave out
		}
		ps, err := patch(m[t.key])
		if err != nil {
			return s, fmt.Errorf(":sound/%s: %w", t.key, err)
		}
		*t.ps = ps
	}
	if m["kit"] == nil {
		return s, nil
	}
	lanes, ok := m["kit"].([]any)
	if !ok || len(lanes) != len(s.Kit) {
		return s, fmt.Errorf(":kit: want a vector of %d lanes, kick, clap and shaker", len(s.Kit))
	}
	for i, lv := range lanes {
		if n, _ := name(lv); n == "default" {
			s.Kit[i].Default = true
			continue
		}
		lm, ok := asMap(lv)
		if !ok {
			return s, fmt.Errorf(":kit lane %d: want :default or {:note n :patch :patch/slam}", i)
		}
		if s.Kit[i].Note, ok = integer(lm["note"]); !ok {
			return s, fmt.Errorf(":kit lane %d: want :note as an integer", i)
		}
		ps, err := patch(lm["patch"])
		if err != nil {
			return s, fmt.Errorf(":kit lane %d: %w", i, err)
		}
		s.Kit[i].PatchSpec = ps
	}
	return s, nil
}

// patch reads a palette's patch: a built-in or registered one by its name
// (:patch/pad), a vector of units, or a map {:name :x :patch [units]}
// naming them.
func patch(v any) (engine.PatchSpec, error) {
	if _, ok := name(v); ok {
		n, err := ref(v, "patch")
		return engine.PatchSpec{Name: n}, err
	}
	if m, ok := asMap(v); ok {
		n, ok := name(m["name"])
		if !ok {
			return engine.PatchSpec{}, fmt.Errorf("want :name as a keyword or string")
		}
		us, err := units(m["patch"])
		return engine.PatchSpec{Name: n, Units: us}, err
	}
	us, err := units(v)
	return engine.PatchSpec{Units: us}, err
}

// units reads a patch, [[:env ...] [:osc ...] ...].
func units(v any) ([]engine.UnitSpec, error) {
	vec, ok := v.([]any)
	if !ok {
		return nil, fmt.Errorf("want :patch as a vector of units")
	}
	var out []engine.UnitSpec
	for i, uv := range vec {
		u, ok := uv.([]any)
		if !ok || len(u) == 0 {
			return nil, fmt.Errorf("unit %d: want a vector such as [:out 0.5 0.5]", i)
		}
		var us engine.UnitSpec
		us.Op, _ = name(u[0])
		for j, x := range u[1:] {
			if n, ok := number(x); ok {
				us.Args = append(us.Args, n)
				continue
			}
			shape, ok := name(x)
			if !ok {
				return nil, fmt.Errorf("unit %d: %s is not a number or a shape", i, show(x))
			}
			// an osc names its shape second: [:osc transpose :sine sweep decay]
			if us.Op != "osc" || j != 1 {
				return nil, fmt.Errorf("unit %d: %s at %d; only an osc names a shape, second", i, show(x), j+1)
			}
			us.Shape = shape
		}
		out = append(out, us)
	}
	return out, nil
}

// Trigger reads what undertone/trigger takes: one trigger map or a vector of
// them, each naming its shot :shot/hit. A map without :shot is passed over;
// a :shot that is not a shot's name is an error, with no shots. A seed that is there and cannot
// be read is an error, with the shots as they read without it: the shot
// would play, on another seed than the one written.
func Trigger(v any) ([]engine.Shot, error) {
	var err error
	maps, _ := v.([]any)
	if m, ok := asMap(v); ok {
		maps = []any{m}
	}
	var out []engine.Shot
	for _, e := range maps {
		m, ok := asMap(e)
		if !ok {
			continue
		}
		if m["shot"] == nil {
			continue
		}
		// a shot is named :shot/hit; a bare or misnamed one refuses the
		// whole call, since it is a spelling in the caller's code, which
		// playing the rest would hide
		n, nerr := ref(m["shot"], "shot")
		if nerr != nil {
			return nil, fmt.Errorf(":shot: %w", nerr)
		}
		sh := engine.Shot{Name: n, Gain: 1, Pan: 0.5}
		optional(m, "gain", &sh.Gain)
		optional(m, "pan", &sh.Pan)
		// :pan-law is a spelling too, so one that does not read refuses the
		// call as a bad :shot does, rather than playing under another law
		if m["pan-law"] != nil {
			law, lerr := PanLaw(m["pan-law"])
			if lerr != nil {
				return nil, fmt.Errorf("%s: %w", n, lerr)
			}
			sh.PanLaw = law
		}
		optional(m, "delay-ms", &sh.DelayMS)
		// :send and :verb scale the patch's send to the delay and the room
		// (1 as authored, 0 none); the engine takes them as cuts.
		send, verb := 1.0, 1.0
		optional(m, "send", &send)
		optional(m, "verb", &verb)
		sh.Dry, sh.DryVerb = 1-send, 1-verb
		// :group tags the shot for undertone/cut (a keyword or a string).
		sh.Group, _ = name(m["group"])
		if sh.Note, sh.HasNote = integer(m["note"]); !sh.HasNote {
			if sh.Degree, sh.HasDegree = integer(m["degree"]); sh.HasDegree {
				sh.Octave, _ = integer(m["octave"])
			}
		}
		// a seed is a whole number, or one as a decimal string where a
		// number would lose it
		if m["seed"] != nil {
			var ok bool
			if sh.Seed, ok = Seed(m["seed"]); !ok && err == nil {
				err = fmt.Errorf("%s: :seed %s is not a 64-bit whole number; one past 2^53 from JavaScript goes as a decimal string", n, show(m["seed"]))
			}
		}
		out = append(out, sh)
	}
	return out, err
}

// PanLaw reads a pan law, as a trigger's :pan-law and
// undertone/set-default-pan-law take it: :linear or :equal-power (a string
// from JavaScript).
func PanLaw(v any) (engine.PanLaw, error) {
	if n, ok := name(v); ok && n != "default" {
		if law, ok := engine.ParsePanLaw(n); ok {
			return law, nil
		}
	}
	return engine.PanDefault, fmt.Errorf(":pan-law %s is not :linear or :equal-power", show(v))
}

// Cut reads what undertone/cut takes, {:group g :fade-ms ms}; :fade-ms
// defaults to 30.
func Cut(v any) (group string, fadeMS float64, err error) {
	m, ok := asMap(v)
	if !ok {
		return "", 0, fmt.Errorf("takes a map {:group g :fade-ms ms}")
	}
	group, ok = name(m["group"])
	if !ok || group == "" {
		return "", 0, fmt.Errorf(":group must be a keyword or a non-empty string")
	}
	fadeMS = 30
	optional(m, "fade-ms", &fadeMS)
	return group, fadeMS, nil
}

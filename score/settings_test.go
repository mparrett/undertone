package score

import (
	"reflect"
	"strings"
	"testing"

	"github.com/mparrett/undertone/engine"
)

// A built-in mood derived by name and laid over whatever was playing, with a
// palette, a lead and a mute on top, is what the mood's own entry derives
// with that palette and lead: so a host that builds the map plays what one
// that derives in Go does.
func TestAMoodsMapOverAnythingIsItsOwnDerive(t *testing.T) {
	for _, mood := range engine.MoodNames() {
		for _, pal := range append([]string{""}, engine.MoodNames()[:2]...) {
			for _, lead := range append([]string{""}, engine.LeadNames()...) {
				for _, seed := range []uint64{1, 99, 1<<63 + 5} {
					m, _ := engine.MoodByName(mood)
					if pal != "" {
						m.Palette = pal
					}
					if lead != "" {
						m.Leads = []string{lead}
					}
					want, err := m.Derive(seed, 2, 0.4)
					if err != nil {
						t.Fatal(err)
					}
					want.Mute |= engine.LayerPad

					d, err := DeriveSpec(mood, seed, 2, 0.4)
					if err != nil {
						t.Fatal(err)
					}
					over := map[string]any{"mute": []any{"slot/pad"}}
					for _, p := range d {
						over[p.Key] = p.Value
					}
					if pal != "" {
						over["palette"] = "palette/" + pal
					}
					if lead != "" {
						over["lead"] = "lead/" + lead
					}
					got, _ := engine.DeriveMood("village", 3, 0, 0) // whatever was playing
					if err := Settings(&got, over); err != nil {
						t.Fatal(err)
					}
					if !reflect.DeepEqual(got, want) {
						t.Fatalf("%s, palette %q, lead %q, seed %d:\ngot  %+v\nwant %+v", mood, pal, lead, seed, got, want)
					}
				}
			}
		}
	}
}

// The text of a settings map reads as the map does, a seed in every way a
// host may write one, and when a change lands.
func TestSettingsFromText(t *testing.T) {
	v, err := Read(`{:bpm 90 :mute [:slot/drums "slot/pad"] :lead :none :seed -3 :feel 0.5 :not-a-key 1}`)
	if err != nil {
		t.Fatal(err)
	}
	p, _ := engine.DeriveMood("forge", 1, 0, 0)
	if err := Settings(&p, v); err != nil {
		t.Fatal(err)
	}
	if p.BPM != 90 || p.Mute != engine.LayerDrums|engine.LayerPad || p.LeadName != "" || p.Seed != 1<<64-3 || p.Feel != 0.5 {
		t.Errorf("bpm %v mute %v lead %q seed %d feel %v", p.BPM, p.Mute, p.LeadName, p.Seed, p.Feel)
	}
	for _, bad := range []string{`{:mute [:slot/drumz]}`, `{:palette :palette/nowhere}`, `{:bass :lead/nothing}`, `{:phrasing 1}`, `{:bell-lift 2}`, `[1]`} {
		v, _ := Read(bad)
		q := p
		if err := Settings(&q, v); err == nil {
			t.Errorf("%s was taken", bad)
		} else if !reflect.DeepEqual(q, p) {
			t.Errorf("%s was refused and still changed the settings", bad)
		}
	}
	for text, want := range map[string]uint64{"7": 7, "-1": 1<<64 - 1, "18446744073709551615": 1<<64 - 1} {
		if got, ok := Seed(text); !ok || got != want {
			t.Errorf("the seed %q read as %d, %v", text, got, ok)
		}
	}
	if _, ok := Seed("1.5"); ok {
		t.Error("the seed 1.5 was taken")
	}
	if _, ok := Seed(float64(1 << 60)); ok {
		t.Error("a seed past 2^53 was taken as a float, which has already rounded it")
	}
	if got, ok := Seed(float64(12)); !ok || got != 12 {
		t.Errorf("the seed 12.0 read as %d, %v", got, ok)
	}
	// a scale that is no vector is the entry's mistake, said as one
	forge, _ := engine.MoodByName("forge")
	entry, _ := asMap(MoodValue(forge))
	entry["scales"] = []any{int64(5)}
	if _, err := Mood(entry); err == nil || !strings.Contains(err.Error(), ":scales") {
		t.Errorf("a mood with :scales [5]: %v", err)
	}
	for text, want := range map[string]When{`nil`: {At: engine.AtNextPattern}, `:pattern`: {At: engine.AtNextPattern},
		`"now"`: {At: engine.AtOnce}, `{:over 2}`: {At: engine.AtOnce, Over: 2}} {
		v, _ := Read(text)
		if got, err := SettingsWhen(v); err != nil || got != want {
			t.Errorf("when %s read as %+v, %v", text, got, err)
		}
	}
	for _, bad := range []string{`:soon`, `{:over 61}`, `{:over :long}`, `{:over 1 :and 2}`} {
		v, _ := Read(bad)
		if _, err := SettingsWhen(v); err == nil {
			t.Errorf("when %s was taken", bad)
		}
	}
}

// A mood's entry as the engine writes it reads back as the mood.
func TestAMoodsEntryReadsBack(t *testing.T) {
	for _, n := range engine.MoodNames() {
		want, _ := engine.MoodByName(n)
		got, err := Mood(MoodValue(want))
		if err != nil {
			t.Fatalf("%s: %v", n, err)
		}
		got.Name = want.Name // an entry is under its name, not holding it
		if !reflect.DeepEqual(got, want) {
			t.Errorf("%s read back as\n %+v\nwant\n %+v", n, got, want)
		}
	}
}

// A mood that opens with a build says so in its entry, and one that does not
// writes no key for it, so the entries written before the key read as they did.
func TestAPhrasingsBuildReadsBack(t *testing.T) {
	want, _ := engine.MoodByName("dungeon")
	if want.Phrasing == nil {
		t.Fatal("the dungeon has no phrasing")
	}
	ph := *want.Phrasing
	want.Phrasing = &ph
	for _, build := range []bool{false, true} {
		ph.Build = build
		edn := want.EDN()
		if strings.Contains(edn, ":build true") != build {
			t.Errorf("build %v wrote\n%s", build, edn)
		}
		got, err := Mood(MoodValue(want))
		if err != nil {
			t.Fatal(err)
		}
		if got.Phrasing == nil || got.Phrasing.Build != build {
			t.Errorf("build %v read back as %+v", build, got.Phrasing)
		}
	}
	if _, err := Phrasing(map[string]any{"phrase-min": 8, "phrase-max": 12, "build": 1}); err == nil || !strings.Contains(err.Error(), ":build") {
		t.Errorf("a :build that is no boolean read as %v", err)
	}
}

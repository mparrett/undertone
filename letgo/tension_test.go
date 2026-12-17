package letgo

import (
	"testing"

	"github.com/nooga/let-go/pkg/api"
	"github.com/nooga/let-go/pkg/vm"

	"github.com/mparrett/undertone/engine"
)

func tensionLG(t *testing.T) (*api.LetGo, *Music) {
	t.Helper()
	m := NewMusic(engine.DeriveDungeon(1, 0, 0))
	SetMusic(m)
	c, err := api.NewLetGo("tension")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := c.Run("(require '[undertone.tension :as tension] '[undertone.ambience :as ambience])"); err != nil {
		t.Fatal(err)
	}
	return c, m
}

// The driver's rules are a game's, ported: these are that game's own cases
// for its envelope, its quantizer and what it sends at once, so the port can
// be held to the rules it came from.
func TestTensionKeepsTheRulesItWasPortedFrom(t *testing.T) {
	c, _ := tensionLG(t)
	for _, tc := range []struct{ name, expr string }{
		{"a higher target lands at once", `(= 0.8 (tension/envelope 0.1 0.8 0.9))`},
		{"a target past the ends is held to them", `(= [1.0 0.45] [(tension/envelope 0.1 2.0 0.9) (tension/envelope 0.5 -1.0 0.9)])`},
		{"a lower target decays one step's worth, not to the target", `(= (* 0.5 0.9) (tension/envelope 0.5 0.0 0.9))`},
		{"about a 7-step half-life", `(< 0.45 (nth (iterate #(tension/envelope % 0.0 0.9) 1.0) 7) 0.5)`},
		{"1/32 steps, up", `(= 0.5 (tension/quantize 0.49 32))`},
		{"1/32 steps, down", `(= 0.0 (tension/quantize 0.01 32))`},
		{"a long release reaches exactly zero", `(= 0.0 (tension/quantize (nth (iterate #(tension/envelope % 0.0 0.9) 1.0) 40) 32))`},
		{"the first of a run is urgent", `(tension/urgent? nil [:a 0.25])`},
		{"a new place is urgent", `(tension/urgent? [:a 0.25] [:b 0.25])`},
		{"tension rising is urgent", `(tension/urgent? [:a 0.25] [:a 0.5])`},
		{"tension falling waits", `(not (tension/urgent? [:a 0.25] [:a 0.125]))`},
	} {
		if v, err := c.Run(tc.expr); err != nil || v != vm.TRUE {
			t.Errorf("%s: %s = %v, %v", tc.name, tc.expr, v, err)
		}
	}
}

// A run of turns, worked by hand from those rules: what is sent each turn,
// at which tension, and when it is to be heard.
func TestTensionAdvanceOverARunOfTurns(t *testing.T) {
	c, _ := tensionLG(t)
	if _, err := c.Run(`(do
	  (def P {:mood :dungeon :seed 7 :level 2})
	  (def Q {:mood :dungeon :seed 7 :level 3})
	  (defn run [inputs]
	    (loop [s tension/fresh, ins inputs, out []]
	      (if (empty? ins)
	        out
	        (let [[s2 send] (tension/advance s (first ins))]
	          (recur s2 (rest ins)
	                 (conj out (when send
	                             [(:when send)
	                              (second (:sent s2))
	                              (= (:params send) (ambience/derive-mood :dungeon 7 (:level (:place s2)) (second (:sent s2))))]))))))))`); err != nil {
		t.Fatal(err)
	}
	v, err := c.Run(`(= (run [{:target 0.5}        ; no place yet: nothing to derive from
	                         {:place P}           ; the first of a run, at the 0.5 so far
	                         {:target 0.8}        ; a rise: now
	                         {:target 0.0}        ; 0.72, a fall: waits
	                         {:target 0.0}        ; 0.648
	                         {:target 0.9}        ; a rise again
	                         {:target 0.0}        ; 0.81
	                         {:place Q}           ; a new place, at the tension so far
	                         {:place Q}           ; the same place: nothing moved
	                         {:target 0.0 :place P}])
	                    [nil
	                     [:now 0.5 true]
	                     [:now 0.8125 true]
	                     [:pattern 0.71875 true]
	                     [:pattern 0.65625 true]
	                     [:now 0.90625 true]
	                     [:pattern 0.8125 true]
	                     [:now 0.8125 true]
	                     nil
	                     [:now 0.71875 true]])`)
	if err != nil || v != vm.TRUE {
		got, _ := c.Run(`(run [{:target 0.5} {:place P} {:target 0.8} {:target 0.0} {:target 0.0} {:target 0.9} {:target 0.0} {:place Q} {:place Q} {:target 0.0 :place P}])`)
		t.Errorf("the run = %v, %v", got, err)
	}
	// a move smaller than a step sends nothing, and a coarser driver hears less
	for _, tc := range []struct{ name, expr string }{
		{"a move under one step sends nothing", `(nil? (second (tension/advance (assoc tension/fresh :place P :sent [P 0.0]) {:target 0.01})))`},
		{"with four steps, 0.3 is heard as 0.25", `(= 0.25 (second (:sent (first (tension/advance (assoc tension/fresh :place P :options {:decay 0.9 :steps 4}) {:target 0.3})))))`},
		{"a place may carry a mood entry", `(= (:params (second (tension/advance tension/fresh {:place {:spec (:rust ambience/moods) :seed 3 :level 1}})))
		                                       (ambience/derive-spec (:rust ambience/moods) 3 1 0.0))`},
	} {
		if v, err := c.Run(tc.expr); err != nil || v != vm.TRUE {
			t.Errorf("%s: %v, %v", tc.name, v, err)
		}
	}
}

// The two calls a game makes: they answer nil, and the music's parameters
// are the place's at the tension the driver has reached.
func TestTensionDrivesTheMusic(t *testing.T) {
	c, m := tensionLG(t)
	if v, err := c.Run(`(do (tension/restart!) [(tension/place! {:mood :rust :seed 7 :level 2}) (tension/step! 0.8)])`); err != nil || v.String() != "[nil nil]" {
		t.Fatalf("place! and step! = %v, %v; want [nil nil]", v, err)
	}
	want, _ := engine.DeriveMood("rust", 7, 2, 0.8125)
	if got := m.Params(); got.BPM != want.BPM || got.PulseGain != want.PulseGain || got.Grit != want.Grit || got.FifthOffset != want.FifthOffset {
		t.Errorf("after a step to 0.8 the music has bpm %v pulse %v grit %v fifth %d; want rust at 0.8125: %v %v %v %d",
			got.BPM, got.PulseGain, got.Grit, got.FifthOffset, want.BPM, want.PulseGain, want.Grit, want.FifthOffset)
	}
	// a fall decays by the driver's own measure, which restart! can change
	if _, err := c.Run(`(do (tension/restart! {:decay 0.5}) (tension/place! {:mood :rust :seed 7 :level 2}) (tension/step! 1.0) (tension/step! 0.0))`); err != nil {
		t.Fatal(err)
	}
	want, _ = engine.DeriveMood("rust", 7, 2, 0.5)
	if got := m.Params(); got.PulseGain != want.PulseGain {
		t.Errorf("with decay 0.5, one step down from 1 has pulse %v; want %v", got.PulseGain, want.PulseGain)
	}
	// what else changed the music is not the driver's to know: the same place
	// and tension send nothing, until it is asked to send again
	if _, err := c.Run(`(do (undertone/set-parameters {:pulse-gain 0.123}) (tension/place! {:mood :rust :seed 7 :level 2}))`); err != nil {
		t.Fatal(err)
	}
	if got := m.Params().PulseGain; got != 0.123 {
		t.Fatalf("a repeat of what was sent changed the music: pulse %v", got)
	}
	if v, err := c.Run(`(do (tension/restart! {:decay 0.5}) (tension/place! {:mood :rust :seed 7 :level 2}) (tension/step! 1.0) (tension/step! 0.0) (undertone/set-parameters {:pulse-gain 0.123}) (tension/resend!))`); err != nil || v != vm.NIL {
		t.Fatalf("resend! = %v, %v; want nil", v, err)
	}
	if got := m.Params().PulseGain; got != want.PulseGain {
		t.Errorf("after resend! the pulse is %v; want the place's at 0.5, %v", got, want.PulseGain)
	}
	if v, err := c.Run(`(:tension (tension/current))`); err != nil || v != vm.Float(0.5) {
		t.Errorf("current tension = %v, %v; want 0.5", v, err)
	}
}

// With :fall-over a fall eases in from now and does not wait for the
// pattern; a rise and a new place are still heard at once.
func TestTensionFallCanEase(t *testing.T) {
	c, _ := tensionLG(t)
	v, err := c.Run(`(let [P {:mood :dungeon :seed 7 :level 2}
	                      s (assoc tension/fresh :options (assoc tension/defaults :fall-over 4.0))
	                      [s a] (tension/advance s {:place P :target 0.8})
	                      [s b] (tension/advance s {:target 0.0})
	                      [s c] (tension/advance s {:target 0.9})]
	                  (= [(:when a) (:when b) (:when c)] [:now {:over 4.0} :now]))`)
	if err != nil || v != vm.TRUE {
		t.Errorf("the whens with :fall-over 4 = %v, %v; want now, over 4, now", v, err)
	}
	if _, err := c.Run(`(do (tension/restart! {:fall-over 4.0}) (tension/place! {:mood :rust :seed 7 :level 2}) (tension/step! 1.0) (tension/step! 0.0))`); err != nil {
		t.Errorf("a fall that eases, through the binding: %v", err)
	}
	// a :fall-over the engine would refuse is refused as the run starts, not at its first fall
	for _, bad := range []string{`90`, `-1`, `"slow"`} {
		if _, err := c.Run(`(tension/restart! {:fall-over ` + bad + `})`); err == nil {
			t.Errorf("restart! took :fall-over %s", bad)
		}
	}
}

// derive-mood tags its map with the mood as a settings map names one,
// :mood/village, which set-parameters takes; the table it looks the mood up
// in stays keyed by the bare name.
func TestDeriveMoodNamesTheMood(t *testing.T) {
	c, _ := tensionLG(t)
	v, err := c.Run(`(let [d (ambience/derive-mood :village 3 2 0.3)] (undertone/set-parameters d) (:mood d))`)
	if err != nil {
		t.Fatal(err)
	}
	if v.String() != ":mood/village" {
		t.Errorf("derive-mood's :mood is %s, want :mood/village", v)
	}
	// and the name it returns, handed back, is the same mood, not the dungeon
	for _, expr := range []string{
		`(:mood (ambience/derive-mood :mood/village 3 2 0.3))`,
		`(= (ambience/derive-mood :village 3 2 0.3) (ambience/derive-mood :mood/village 3 2 0.3))`,
	} {
		v, err := c.Run(expr)
		if err != nil || (v.String() != ":mood/village" && v.String() != "true") {
			t.Errorf("%s: %v, %v", expr, v, err)
		}
	}
}

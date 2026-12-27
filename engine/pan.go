package engine

import "math"

// PanLaw is how a shot's pan splits its voice between the two channels. A
// synth has a default (SetDefaultPanLaw) and a Shot may name its own; the
// law is resolved when the shot is triggered, into a left and a right gain
// for its voice, so a law costs nothing per sample and two voices sounding
// at once can follow different ones.
//
// The music's own :out pans are not affected: they follow the linear law
// inside the patch.
type PanLaw uint8

const (
	// PanDefault, on a Shot, is the synth's default; as a synth's default
	// it is PanLinear.
	PanDefault PanLaw = iota
	// PanLinear gives left 1−pan and right pan: the law :out uses, and the
	// one every shot followed before there was a choice. A shot at either
	// edge carries twice the power (3 dB) of the same shot at centre.
	PanLinear
	// PanEqualPower gives left √((1−pan)/2) and right √(pan/2): the same
	// power at every pan. Centre is exactly as PanLinear has it, so a shot
	// auditioned centred sounds the same under either; the edges are 3 dB
	// under PanLinear's. The square-root form rather than sine and cosine
	// because it gives centre's 0.5 exactly, in floating point too.
	PanEqualPower

	numPanLaws
)

var panLawNames = [numPanLaws]string{"default", "linear", "equal-power"}

// String is the law's name, as ParsePanLaw reads it.
func (law PanLaw) String() string {
	if law < numPanLaws {
		return panLawNames[law]
	}
	return "invalid"
}

// ParsePanLaw reads a law by name: "linear" or "equal-power" ("default"
// too, which on a Shot means the synth's).
func ParsePanLaw(name string) (PanLaw, bool) {
	for i, n := range panLawNames {
		if n == name {
			return PanLaw(i), true
		}
	}
	return PanDefault, false
}

// gains is what each channel takes of a voice's mono sum at pan (0..1).
// PanDefault and an out-of-range law are linear; the caller resolves a
// Shot's default to the synth's first.
func (law PanLaw) gains(pan float64) (l, r float64) {
	if law == PanEqualPower {
		return math.Sqrt((1 - pan) / 2), math.Sqrt(pan / 2)
	}
	return 1 - pan, pan
}

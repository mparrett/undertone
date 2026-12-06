package engine

import (
	"fmt"
	"math"
	"slices"
	"strings"
)

// NumLayers is how many layers there are: the seven tracks and the drums, in
// Layers bit order. The drums are not last: the bass, added later, is.
const NumLayers = 8

// DrumsLayer is the drums' index among the layers.
const DrumsLayer = 6

const layerDrums = DrumsLayer

// LayerNames names the layers in Layers bit order: the index LayerLevels
// uses. The fourth is the lead, whichever instrument holds the slot.
func LayerNames() [NumLayers]string {
	return [NumLayers]string{"drone", "fifth", "pad", "lead", "air", "pulse", "drums", "bass"}
}

// LayersNamed is the set of the layers named, as LayerNames names them, for
// a format that writes a set of layers as words. A name that is no layer's
// is an error.
func LayersNamed(names ...string) (Layers, error) {
	var set Layers
	all := LayerNames()
	for _, n := range names {
		i := slices.Index(all[:], n)
		if i < 0 {
			return 0, fmt.Errorf("unknown layer %q (%s)", n, strings.Join(all[:], " "))
		}
		set |= 1 << i
	}
	return set, nil
}

// the channel meter has a channel for each layer, and the echo's after them
var _ [meterChans]struct{} = [NumLayers + 1]struct{}{}

// LayerLevels returns each layer's level as of the end of the last Read,
// in LayerNames order: a peak envelope of the layer's dry output, before
// the music gain and the delay and reverb, and whether or not it is muted.
// Safe to call from any goroutine.
//
// The echo is not among them: see EchoLevel.
func (s *Synth) LayerLevels() [NumLayers]float64 {
	var v [NumLayers]float64
	for i := range v {
		v[i] = math.Float64frombits(s.chans.out[i].Load())
	}
	return v
}

// EchoLevel returns the echo's level as of the end of the last Read: a peak
// envelope, on LayerLevels' scale, of what the shared delay returns to the
// mix. Every layer feeds the delay, and so do one-shots played with a delay
// send, so this is all of their echoes at once.
// Unlike LayerLevels it comes after the music gain, which scales what goes
// into the delay. Safe to call from any goroutine.
func (s *Synth) EchoLevel() float64 {
	return math.Float64frombits(s.chans.out[chanEcho].Load())
}

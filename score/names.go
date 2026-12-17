package score

import (
	"fmt"
	"strings"
)

// Names of things are namespaced, so a keyword says what it names wherever
// it is written: :slot/drone is the drone slot (its layer, track, voice and
// meter), :sound/drone the drone slot's sound in the palette playing,
// :knob/drone-gain a number read as the pattern is drawn. A bare :drone
// meant any of them, by where it stood.
//
// The bare forms are still read while the projects using undertone move to
// the namespaced ones; the writers write only those. bareNames goes, and
// with it every bare form, once they have moved.
const bareNames = true

// ref reads v as the name of something in namespace ns: :ns/x is x. A
// name in another namespace is an error that says which was wanted.
func ref(v any, ns string) (string, error) {
	s, ok := name(v)
	if !ok {
		return "", fmt.Errorf("want :%s/…, got %s", ns, show(v))
	}
	return refName(s, ns)
}

// refKey reads a map key that names something in namespace ns, as ref does.
func refKey(k, ns string) (string, error) { return refName(k, ns) }

func refName(s, ns string) (string, error) {
	if x, ok := strings.CutPrefix(s, ns+"/"); ok && x != "" {
		return x, nil
	}
	if i := strings.IndexByte(s, '/'); i >= 0 {
		return "", fmt.Errorf("want :%s/…, got :%s, a %s", ns, s, s[:i])
	}
	if !bareNames {
		return "", fmt.Errorf("want :%s/%s, got :%s", ns, s, s)
	}
	return s, nil
}

package score

import (
	"strings"
	"testing"

	"github.com/mparrett/undertone/engine"
)

// A theme names its bass lead :lead/reed and the layers a grid's sets name
// :slot/pulse; the writer writes them so, and a bare name or one from another
// namespace is refused.
func TestThemeNamespaced(t *testing.T) {
	read := func(src string) (any, error) {
		v, err := Read(src)
		if err != nil {
			t.Fatalf("%s: %v", src, err)
		}
		th, err := Theme(v)
		if err != nil {
			return nil, err
		}
		return th, nil
	}
	ns, err := read(`{:grids [{:lead [1 0 3] :generated [:slot/drone :slot/pulse] :arc [:slot/lead] :varies [:slot/lead]}] :bass :lead/reed}`)
	if err != nil {
		t.Fatal(err)
	}
	text := Write(ThemeValue(ns.(*engine.Theme)))
	for _, want := range []string{":bass :lead/reed", ":generated [:slot/drone :slot/pulse]", ":arc [:slot/lead]"} {
		if !strings.Contains(text, want) {
			t.Errorf("written %s, want %q in it", text, want)
		}
	}
	for _, c := range []struct{ src, want string }{
		{`{:grids [{:lead [1]}] :bass :patch/reed}`, "want :lead/…, got :patch/reed, a patch"},
		{`{:grids [{:lead [1] :generated [:sound/drone]}]}`, "want :slot/…, got :sound/drone, a sound"},
		{`{:grids [{:lead [1] :arc [:slot/drum]}]}`, "unknown layer"},
		{`{:grids [{:lead [1]}] :bass :reed}`, "want :lead/reed, got :reed"},
		{`{:grids [{:lead [1] :generated [:drone]}]}`, "want :slot/drone, got :drone"},
		{`{:grids [{:lead [1] :arc [:lead]}]}`, "want :slot/lead, got :lead"},
	} {
		if _, err := read(c.src); err == nil || !strings.Contains(err.Error(), c.want) {
			t.Errorf("%s: got %v, want an error with %q", c.src, err, c.want)
		}
	}
	v, _ := Read(`{:mute [:slot/lead :slot/drums]}`)
	m, _ := asMap(v)
	if l, err := Layers("mute", m["mute"]); err != nil || l == 0 {
		t.Errorf(":mute [:slot/lead :slot/drums]: %v, %v", l, err)
	}
}

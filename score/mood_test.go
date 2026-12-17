package score

import (
	"reflect"
	"strings"
	"testing"

	"github.com/mparrett/undertone/engine"
)

// A mood names its palette, leads and grooves by namespace, writes them so,
// and refuses a bare name or one from another namespace.
func TestMoodNamespaced(t *testing.T) {
	base, _ := engine.MoodByName("village")
	base.Palette = "dungeon"
	ns := base.EDN()
	for _, want := range []string{":palette   :palette/dungeon", ":leads     [:lead/", ":grooves   [:groove/amble"} {
		if !strings.Contains(ns, want) {
			t.Errorf("EDN lacks %q:\n%s", want, ns)
		}
	}
	read := func(src string) (engine.MoodSpec, error) {
		v, err := Read("{" + src + "}")
		if err != nil {
			t.Fatalf("%v\n%s", err, src)
		}
		m, _ := asMap(v)
		s, err := Mood(m[base.Name])
		s.Name = base.Name // the table's key, not the entry's
		return s, err
	}
	got, err := read(ns)
	if err != nil || !reflect.DeepEqual(got, base) {
		t.Errorf("namespaced reads back %+v, %v", got, err)
	}
	for _, c := range []struct{ from, to, want string }{
		{":palette/dungeon", ":dungeon", "want :palette/dungeon, got :dungeon"},
		{":leads     [:lead/", ":leads     [:", "want :lead/"},
		{":grooves   [:groove/amble", ":grooves   [:amble", "want :groove/amble, got :amble"},
		{":palette/dungeon", ":patch/dungeon", "want :palette/…, got :patch/dungeon, a patch"},
		{":leads     [:lead/", ":leads     [:patch/", "want :lead/…"},
		{":grooves   [:groove/amble", ":grooves   [:lead/amble", "want :groove/…, got :lead/amble, a lead"},
	} {
		if _, err := read(strings.Replace(ns, c.from, c.to, 1)); err == nil || !strings.Contains(err.Error(), c.want) {
			t.Errorf("%s: got %v, want an error with %q", c.to, err, c.want)
		}
	}
}

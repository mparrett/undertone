package letgo

import (
	"reflect"
	"testing"

	"github.com/nooga/let-go/pkg/api"

	"github.com/mparrett/undertone/score"
)

// The same text is the same plain values whether lg reads it and this
// binding hands it on, or package score reads it as EDN: the two doors a
// game and a file come through agree.
func TestLgValuesAndEDNTextAreTheSamePlainValues(t *testing.T) {
	c, err := api.NewLetGo("plaintest")
	if err != nil {
		t.Fatal(err)
	}
	for _, src := range []string{
		`{:grids [{:lead [5 0 0 4] :bass [1] :pulse [true false] :drums ["X..x" "g.|"] :bed true :octave -1
		          :generated [:pulse] :arc [:lead "bass"] :varies []}
		         {:lead [8]}]
		  :then :loop :bass :reed "name" "a \"title\"" :gain 0.5 :whole 1.0 :none nil}`,
		`[1 -2 3.5 "s" :k nil true false {} []]`,
		`{:bars 1}`,
	} {
		lg, err := c.Run(src)
		if err != nil {
			t.Fatalf("%s: %v", src, err)
		}
		edn, err := score.Read(src)
		if err != nil {
			t.Fatalf("%s: %v", src, err)
		}
		if got := plain(lg); !reflect.DeepEqual(got, edn) {
			t.Errorf("%s\n from lg:  %#v\n from EDN: %#v", src, got, edn)
		}
	}
	// what lg has and plain values have not is handed on as it is, for the reader to refuse
	fn, err := c.Run(`{:grids [inc]}`)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := score.Theme(plain(fn)); err == nil {
		t.Error("a function for a grid was read as one")
	}
}

package letgo

import (
	"reflect"
	"strings"
	"testing"

	"github.com/mparrett/undertone/engine"
)

// An arrangement registered from lg, in the map ArrangementSpec.EDN writes,
// is the one Go would register, and the arrangement setting can name it.
func TestRegisterArrangementFromLg(t *testing.T) {
	c, _ := lgRuntime(t)
	for _, name := range []string{"flooded-ruins", "flooded-ruins-murk"} {
		want, _ := engine.ArrangementSpecByName(name)
		want.Name = "lg-" + name
		if _, err := c.Run("(undertone/register-arrangement " + want.EDN() + ")"); err != nil {
			t.Fatalf("%s: %v\n%s", name, err, want.EDN())
		}
		if got, _ := engine.ArrangementSpecByName(want.Name); !reflect.DeepEqual(got, want) {
			t.Errorf("%s: lg registered\n%+v\nwant\n%+v", name, got, want)
		}
		if _, err := c.Run(`(undertone/set-parameters {:arrangement :arrangement/` + want.Name + `})`); err != nil {
			t.Errorf("%s: the arrangement setting refuses it: %v", name, err)
		}
	}
	_, err := c.Run(`(undertone/register-arrangement {:name :lg-bad :slot/drone {:steps [{:row 99 :gate 1 :pitch {:root 0}}]}})`)
	if err == nil || !strings.Contains(err.Error(), ":row 99") {
		t.Errorf("a bad row: got %v", err)
	}
}

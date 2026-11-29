package store

import (
	"testing"

	"github.com/weaversgrainthorpe/HOPS/internal/configdoc"
)

// R2-4 (tenet 2's named shape): the HOPS 2 step's test seam is nil, doing nothing unless a test sets it.
func TestRound2V2SeamIsNil(t *testing.T) {
	if v2LayoutForTest != nil {
		t.Fatal("the seam is set outside a test")
	}
	_, changes, err := CurrentForm(rawFixture(t, "configdoc/testdata/v2_basic.json"))
	if err != nil {
		t.Fatal(err)
	}
	for _, c := range changes {
		if c.Kind == ChangeInnerClosed {
			t.Fatalf("listed %+v with no seam set", c)
		}
	}
	_ = configdoc.LayoutUpgrade{}
}

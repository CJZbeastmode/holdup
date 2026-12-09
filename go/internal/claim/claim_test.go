package claim

import "testing"

func TestStatusValid(t *testing.T) {
	for _, s := range []Status{Ready, NotReady, Unknown} {
		if !s.Valid() {
			t.Errorf("%q should be valid", s)
		}
	}
	for _, s := range []Status{"", "done", "READY"} {
		if s.Valid() {
			t.Errorf("%q should be invalid", s)
		}
	}
}

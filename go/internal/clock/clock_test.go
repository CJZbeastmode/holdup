package clock

import "testing"

func TestCompare(t *testing.T) {
	tests := []struct {
		name string
		a, b VC
		want Order
	}{
		{"both empty", nil, VC{}, Equal},
		{"zero entries equal missing", VC{"alice": 0}, nil, Equal},
		{"equal", VC{"alice": 2, "bob": 1}, VC{"alice": 2, "bob": 1}, Equal},
		{"before", VC{"alice": 1}, VC{"alice": 2}, Before},
		{"before, missing key", VC{"alice": 1}, VC{"alice": 1, "bob": 1}, Before},
		{"after", VC{"alice": 3, "bob": 1}, VC{"alice": 2, "bob": 1}, After},
		{"after, missing key", VC{"alice": 1, "bob": 1}, VC{"alice": 1}, After},
		{"concurrent", VC{"alice": 2, "bob": 0}, VC{"alice": 1, "bob": 1}, Concurrent},
		{"concurrent, disjoint", VC{"alice": 1}, VC{"bob": 1}, Concurrent},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := Compare(tt.a, tt.b); got != tt.want {
				t.Errorf("Compare(%v, %v) = %v, want %v", tt.a, tt.b, got, tt.want)
			}
		})
	}
}

func TestCompareIsAntisymmetric(t *testing.T) {
	flip := map[Order]Order{Equal: Equal, Before: After, After: Before, Concurrent: Concurrent}
	clocks := []VC{nil, {"alice": 1}, {"alice": 2}, {"bob": 1}, {"alice": 1, "bob": 1}, {"alice": 2, "bob": 3}}
	for _, a := range clocks {
		for _, b := range clocks {
			if got, want := Compare(b, a), flip[Compare(a, b)]; got != want {
				t.Errorf("Compare(%v,%v)=%v but Compare(%v,%v)=%v", a, b, Compare(a, b), b, a, got)
			}
		}
	}
}

func TestTickAndMerge(t *testing.T) {
	a := VC{"alice": 1}
	a2 := a.Tick("alice")
	if a["alice"] != 1 {
		t.Fatal("Tick must not modify the receiver")
	}
	if Compare(a, a2) != Before {
		t.Errorf("tick should move forward: %v -> %v", a, a2)
	}

	b := VC{"bob": 4}
	m := a2.Merge(b)
	if m["alice"] != 2 || m["bob"] != 4 {
		t.Errorf("Merge = %v, want alice:2 bob:4", m)
	}
	if Compare(a2, m) != Before || Compare(b, m) != Before {
		t.Errorf("merged clock must be after both inputs: %v", m)
	}
	if len(a2) != 1 {
		t.Error("Merge must not modify the receiver")
	}
}

// Package clock implements vector clocks: one counter per node, used to order
// claims without trusting machine clocks (see docs/glossary.md, "Vector clock").
package clock

// VC is a vector clock. Keys are node names without the "node:" prefix
// (e.g. "alice"). A missing key means 0. The zero value (nil) is an empty clock.
type VC map[string]uint64

// Order is the result of comparing two vector clocks.
type Order int

const (
	Equal      Order = iota // same counters
	Before                  // a happened before b: a <= b everywhere, < somewhere
	After                   // a happened after b
	Concurrent              // neither has seen the other
)

func (o Order) String() string {
	switch o {
	case Equal:
		return "equal"
	case Before:
		return "before"
	case After:
		return "after"
	case Concurrent:
		return "concurrent"
	}
	return "invalid"
}

// Copy returns an independent copy of v.
func (v VC) Copy() VC {
	out := make(VC, len(v))
	for k, n := range v {
		out[k] = n
	}
	return out
}

// Tick returns a copy of v with node's counter incremented. Call it when the
// node makes a new claim.
func (v VC) Tick(node string) VC {
	out := v.Copy()
	out[node]++
	return out
}

// Merge returns the element-wise maximum of v and w: a clock that has seen
// everything either of them has seen.
func (v VC) Merge(w VC) VC {
	out := v.Copy()
	for k, n := range w {
		if n > out[k] {
			out[k] = n
		}
	}
	return out
}

// Compare reports how a relates to b.
func Compare(a, b VC) Order {
	aLess, bLess := false, false // a has some counter < b's, b has some counter < a's
	for k, an := range a {
		bn := b[k]
		if an < bn {
			aLess = true
		} else if an > bn {
			bLess = true
		}
	}
	for k, bn := range b {
		if _, ok := a[k]; !ok && bn > 0 {
			aLess = true
		}
	}
	switch {
	case aLess && bLess:
		return Concurrent
	case aLess:
		return Before
	case bLess:
		return After
	}
	return Equal
}

// Package claim holds the record types shared by the node, the rules and the
// simulator. They mirror docs/schemas/claim.schema.json; change both together.
package claim

// Status is what a claim says about a work item.
type Status string

const (
	Ready    Status = "ready"
	NotReady Status = "not_ready"
	Unknown  Status = "unknown"
)

// Valid reports whether s is one of the statuses allowed by the claim schema.
func (s Status) Valid() bool {
	switch s {
	case Ready, NotReady, Unknown:
		return true
	}
	return false
}

// Decision is the output of a decision rule.
type Decision string

const (
	Use  Decision = "use"
	Hold Decision = "hold"
	Wait Decision = "wait"
)

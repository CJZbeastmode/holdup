// Package discovery finds the owner of a work item (spec §4.4), from three
// sources, in this order:
//
//	owners_file  an OWNERS file in the repo root: lines "<item> <person>"
//	repo         the first author of a commit that added the item's name (git log -S)
//	claims       nodes that wrote owner_chat claims about the item: only an
//	             owner's node writes those (D10), so writing one says "I own it"
//
// The third source replaces the spec's separate "I own these items"
// announcements, so no new record type is needed. If the sources disagree,
// every candidate is returned, and the caller decides what to do with them.
package discovery

import (
	"bufio"
	"os"
	"os/exec"
	"path/filepath"
	"strings"

	"github.com/CJZbeastmode/holdup/go/internal/claim"
)

// Owner is one candidate and the sources that name it.
type Owner struct {
	Person  string   `json:"person"`
	Sources []string `json:"sources"`
}

// Finder looks owners up. Repo may be empty: then only claims are used.
type Finder struct {
	Repo string
}

// Owners returns the candidates for item, in source order, each person once.
func (f Finder) Owners(item claim.Item, claims []claim.Claim) []Owner {
	var out []Owner
	add := func(person, source string) {
		if person == "" {
			return
		}
		for i := range out {
			if out[i].Person == person {
				for _, s := range out[i].Sources {
					if s == source {
						return
					}
				}
				out[i].Sources = append(out[i].Sources, source)
				return
			}
		}
		out = append(out, Owner{Person: person, Sources: []string{source}})
	}

	if f.Repo != "" {
		for _, p := range f.fromOwnersFile(item) {
			add(p, "owners_file")
		}
		add(f.fromHistory(item), "repo")
	}
	for _, c := range claims {
		if c.Item == item && c.BasedOn == claim.OwnerChat {
			add(c.MadeBy.Name(), "claims")
		}
	}
	return out
}

// fromOwnersFile reads OWNERS: "<item> <person> [<person> ...]", # for comments.
func (f Finder) fromOwnersFile(item claim.Item) []string {
	file, err := os.Open(filepath.Join(f.Repo, "OWNERS"))
	if err != nil {
		return nil
	}
	defer func() { _ = file.Close() }()
	sc := bufio.NewScanner(file)
	for sc.Scan() {
		line, _, _ := strings.Cut(sc.Text(), "#")
		fields := strings.Fields(line)
		if len(fields) >= 2 && fields[0] == string(item) {
			return fields[1:]
		}
	}
	return nil
}

// fromHistory returns the author of the oldest commit (on any branch) that
// added or removed the item's name, e.g. "new_refund_flow" for flag:new_refund_flow.
func (f Finder) fromHistory(item claim.Item) string {
	_, name, ok := strings.Cut(string(item), ":")
	if !ok || name == "" {
		return ""
	}
	cmd := exec.Command("git", "log", "--all", "--reverse", "--format=%an", "-S"+name)
	cmd.Dir = f.Repo
	out, err := cmd.Output()
	if err != nil {
		return ""
	}
	first, _, _ := strings.Cut(strings.TrimSpace(string(out)), "\n")
	return strings.TrimSpace(first)
}

package discovery

import (
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"testing"

	"github.com/CJZbeastmode/holdup/go/internal/claim"
)

// repo makes a git repo where alice adds the flag and bob later edits the file.
func repo(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	run := func(author string, args ...string) {
		t.Helper()
		cmd := exec.Command("git", args...)
		cmd.Dir = dir
		cmd.Env = append(os.Environ(), "GIT_CONFIG_GLOBAL="+os.DevNull, "GIT_CONFIG_NOSYSTEM=1",
			"GIT_AUTHOR_NAME="+author, "GIT_AUTHOR_EMAIL="+author+"@example.test",
			"GIT_COMMITTER_NAME="+author, "GIT_COMMITTER_EMAIL="+author+"@example.test")
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("git %v: %v\n%s", args, err, out)
		}
	}
	write := func(name, text string) {
		t.Helper()
		if err := os.WriteFile(filepath.Join(dir, name), []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	run("x", "init", "-q", "-b", "main")
	write("flags.py", "FLAGS = {}\n")
	run("platform", "add", "-A")
	run("platform", "commit", "-q", "-m", "init")
	write("flags.py", "FLAGS = {\"new_refund_flow\": False}\n")
	run("alice", "commit", "-q", "-am", "Add new_refund_flow")
	write("flags.py", "FLAGS = {\"new_refund_flow\": False, \"x\": 1}\n")
	run("bob", "commit", "-q", "-am", "Another flag")
	return dir
}

func ownerChat(maker string) claim.Claim {
	return claim.Claim{Item: "flag:new_refund_flow", BasedOn: claim.OwnerChat, MadeBy: claim.NodeID("node:" + maker)}
}

func TestOwnerFromHistory(t *testing.T) {
	got := Finder{Repo: repo(t)}.Owners("flag:new_refund_flow", nil)
	want := []Owner{{Person: "alice", Sources: []string{"repo"}}}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("got %+v, want %+v", got, want)
	}
}

func TestSourcesAgreeAndDisagree(t *testing.T) {
	dir := repo(t)
	if err := os.WriteFile(filepath.Join(dir, "OWNERS"), []byte("# item owner\nflag:new_refund_flow kim\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	claims := []claim.Claim{
		ownerChat("alice"),
		{Item: "flag:new_refund_flow", BasedOn: claim.Code, MadeBy: "node:carol"}, // not an ownership signal
		ownerChat("alice"),
	}
	got := Finder{Repo: dir}.Owners("flag:new_refund_flow", claims)
	want := []Owner{
		{Person: "kim", Sources: []string{"owners_file"}},
		{Person: "alice", Sources: []string{"repo", "claims"}},
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("got %+v, want %+v (every candidate, file first)", got, want)
	}
}

func TestClaimsOnlyWithoutRepo(t *testing.T) {
	got := Finder{}.Owners("flag:new_refund_flow", []claim.Claim{ownerChat("alice")})
	if len(got) != 1 || got[0].Person != "alice" {
		t.Fatalf("got %+v", got)
	}
	if none := (Finder{}).Owners("flag:other", nil); len(none) != 0 {
		t.Errorf("unknown item: %+v", none)
	}
}

package mcpserver

import (
	"strings"
	"testing"
)

func TestTeamRegistry(t *testing.T) {
	a, b := strings.Repeat("aa", 32), strings.Repeat("bc", 32)
	good := []Member{{"one", a, []string{"two"}}, {"two", b, []string{"one"}}}
	if ValidateTeam(good) != nil {
		t.Fatal("valid registry")
	}
	for _, m := range []Member{
		{"two", strings.ToUpper(a), []string{"one"}},
		{"two", "invalid", []string{"one"}},
		{"two", b, []string{"two"}},
		{"two", b, []string{"absent"}},
		{"two", b, nil},
		{"../two", b, []string{"one"}},
		{"one", b, []string{"one"}},
	} {
		if ValidateTeam([]Member{good[0], m}) == nil {
			t.Fatal("invalid registry accepted")
		}
	}
	if ValidateTeam([]Member{good[0], good[1], {"three", strings.Repeat("ff", 32), []string{"two"}}}) == nil {
		t.Fatal("one-sided grant")
	}
}

func TestExternalNode(t *testing.T) {
	a := []Member{{"desktop-a", "node", []string{"other"}}, {"other", strings.Repeat("aa", 32), []string{"desktop-a"}}}
	if ValidateTeam(a) != nil {
		t.Fatal("external node rejected")
	}
	a[1].Digest = "node"
	if ValidateTeam(a) == nil {
		t.Fatal("no endpoint")
	}
}

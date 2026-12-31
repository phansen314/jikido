package groups

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/phansen314/jikido/internal/fault"
)

// sample is 1 Work (3 API (4 Deep), 5 Docs), 2 One-offs.
func sample(t *testing.T) *Tree {
	t.Helper()
	tree, err := parse([]byte(`{"format":1,"next_id":6,"groups":[
		{"id":1,"name":"Work","groups":[
			{"id":3,"name":"API","groups":[{"id":4,"name":"Deep","groups":[]}]},
			{"id":5,"name":"Docs","groups":[]}]},
		{"id":2,"name":"One-offs","bookmark_command":"/b","groups":[]}]}`))
	if err != nil {
		t.Fatal(err)
	}
	return tree
}

// shape writes a tree as nested ID lists.
func shape(gs []*Group) string {
	type node []any
	var walk func([]*Group) []any
	walk = func(gs []*Group) []any {
		out := []any{}
		for _, g := range gs {
			out = append(out, g.ID)
			if len(g.Groups) > 0 {
				out = append(out, node(walk(g.Groups)))
			}
		}
		return out
	}
	b, _ := json.Marshal(walk(gs))
	return string(b)
}

func TestCreate(t *testing.T) {
	tree := sample(t)
	top, err := tree.Create("Top", 0)
	if err != nil || top != 6 {
		t.Fatalf("got %d, %v", top, err)
	}
	sub, err := tree.Create("Work", 5) // names may repeat
	if err != nil || sub != 7 {
		t.Fatalf("got %d, %v", sub, err)
	}
	if got := shape(tree.Groups); got != "[1,[3,[4],5,[7]],2,6]" {
		t.Error(got)
	}
	if _, err := tree.Create("X", 99); fault.Kind(err) != "not-found" {
		t.Errorf("unknown parent: %v", err)
	}
}

func TestNames(t *testing.T) {
	tree := sample(t)
	for _, bad := range []string{"", "  ", "two\nlines", "tab\there", "\xff"} {
		if _, err := tree.Create(bad, 0); fault.Kind(err) != "invalid-input" {
			t.Errorf("create %q: %v", bad, err)
		}
		if err := tree.Rename(1, bad); fault.Kind(err) != "invalid-input" {
			t.Errorf("rename %q: %v", bad, err)
		}
	}
	if err := tree.Rename(4, "Développement 🌊"); err != nil || tree.Find(4).Name != "Développement 🌊" {
		t.Errorf("rename: %v", err)
	}
	if err := tree.Rename(99, "x"); fault.Kind(err) != "not-found" {
		t.Errorf("rename unknown: %v", err)
	}
}

func TestIDsAreNeverReused(t *testing.T) {
	tree := sample(t)
	for range 3 {
		id, err := tree.Create("Brief", 0)
		if err != nil {
			t.Fatal(err)
		}
		if err := tree.Delete(id); err != nil {
			t.Fatal(err)
		}
	}
	if id, _ := tree.Create("Next", 0); id != 9 {
		t.Errorf("got %d, want 9", id)
	}
}

func TestMove(t *testing.T) {
	for _, c := range []struct {
		name  string
		id    int64
		place Place
		want  string
	}{
		{"into a group, last", 2, Place{Into: 1}, "[1,[3,[4],5,2]]"},
		{"into its own parent, last", 3, Place{Into: 1}, "[1,[5,3,[4]],2]"},
		{"to the top, last", 3, Place{Top: true}, "[1,[5],2,3,[4]]"},
		{"before a sibling", 5, Place{Before: 3}, "[1,[5,3,[4]],2]"},
		{"after a sibling", 3, Place{After: 5}, "[1,[5,3,[4]],2]"},
		{"before, under another parent", 2, Place{Before: 4}, "[1,[3,[2,4],5]]"},
		{"after, at the top", 4, Place{After: 1}, "[1,[3,5],4,2]"},
		{"before the first", 2, Place{Before: 1}, "[2,1,[3,[4],5]]"},
		{"beside itself changes nothing", 3, Place{Before: 3}, "[1,[3,[4],5],2]"},
	} {
		t.Run(c.name, func(t *testing.T) {
			tree := sample(t)
			if err := tree.Move(c.id, c.place); err != nil {
				t.Fatal(err)
			}
			if got := shape(tree.Groups); got != c.want {
				t.Errorf("got %s, want %s", got, c.want)
			}
		})
	}
}

func TestMoveRefused(t *testing.T) {
	for _, c := range []struct {
		name  string
		id    int64
		place Place
		kind  string
		says  string
	}{
		{"inside itself", 1, Place{Into: 1}, "conflict", "can't move inside itself"},
		{"inside a child", 1, Place{Into: 3}, "conflict", "group 1 can't move there: group 3 is inside it"},
		{"inside a grandchild", 1, Place{Into: 4}, "conflict", "group 4 is inside it"},
		{"beside a descendant", 1, Place{After: 4}, "conflict", "group 4 is inside it"},
		{"unknown group", 99, Place{Top: true}, "not-found", "no group 99"},
		{"unknown parent", 1, Place{Into: 99}, "not-found", "no group 99"},
		{"unknown sibling", 1, Place{Before: 99}, "not-found", "no group 99"},
	} {
		t.Run(c.name, func(t *testing.T) {
			tree := sample(t)
			if err := tree.Move(c.id, c.place); fault.Kind(err) != c.kind || !strings.Contains(err.Error(), c.says) {
				t.Errorf("got %v", err)
			}
			if got := shape(tree.Groups); got != shape(sample(t).Groups) {
				t.Errorf("the tree changed: %s", got)
			}
		})
	}
}

func TestDelete(t *testing.T) {
	tree := sample(t)
	if err := tree.Delete(3); fault.Kind(err) != "conflict" {
		t.Errorf("with subgroups: %v", err)
	}
	if err := tree.Delete(99); fault.Kind(err) != "not-found" {
		t.Errorf("unknown: %v", err)
	}
	if err := tree.Delete(4); err != nil || shape(tree.Groups) != "[1,[3,5],2]" {
		t.Errorf("%v, %s", err, shape(tree.Groups))
	}
}

func TestBookmarkCommand(t *testing.T) {
	tree := sample(t)
	if err := tree.SetBookmarkCommand(1, "/b $x 'y'"); err != nil || tree.Find(1).BookmarkCommand != "/b $x 'y'" {
		t.Errorf("set: %v", err)
	}
	if err := tree.SetBookmarkCommand(1, ""); err != nil || tree.Find(1).BookmarkCommand != "" {
		t.Errorf("clear: %v", err)
	}
	if err := tree.SetBookmarkCommand(99, "/b"); fault.Kind(err) != "not-found" {
		t.Errorf("unknown: %v", err)
	}
}

func TestParseRefusesDamage(t *testing.T) {
	for name, text := range map[string]string{
		"empty":              ``,
		"cut off":            `{"format":1,"next_id":3,"groups":[{"id":1,"na`,
		"null":               `null`,
		"trailing text":      `{"format":1,"next_id":1,"groups":[]} x`,
		"no format":          `{"next_id":1,"groups":[]}`,
		"no next_id":         `{"format":1,"groups":[]}`,
		"repeated ID":        `{"format":1,"next_id":3,"groups":[{"id":1,"name":"a","groups":[{"id":1,"name":"b","groups":[]}]}]}`,
		"ID at next_id":      `{"format":1,"next_id":3,"groups":[{"id":3,"name":"a","groups":[]}]}`,
		"zero ID":            `{"format":1,"next_id":3,"groups":[{"id":0,"name":"a","groups":[]}]}`,
		"null group":         `{"format":1,"next_id":3,"groups":[null]}`,
		"no name":            `{"format":1,"next_id":3,"groups":[{"id":1,"groups":[]}]}`,
		"field jikido lacks": `{"format":1,"next_id":3,"groups":[{"id":1,"name":"a","color":"red","groups":[]}]}`,
	} {
		if _, err := parse([]byte(text)); fault.Kind(err) != "corrupt" {
			t.Errorf("%s: got %v", name, err)
		}
	}
	if _, err := parse([]byte(`{"format":2,"next_id":1,"groups":[],"new":1}`)); fault.Kind(err) != "unsupported-format" {
		t.Errorf("newer format: got %v", err)
	}
}

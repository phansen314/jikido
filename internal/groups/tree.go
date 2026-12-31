// Package groups holds the tree of groups, its rules, and its file.
package groups

import (
	"bytes"
	"encoding/json"
	"io"
	"slices"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/phansen314/jikido/internal/fault"
)

// format is the version of the groups file this code reads and writes.
const format = 1

// Group is one group. Its place in the tree is its parent and its order.
type Group struct {
	ID              int64    `json:"id"`
	Name            string   `json:"name"`
	BookmarkCommand string   `json:"bookmark_command,omitempty"`
	Groups          []*Group `json:"groups"`
}

type Tree struct {
	Format int      `json:"format"`
	NextID int64    `json:"next_id"` // above every ID ever given out
	Groups []*Group `json:"groups"`
}

func newTree(firstID int64) *Tree {
	return &Tree{Format: format, NextID: firstID, Groups: []*Group{}}
}

func parse(data []byte) (*Tree, error) {
	corrupt := func(detail string) error {
		return fault.New("corrupt", fault.Details{"detail": detail}, "%s", detail)
	}
	var version struct{ Format int }
	if err := json.Unmarshal(data, &version); err != nil {
		return nil, corrupt(err.Error())
	}
	if version.Format > format {
		return nil, fault.New("unsupported-format", fault.Details{"found": version.Format, "supported": format},
			"it's in format %d, and this jikido reads format %d: a newer jikido wrote it", version.Format, format)
	}
	// A field this code doesn't know would be lost at the next write.
	dec := json.NewDecoder(bytes.NewReader(data))
	dec.DisallowUnknownFields()
	var t Tree
	if err := dec.Decode(&t); err != nil {
		return nil, corrupt(err.Error())
	}
	if _, err := dec.Token(); err != io.EOF {
		return nil, corrupt("there is text after the end")
	}
	if t.Format != format || t.NextID < 1 {
		return nil, corrupt("format or next_id is missing or wrong")
	}
	seen := map[int64]bool{}
	var check func([]*Group) error
	check = func(gs []*Group) error {
		for _, g := range gs {
			switch {
			case g == nil:
				return corrupt("a group is null")
			case g.ID < 1 || g.ID >= t.NextID:
				return corrupt("a group's ID isn't between 1 and next_id")
			case seen[g.ID]:
				return corrupt("two groups have the same ID")
			case checkName(g.Name) != nil:
				return corrupt("a group's name is empty or isn't one line")
			}
			seen[g.ID] = true
			if g.Groups == nil {
				g.Groups = []*Group{}
			}
			if err := check(g.Groups); err != nil {
				return err
			}
		}
		return nil
	}
	if t.Groups == nil {
		t.Groups = []*Group{}
	}
	if err := check(t.Groups); err != nil {
		return nil, err
	}
	return &t, nil
}

// Find is the group with an ID, or nil.
func (t *Tree) Find(id int64) *Group {
	list, i := t.locate(id)
	if list == nil {
		return nil
	}
	return (*list)[i]
}

// locate gives the list a group is in, and its place there.
func (t *Tree) locate(id int64) (*[]*Group, int) {
	var search func(list *[]*Group) (*[]*Group, int)
	search = func(list *[]*Group) (*[]*Group, int) {
		for i, g := range *list {
			if g.ID == id {
				return list, i
			}
			if found, j := search(&g.Groups); found != nil {
				return found, j
			}
		}
		return nil, 0
	}
	return search(&t.Groups)
}

// Need is Find, with an error for a group that doesn't exist.
func (t *Tree) Need(id int64) (*Group, error) {
	if g := t.Find(id); g != nil {
		return g, nil
	}
	return nil, fault.New("not-found", fault.Details{"group": id}, "there is no group %d", id)
}

// Create adds a group last in its parent, or last at the top when parent is 0.
func (t *Tree) Create(name string, parent int64) (int64, error) {
	if err := checkName(name); err != nil {
		return 0, err
	}
	list := &t.Groups
	if parent != 0 {
		p, err := t.Need(parent)
		if err != nil {
			return 0, err
		}
		list = &p.Groups
	}
	id := t.NextID
	t.NextID++
	*list = append(*list, &Group{ID: id, Name: name, Groups: []*Group{}})
	return id, nil
}

func (t *Tree) Rename(id int64, name string) error {
	if err := checkName(name); err != nil {
		return err
	}
	g, err := t.Need(id)
	if err != nil {
		return err
	}
	g.Name = name
	return nil
}

// SetBookmarkCommand sets a group's own command, or clears it with "".
func (t *Tree) SetBookmarkCommand(id int64, command string) error {
	g, err := t.Need(id)
	if err != nil {
		return err
	}
	g.BookmarkCommand = command
	return nil
}

// Place is where to move a group. Exactly one field is set.
type Place struct {
	Top    bool  // last at the top level
	Into   int64 // last in this group
	Before int64 // beside this group, under the same parent
	After  int64
}

// Move moves a group, with everything in it.
func (t *Tree) Move(id int64, to Place) error {
	g, err := t.Need(id)
	if err != nil {
		return err
	}
	beside := to.Before + to.After
	if beside == id {
		return nil
	}
	if target := to.Into + beside; target != 0 {
		if _, err := t.Need(target); err != nil {
			return err
		}
		within := &Tree{Groups: []*Group{g}}
		if within.Find(target) != nil {
			details := fault.Details{"rule": "inside-itself", "group": id}
			if target == id {
				return fault.New("conflict", details, "group %d can't move inside itself", id)
			}
			return fault.New("conflict", details, "group %d can't move there: group %d is inside it", id, target)
		}
	}

	from, i := t.locate(id)
	*from = slices.Delete(*from, i, i+1)
	switch {
	case beside != 0:
		list, at := t.locate(beside)
		if to.After != 0 {
			at++
		}
		*list = slices.Insert(*list, at, g)
	case to.Into != 0:
		parent := t.Find(to.Into)
		parent.Groups = append(parent.Groups, g)
	default:
		t.Groups = append(t.Groups, g)
	}
	return nil
}

// Deletable says why a group can't be deleted, if it can't.
func (t *Tree) Deletable(id int64) error {
	g, err := t.Need(id)
	if err != nil {
		return err
	}
	if n := len(g.Groups); n > 0 {
		return fault.New("conflict", fault.Details{"rule": "has-subgroups", "group": id, "subgroups": n},
			"group %d has subgroups: move or delete them first", id)
	}
	return nil
}

func (t *Tree) Delete(id int64) error {
	if err := t.Deletable(id); err != nil {
		return err
	}
	list, i := t.locate(id)
	*list = slices.Delete(*list, i, i+1)
	return nil
}

func checkName(name string) error {
	if !utf8.ValidString(name) || strings.TrimSpace(name) == "" || strings.ContainsFunc(name, unicode.IsControl) {
		return fault.New("invalid-input", fault.Details{"field": "name"}, "a group's name must be one line of text, and not empty")
	}
	return nil
}

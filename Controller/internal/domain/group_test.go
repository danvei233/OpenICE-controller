package domain

import (
	"errors"
	"testing"
)

func TestGroupMoveRejectsDescendant(t *testing.T) {
	groups := []Group{{ID: "a", Name: "华东"}, {ID: "b", ParentID: "a", Name: "上海"}, {ID: "c", ParentID: "b", Name: "机房"}}
	if err := ValidateGroup(Group{ID: "a", ParentID: "c", Name: "华东"}, groups); !errors.Is(err, ErrConflict) {
		t.Fatalf("descendant move: %v", err)
	}
	if err := ValidateGroup(Group{ID: "c", Name: "机房"}, groups); err != nil {
		t.Fatalf("move to root: %v", err)
	}
	if err := ValidateGroup(Group{ID: "d", Name: "上海", ParentID: "a"}, groups); !errors.Is(err, ErrConflict) {
		t.Fatalf("duplicate sibling: %v", err)
	}
	if err := ValidateGroup(Group{ID: "d", Name: "上海", ParentID: "c"}, groups); err != nil {
		t.Fatalf("same name in another group: %v", err)
	}
}

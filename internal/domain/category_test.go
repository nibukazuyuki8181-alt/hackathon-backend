package domain

import (
	"reflect"
	"testing"
)

func TestCategoryTree(t *testing.T) {
	p := func(id uint32) *uint32 { return &id }
	cats := []Category{
		{ID: 100}, {ID: 105, ParentID: p(100)}, {ID: 106, ParentID: p(105), Leaf: true},
		{ID: 107, ParentID: p(105), Leaf: true}, {ID: 225, Leaf: true},
	}
	if got := SelfAndAncestors(cats, 106); !reflect.DeepEqual(got, []uint32{106, 105, 100}) {
		t.Errorf("ancestors = %v", got)
	}
	if got := SelfAndDescendants(cats, 100); !reflect.DeepEqual(got, []uint32{100, 105, 106, 107}) {
		t.Errorf("descendants = %v", got)
	}
	if got := SelfAndDescendants(cats, 225); !reflect.DeepEqual(got, []uint32{225}) {
		t.Errorf("leaf descendants = %v", got)
	}
	if got := Leaves(cats); len(got) != 3 {
		t.Errorf("leaves = %v", got)
	}
}

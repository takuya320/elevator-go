package elevator

import (
	"testing"

	"github.com/google/go-cmp/cmp"
)

// floorsToInts は cmp.Diff で比較しやすいよう []Floor を []int に展開する。
func floorsToInts(fs []Floor) []int {
	out := make([]int, len(fs))
	for i, f := range fs {
		out[i] = f.Value()
	}
	return out
}

func TestFloorSet(t *testing.T) {
	cases := []struct {
		name   string
		add    []int
		remove []int
		want   []int
	}{
		{name: "empty", want: []int{}},
		{name: "single", add: []int{5}, want: []int{5}},
		{name: "duplicate add is idempotent", add: []int{5, 5}, want: []int{5}},
		{name: "sorted ascending incl. basement", add: []int{7, -2, 5}, want: []int{-2, 5, 7}},
		{name: "remove", add: []int{2, 5}, remove: []int{2}, want: []int{5}},
		{name: "remove missing is noop", add: []int{5}, remove: []int{3}, want: []int{5}},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			s := newFloorSet()
			for _, v := range c.add {
				s.add(NewFloor(v))
			}
			for _, v := range c.remove {
				s.remove(NewFloor(v))
			}
			if diff := cmp.Diff(c.want, floorsToInts(s.sorted())); diff != "" {
				t.Errorf("sorted() mismatch (-want +got):\n%s", diff)
			}
			for _, v := range c.want {
				if !s.has(NewFloor(v)) {
					t.Errorf("has(%d) = false", v)
				}
			}
		})
	}
}

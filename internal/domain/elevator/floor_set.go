package elevator

import "sort"

type floorSet struct {
	floors map[int]struct{}
}

func newFloorSet() floorSet {
	return floorSet{floors: map[int]struct{}{}}
}

func (s *floorSet) add(f Floor) {
	s.floors[f.Value()] = struct{}{}
}

func (s *floorSet) remove(f Floor) {
	delete(s.floors, f.Value())
}

func (s floorSet) has(f Floor) bool {
	_, ok := s.floors[f.Value()]
	return ok
}

// 昇順の新規スライスを返す。呼び出し側の変更は集合に影響しない。
func (s floorSet) sorted() []Floor {
	xs := make([]int, 0, len(s.floors))
	for v := range s.floors {
		xs = append(xs, v)
	}
	sort.Ints(xs)
	out := make([]Floor, len(xs))
	for i, v := range xs {
		out[i] = NewFloor(v)
	}
	return out
}

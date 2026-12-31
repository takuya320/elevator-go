package elevator

import "fmt"

// 建物の階数と号機数の上限。状態の全量を tick ごとに全 SSE 購読者へ配信するので、
// 上限が無いと 1 回の reset でサーバー全体を重くできる。値は UI が 1 画面で扱える
// 規模を目安にしたもので、ドメイン上の必然ではない。
const (
	MaxFloors    = 200
	MaxElevators = 16
)

type BuildingSpec struct {
	min Floor
	max Floor
}

func NewBuildingSpec(min, max Floor) (BuildingSpec, error) {
	if min.Value() >= max.Value() {
		return BuildingSpec{}, fmt.Errorf("%w: min=%d max=%d", ErrInvalidBuildingSpec, min.Value(), max.Value())
	}
	if floors := max.Value() - min.Value() + 1; floors > MaxFloors {
		return BuildingSpec{}, fmt.Errorf("%w: %d floors exceeds limit %d", ErrInvalidBuildingSpec, floors, MaxFloors)
	}
	return BuildingSpec{min: min, max: max}, nil
}

func (b BuildingSpec) Min() Floor { return b.min }
func (b BuildingSpec) Max() Floor { return b.max }

func (b BuildingSpec) Contains(f Floor) bool {
	return f.Value() >= b.min.Value() && f.Value() <= b.max.Value()
}

// 範囲外、idle 方向、最上階 up、最下階 down はいずれも不可。
func (b BuildingSpec) CanCall(f Floor, d Direction) bool {
	if !b.Contains(f) {
		return false
	}
	switch d {
	case DirectionUp:
		return !f.Equals(b.max)
	case DirectionDown:
		return !f.Equals(b.min)
	default:
		return false
	}
}

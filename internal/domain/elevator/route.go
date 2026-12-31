package elevator

// 号機に割り当てられたホール呼びによる停止要求。方向を持つのは、進行方向と逆の
// 呼びを道中で拾わないため（下へ行きたい人を上行きのかごに乗せてしまう）。
type hallStop struct {
	floor     Floor
	direction Direction
}

// ある時点で号機が応じるべき停止要求の全体。号機が自分で持つのはかご内の行先だけで、
// ホール呼びの分は集約が「この号機に割当済みの呼び」から毎回導出して渡す。
// 号機側に写しを持つと、取消・再割当のたびに二重管理がずれて、消えた呼びの階に
// 止まることになる。
type stops struct {
	car  floorSet
	hall []hallStop
}

func (s stops) hasHall(f Floor, d Direction) bool {
	for _, h := range s.hall {
		if h.floor.Equals(f) && h.direction == d {
			return true
		}
	}
	return false
}

// p から d 方向の先に、止まるべき階が残っているか。ホール呼びは方向を問わない
// （逆方向の呼びも、最も先のものは折り返し点として迎えに行く）。
func (s stops) hasBeyond(p Floor, d Direction) bool {
	beyond := func(f Floor) bool {
		if d == DirectionUp {
			return f.Value() > p.Value()
		}
		return f.Value() < p.Value()
	}
	for _, f := range s.car.sorted() {
		if beyond(f) {
			return true
		}
	}
	for _, h := range s.hall {
		if beyond(h.floor) {
			return true
		}
	}
	return false
}

// p に居て d 方向へ進んでいた号機が、次に向かう方向。
//   - 進行中: 先に用事が残っていれば同じ方向。無ければ反転。どちらにも無ければ idle。
//   - idle: 最も近い停止階の方向。同距離は上を優先（決定論のため）。
func (s stops) heading(p Floor, d Direction) Direction {
	if d.IsMoving() {
		if s.hasBeyond(p, d) {
			return d
		}
		if s.hasBeyond(p, d.opposite()) {
			return d.opposite()
		}
		return DirectionIdle
	}
	best, bestDist, found := Floor{}, 0, false
	consider := func(f Floor) {
		if f.Equals(p) {
			return
		}
		dist := f.Distance(p)
		if !found || dist < bestDist || (dist == bestDist && f.Value() > best.Value()) {
			best, bestDist, found = f, dist, true
		}
	}
	for _, f := range s.car.sorted() {
		consider(f)
	}
	for _, h := range s.hall {
		consider(h.floor)
	}
	switch {
	case !found:
		return DirectionIdle
	case best.Value() > p.Value():
		return DirectionUp
	default:
		return DirectionDown
	}
}

// d 方向で p に差しかかった号機が、ここで扉を開けるべきか。開けるなら、扉を開けて
// いる間に約束する出発方向（その方向の呼びだけをこの停止で消化する）も返す。
//
//   - 同方向のホール呼び: 止まる。
//   - かご内の行先: 止まる。
//   - 逆方向のホール呼び: 先に用事が無いときだけ止まり、そこで折り返す。先に用事が
//     あるうちは通過し、戻りで拾う。
func (s stops) dueAt(p Floor, d Direction) (depart Direction, due bool) {
	if !d.IsMoving() {
		switch {
		case s.hasHall(p, DirectionUp):
			return DirectionUp, true
		case s.hasHall(p, DirectionDown):
			return DirectionDown, true
		case s.car.has(p):
			return s.heading(p, DirectionIdle), true
		}
		return DirectionIdle, false
	}
	if s.hasHall(p, d) {
		return d, true
	}
	if s.hasBeyond(p, d) {
		return d, s.car.has(p)
	}
	if s.hasHall(p, d.opposite()) {
		return d.opposite(), true
	}
	if s.car.has(p) {
		return s.heading(p, d), true
	}
	return DirectionIdle, false
}

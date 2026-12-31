package elevator

// 文字列値は API enum と一致させる。
type Direction string

const (
	DirectionUp   Direction = "up"
	DirectionDown Direction = "down"
	DirectionIdle Direction = "idle"
)

func (d Direction) IsMoving() bool {
	return d == DirectionUp || d == DirectionDown
}

// 進行中の方向にだけ意味がある。idle はそのまま返す。
func (d Direction) opposite() Direction {
	switch d {
	case DirectionUp:
		return DirectionDown
	case DirectionDown:
		return DirectionUp
	}
	return DirectionIdle
}

func (d Direction) IsValid() bool {
	switch d {
	case DirectionUp, DirectionDown, DirectionIdle:
		return true
	}
	return false
}

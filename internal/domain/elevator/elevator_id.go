package elevator

import "fmt"

type ElevatorID string

// ID はレスポンス・イベント・ログに毎 tick 載るので、長さを抑える。
const maxElevatorIDLength = 64

func NewElevatorID(s string) (ElevatorID, error) {
	if s == "" {
		return "", fmt.Errorf("%w: id is empty", ErrInvalidElevatorID)
	}
	if len(s) > maxElevatorIDLength {
		return "", fmt.Errorf("%w: id longer than %d bytes", ErrInvalidElevatorID, maxElevatorIDLength)
	}
	return ElevatorID(s), nil
}

func (id ElevatorID) String() string { return string(id) }

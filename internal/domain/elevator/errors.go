package elevator

import "errors"

// HTTP コードへのマッピングは interface/http 層が一元管理する。
var (
	ErrInvalidFloor             = errors.New("invalid floor")
	ErrInvalidElevatorID        = errors.New("invalid elevator id")
	ErrInvalidHallCallDirection = errors.New("invalid hall call direction")
	ErrInvalidDestinationFloor  = errors.New("invalid destination floor")
	ErrInvalidDirection         = errors.New("invalid direction")
	ErrInvalidDoorState         = errors.New("invalid door state")
	ErrInvalidOperationState    = errors.New("invalid operation state")
	ErrInvalidHallCallStatus    = errors.New("invalid hall call status")
	ErrElevatorNotFound         = errors.New("elevator not found")
	ErrElevatorAlreadyExists    = errors.New("elevator already exists")
	ErrTooManyElevators         = errors.New("too many elevators")
	ErrHallCallNotFound         = errors.New("hall call not found")
	ErrElevatorNotRunning       = errors.New("elevator is not running")
	ErrNoAvailableElevator      = errors.New("no available elevator")
	ErrInvalidBuildingSpec      = errors.New("invalid building spec")

	// Repository がまだ集約を持っていない状態。Find の契約の一部なのでポート宣言と
	// 同じ層に置く。実装パッケージ側の sentinel を上位層が参照すると、永続化実装を
	// 差し替えたときにマッピングがコンパイルの通る dangling になって気付けない。
	ErrBankNotInitialized = errors.New("elevator bank not initialized")
)

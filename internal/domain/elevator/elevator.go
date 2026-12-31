package elevator

import "fmt"

// 到着で扉を開けた tick の後、自動閉扉までに挟む dwell の tick 数。
// AdvanceOneTick は扉開きの tick → dwell の tick → 閉扉の tick の順に進む。
const doorDwellTicks = 1

// 集約境界をまたぐ判断（範囲検証・配車）は持たない。それは ElevatorBank の責務。
// 並行不可: 集約の利用側がアクセスを直列化する前提。
type Elevator struct {
	id             ElevatorID
	currentFloor   Floor
	direction      Direction
	doorState      DoorState
	operationState OperationState
	// かご内で押された行先だけを持つ。ホール呼びによる停止は持たない（route.go 参照）。
	carCalls floorSet
	// 停止要求が無く、自動帰還でホーム階へ回送している間だけ true。direction は
	// 動いている向きを示すが、回送中は誰も乗せていないので配車上は空き号機として扱う。
	returning bool
	// 「開」ボタンが押された後、明示的に「閉」が押されるまで true。
	// 真である間は AdvanceOneTick が move も自動閉扉もしない。
	holdOpen bool
	// 自動閉扉前に扉を開いたまま残す残り tick 数。到着・同階指定で扉が開くたびに
	// doorDwellTicks にリセットされる。0 になった次の tick で自動閉扉する。
	doorDwell int
	// 自動帰還用の「ホーム階」。停止要求が無く自動帰還オンで現在階と異なる時、
	// AdvanceOneTick がこの階へ向けて回送する。
	homeFloor Floor
	// true のとき空き状態で homeFloor に自動的に戻る。
	autoReturnEnabled bool
}

func NewElevator(id ElevatorID, initial Floor) *Elevator {
	return &Elevator{
		id:             id,
		currentFloor:   initial,
		direction:      DirectionIdle,
		doorState:      DoorStateClosed,
		operationState: OperationStateRunning,
		carCalls:       newFloorSet(),
		homeFloor:      initial,
	}
}

func (e *Elevator) ID() ElevatorID                 { return e.id }
func (e *Elevator) CurrentFloor() Floor            { return e.currentFloor }
func (e *Elevator) Direction() Direction           { return e.direction }
func (e *Elevator) DoorState() DoorState           { return e.doorState }
func (e *Elevator) OperationState() OperationState { return e.operationState }
func (e *Elevator) IsRunning() bool                { return e.operationState == OperationStateRunning }
func (e *Elevator) CarCalls() []Floor              { return e.carCalls.sorted() }
func (e *Elevator) IsReturningHome() bool          { return e.returning }
func (e *Elevator) HomeFloor() Floor               { return e.homeFloor }
func (e *Elevator) AutoReturnEnabled() bool        { return e.autoReturnEnabled }
func (e *Elevator) IsAtFloorWithDoorOpen(f Floor) bool {
	return e.currentFloor.Equals(f) && e.doorState == DoorStateOpen
}

// 開ボタン: 扉を開けて hold-open 状態へ移行する。明示的に CloseDoor が
// 呼ばれるまで AdvanceOneTick は move も自動閉扉もしない。
// hold-open の間は dwell カウントを使わないので 0 にしておく
// （閉ボタンで即時に閉じられるようにするため）。
func (e *Elevator) openDoor() {
	e.doorState = DoorStateOpen
	e.holdOpen = true
	e.doorDwell = 0
}

// 閉ボタン: hold-open を解除し扉を閉じる。次 tick から通常の運行に戻る。
// 残っていた dwell も即時消費したいので 0 にする。出発方向の約束は自動閉扉と同じく
// 決め直す。
func (e *Elevator) closeDoor(hall []hallStop) {
	e.doorState = DoorStateClosed
	e.holdOpen = false
	e.doorDwell = 0
	if e.IsRunning() {
		e.redecideDirection(hall)
	}
}

func (e *Elevator) HoldOpen() bool { return e.holdOpen }

// 「開」保持中は閉が押されるまで動かず、出発方向の約束も変わらない。その間に
// 応じられるのは、保持している階の、約束と同じ方向の呼びだけ。他階の呼びも、同じ階の
// 逆方向の呼びも、閉が押されるまで応じられない。
func (e *Elevator) isHeldUnableToAnswer(f Floor, d Direction) bool {
	if !e.holdOpen {
		return false
	}
	return !e.currentFloor.Equals(f) || !canServe(e.committedDirection(), d)
}

// 到着または同階指定で扉を開けるときの共通処理。dwell を doorDwellTicks に
// リセットすることで「開いた次の tick で即閉扉」を防ぐ。
func (e *Elevator) openDoorOnArrival() {
	e.doorState = DoorStateOpen
	e.doorDwell = doorDwellTicks
}

// 自動帰還の設定。homeFloor の範囲チェックは集約 (ElevatorBank) 側で行う前提。
func (e *Elevator) setHomeFloor(f Floor)        { e.homeFloor = f }
func (e *Elevator) setAutoReturnEnabled(b bool) { e.autoReturnEnabled = b }

// 応じる約束をしている方向。回送中は動いていても約束が無いので idle。
// 配車・停止判定・呼びの消化はすべてこちらを見る（direction を直接見ない）。
func (e *Elevator) committedDirection() Direction {
	if e.returning {
		return DirectionIdle
	}
	return e.direction
}

// 運転を止めると進行方向の約束も消える。残すと、止まっている号機が「上昇中」と
// 表示される。再開時は残っている停止要求から決め直す（idle のまま扉を開けて再開
// すると、上へ出るはずの停止で下の呼びまで受けてしまう）。
func (e *Elevator) setOperationState(s OperationState, hall []hallStop) {
	e.operationState = s
	if s != OperationStateRunning {
		e.direction = DirectionIdle
		e.returning = false
		return
	}
	e.redecideDirection(hall)
}

// 残っている停止要求から、次に向かう方向を決め直す。
func (e *Elevator) redecideDirection(hall []hallStop) {
	s := stops{car: e.carCalls, hall: hall}
	e.direction = s.heading(e.currentFloor, e.committedDirection())
	e.returning = false
}

// 行先 == 現在階のときは積まずに即座に開扉する。
// 範囲検証は集約 (ElevatorBank) 側で行う前提。
func (e *Elevator) pressCarButton(f Floor) error {
	if !e.IsRunning() {
		return fmt.Errorf("%w: elevator=%s state=%s", ErrElevatorNotRunning, e.id, e.operationState)
	}
	if e.currentFloor.Equals(f) {
		e.openDoorOnArrival()
		return nil
	}
	e.carCalls.add(f)
	return nil
}

// 割り当てられたホール呼びに、いま居る階でそのまま応じられるなら応じる。
// 応じた場合は出発方向を呼びの方向に確定する（扉が開いている間、同じ階の逆方向の
// 呼びまで飲み込まないようにするため）。逆方向に約束済みなら応じず、呼びは停止要求
// として残って戻りで拾われる。
func (e *Elevator) answerHallCallHere(f Floor, d Direction) bool {
	if !e.currentFloor.Equals(f) || !canServe(e.committedDirection(), d) {
		return false
	}
	e.openDoorOnArrival()
	e.direction = d
	e.returning = false
	return true
}

// 状態遷移は優先順に評価する:
//  1. running 以外なら何もしない
//  2. 「開」保持中: 扉を開けたまま動かない
//  3. 開扉中: dwell が残っていれば消費して待機。尽きていれば閉扉し、残りの停止要求
//     から次に向かう方向を決め直す
//  4. いまの階が停止対象なら扉を開ける
//  5. 停止要求が無い: 自動帰還オン & 非ホーム階ならホーム階へ 1 階回送、それ以外は idle
//  6. 次に向かう方向へ 1 階移動。着いた階が停止対象なら開扉（dwell リセット）
//
// hall は集約が導出した「この号機に割当済みのホール呼び」。
func (e *Elevator) advanceOneTick(hall []hallStop) {
	if e.operationState != OperationStateRunning {
		return
	}
	if e.holdOpen {
		e.doorState = DoorStateOpen
		return
	}
	s := stops{car: e.carCalls, hall: hall}
	if e.doorState == DoorStateOpen {
		if e.doorDwell > 0 {
			e.doorDwell--
			return
		}
		e.doorState = DoorStateClosed
		// 到着時に決めた出発方向は、扉が開いている間に行先が押されなければ空振りに
		// なる。残したまま閉めると、用事の無い方向へ約束し続けて逆方向の呼びを
		// 断ってしまうので、閉扉のたびに決め直す。
		e.redecideDirection(hall)
		return
	}
	if e.stopIfDue(s) {
		return
	}
	d := s.heading(e.currentFloor, e.committedDirection())
	if d == DirectionIdle {
		e.returnHome()
		return
	}
	e.returning = false
	e.move(d)
	e.stopIfDue(s)
}

func (e *Elevator) stopIfDue(s stops) bool {
	depart, due := s.dueAt(e.currentFloor, e.committedDirection())
	if !due {
		return false
	}
	e.carCalls.remove(e.currentFloor)
	e.openDoorOnArrival()
	e.direction = depart
	e.returning = false
	return true
}

func (e *Elevator) move(d Direction) {
	e.direction = d
	if d == DirectionUp {
		e.currentFloor = e.currentFloor.Above()
	} else {
		e.currentFloor = e.currentFloor.Below()
	}
}

// ホーム階は停止要求として積まず、用事が無い tick ごとに向かう先として導出する。
// 積んでしまうと、回送中にホーム階を変えたり自動帰還を切ったりしても古い階へ向かう。
func (e *Elevator) returnHome() {
	if !e.autoReturnEnabled || e.currentFloor.Equals(e.homeFloor) {
		e.direction = DirectionIdle
		e.returning = false
		return
	}
	if e.homeFloor.Value() > e.currentFloor.Value() {
		e.move(DirectionUp)
	} else {
		e.move(DirectionDown)
	}
	e.returning = true
	if e.currentFloor.Equals(e.homeFloor) {
		e.openDoorOnArrival()
		e.direction = DirectionIdle
		e.returning = false
	}
}

func (e *Elevator) VisibleStatusFrom(viewer Floor) VisibleElevatorStatus {
	if e.operationState != OperationStateRunning {
		return VisibleStatusUnavailable
	}
	if e.currentFloor.Equals(viewer) && e.doorState == DoorStateOpen {
		return VisibleStatusArrived
	}
	if e.direction == DirectionUp && e.currentFloor.Value() < viewer.Value() {
		return VisibleStatusApproaching
	}
	if e.direction == DirectionDown && e.currentFloor.Value() > viewer.Value() {
		return VisibleStatusApproaching
	}
	if e.currentFloor.Equals(viewer) {
		return VisibleStatusPassing
	}
	return VisibleStatusAway
}

package elevator

import (
	"fmt"
	"sort"
	"time"
)

// 完了済み（served / canceled）の HallCall を履歴として残す件数の上限。
// 完了済みを消さないと、tick ごとの全件走査とメモリが稼働時間に比例して増え続ける。
// 履歴は GET /hall-calls の参照用でしかなく、運行判断には使わないので古い順に捨ててよい。
const maxCompletedHallCalls = 100

// 集約全体の不変条件:
//   - 階・方向は BuildingSpec を満たす
//   - (floor, direction) ごとに active な HallCall は最大 1 つ
//   - HallCall は running な elevator にのみ割り当てる。受付時に割当先が無ければ登録自体を行わない
//   - 登録後に割当先が非 running になった HallCall は tick で振り直す（不可なら waiting で保持）
//   - assignedElevatorID は当バンクに存在する elevator を指す
//
// 並行不可: usecase.Locker による直列化が前提。
type ElevatorBank struct {
	spec      BuildingSpec
	elevators map[ElevatorID]*Elevator
	hallCalls map[HallCallID]*HallCall
	policy    DispatchPolicy
	// drain されるまで集約内に溜まる。タイムスタンプは付かない（usecase 層で付与）。
	events []DomainEvent
}

func (b *ElevatorBank) emit(e DomainEvent) {
	b.events = append(b.events, e)
}

// DrainEvents は呼び出しごとに溜まっていたイベントを返し、内部バッファを空にする。
// 同じイベントは二度返さない。
func (b *ElevatorBank) DrainEvents() []DomainEvent {
	if len(b.events) == 0 {
		return nil
	}
	out := b.events
	b.events = nil
	return out
}

// policy が nil のときは NearestAvailableElevatorPolicy を採用する（通常運用のデフォルト）。
func NewElevatorBank(spec BuildingSpec, policy DispatchPolicy) *ElevatorBank {
	if policy == nil {
		policy = NewNearestAvailableElevatorPolicy()
	}
	return &ElevatorBank{
		spec:      spec,
		elevators: map[ElevatorID]*Elevator{},
		hallCalls: map[HallCallID]*HallCall{},
		policy:    policy,
	}
}

func (b *ElevatorBank) Spec() BuildingSpec { return b.spec }

func (b *ElevatorBank) AddElevator(id ElevatorID, initial Floor) (*Elevator, error) {
	if !b.spec.Contains(initial) {
		return nil, fmt.Errorf("%w: initial floor %d outside [%d, %d]",
			ErrInvalidFloor, initial.Value(), b.spec.Min().Value(), b.spec.Max().Value())
	}
	if _, exists := b.elevators[id]; exists {
		return nil, fmt.Errorf("%w: %s", ErrElevatorAlreadyExists, id)
	}
	if len(b.elevators) >= MaxElevators {
		return nil, fmt.Errorf("%w: limit %d", ErrTooManyElevators, MaxElevators)
	}
	e := NewElevator(id, initial)
	b.elevators[id] = e
	return e, nil
}

func (b *ElevatorBank) Elevator(id ElevatorID) (*Elevator, bool) {
	e, ok := b.elevators[id]
	return e, ok
}

// ID 昇順で返す（ログ・テストで順序が安定する）。
func (b *ElevatorBank) Elevators() []*Elevator {
	return b.sortedElevators()
}

// ID 昇順で返す（ログ・テストで順序が安定する）。
func (b *ElevatorBank) HallCalls() []*HallCall {
	out := make([]*HallCall, 0, len(b.hallCalls))
	for _, c := range b.hallCalls {
		out = append(out, c)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].ID() < out[j].ID() })
	return out
}

// 動作:
//   - active な (floor, direction) があれば既存を created=false で返す（冪等）
//   - 配車失敗時は call を登録しない（無副作用）
//   - 成功時のみ assigned 状態で登録し created=true。号機がその階に居てすぐ応じ
//     られるときは、その場で served まで進める
//
// id, createdAt はドメインを ID 生成・clock から切り離すため呼び出し側から渡す。
func (b *ElevatorBank) PressHallButton(
	id HallCallID,
	floor Floor,
	direction Direction,
	createdAt time.Time,
) (call *HallCall, created bool, err error) {
	if !b.spec.Contains(floor) {
		return nil, false, fmt.Errorf("%w: floor=%d outside [%d, %d]",
			ErrInvalidFloor, floor.Value(), b.spec.Min().Value(), b.spec.Max().Value())
	}
	if !b.spec.CanCall(floor, direction) {
		return nil, false, fmt.Errorf("%w: floor=%d direction=%s",
			ErrInvalidHallCallDirection, floor.Value(), direction)
	}

	if existing := b.findActiveHallCall(floor, direction); existing != nil {
		return existing, false, nil
	}

	newCall, err := NewHallCall(id, floor, direction, createdAt)
	if err != nil {
		return nil, false, err
	}
	candidate, err := b.policy.SelectElevator(newCall, b.dispatchCandidates(floor, direction))
	if err != nil {
		return nil, false, err
	}
	served, err := b.assign(newCall, candidate)
	if err != nil {
		return nil, false, err
	}
	b.hallCalls[id] = newCall
	b.emit(HallCallRequested{CallID: id, Floor: floor, Direction: direction, ElevatorID: candidate.ID()})
	if served {
		b.emit(HallCallServed{CallID: id, Floor: floor, ElevatorID: candidate.ID()})
	}
	return newCall, true, nil
}

// 呼びを号機に割り当てる。号機がその階に居てすぐ応じられるなら、その場で served に
// する（次の tick まで待つと、扉が閉まりかけの号機を取りこぼす）。
// 失敗時は何も書き換えない。
func (b *ElevatorBank) assign(c *HallCall, e *Elevator) (served bool, err error) {
	if !e.IsRunning() {
		// policy は外から差し替えられるので、集約の不変条件はここで守る。
		return false, fmt.Errorf("%w: elevator=%s state=%s", ErrElevatorNotRunning, e.ID(), e.OperationState())
	}
	if err := c.assignTo(e.ID()); err != nil {
		return false, err
	}
	if e.answerHallCallHere(c.Floor(), c.Direction()) {
		c.markServed()
		return true, nil
	}
	return false, nil
}

// 号機に割当済みのホール呼び。号機の停止要求のうちホール呼びの分はここから導出する。
func (b *ElevatorBank) hallStopsOf(eid ElevatorID) []hallStop {
	var out []hallStop
	for _, c := range b.HallCalls() {
		if c.Status() != HallCallStatusAssigned {
			continue
		}
		if assigned := c.AssignedElevatorID(); assigned != nil && *assigned == eid {
			out = append(out, hallStop{floor: c.Floor(), direction: c.Direction()})
		}
	}
	return out
}

// 同階で逆方向の呼びを既に背負っている号機を候補から外す。「上ボタンで開いた
// 号機が続けて下ボタンも飲み込む」のを防ぐ核となるフィルタ。除外条件は 2 つ:
//
//  1. その号機に同階の逆方向 active call が既にアサインされている
//     （未到着時の重複アサイン防止）
//  2. 扉開きで逆方向に出発を約束している
//
// 候補が空になった場合は ErrNoAvailableElevator を policy が返す（1 号機運用で
// 同時押しした場合の 2 回目は 409 になるが、扉が閉じれば約束が決め直されて
// 再度受け入れ可能になる）。
//
// 「開」保持で他階に留まっている号機は後回しにする。閉が押されるまで動かないので、
// 動ける号機が他に居るのにそちらへ割り当てると呼びが応答されないまま張り付く。
// 動ける号機が 1 台も無いときだけ候補に戻す（受付を 409 にせず、閉を待たせる）。
func (b *ElevatorBank) dispatchCandidates(floor Floor, direction Direction) []*Elevator {
	all := b.sortedElevators()
	out := make([]*Elevator, 0, len(all))
	var held []*Elevator
	canRespondNow := false
	for _, e := range all {
		if b.hasOppositeAssignment(e.ID(), floor, direction) {
			continue
		}
		if e.IsAtFloorWithDoorOpen(floor) && !canServe(e.committedDirection(), direction) {
			continue
		}
		if e.isHeldUnableToAnswer(floor, direction) {
			held = append(held, e)
			continue
		}
		if e.IsRunning() {
			canRespondNow = true
		}
		out = append(out, e)
	}
	if !canRespondNow {
		out = append(out, held...)
	}
	return out
}

func (b *ElevatorBank) hasOppositeAssignment(eid ElevatorID, floor Floor, direction Direction) bool {
	for _, c := range b.hallCalls {
		if !c.IsActive() || c.Direction() == direction || !c.Floor().Equals(floor) {
			continue
		}
		assigned := c.AssignedElevatorID()
		if assigned != nil && *assigned == eid {
			return true
		}
	}
	return false
}

// 号機が約束している方向で、その方向の呼びに応じられるか。
// idle はまだ約束が無いので両方向とも取れる。
func canServe(elevatorDir, callDir Direction) bool {
	return elevatorDir == DirectionIdle || elevatorDir == callDir
}

// 管理 API 用の部分更新。指定されたフィールドのみ更新する。
// 検証エラー時は何も書き換えない（部分適用なし）。
//
// 注意: 扉開き中の号機に Direction=idle を書き戻すと、dispatchCandidates の
// 「扉開きで逆方向にコミット中の号機を除外」フィルタが効かなくなり、同階の
// 逆方向 hall call を即時 serve してしまう。デバッグ目的の操作に限ること。
type ElevatorPatch struct {
	CurrentFloor      *Floor
	Direction         *Direction
	DoorState         *DoorState
	OperationState    *OperationState
	HomeFloor         *Floor
	AutoReturnEnabled *bool
}

func (b *ElevatorBank) PatchElevator(id ElevatorID, p ElevatorPatch) (*Elevator, error) {
	e, ok := b.elevators[id]
	if !ok {
		return nil, fmt.Errorf("%w: %s", ErrElevatorNotFound, id)
	}
	if p.CurrentFloor != nil && !b.spec.Contains(*p.CurrentFloor) {
		return nil, fmt.Errorf("%w: floor=%d outside [%d, %d]",
			ErrInvalidFloor, p.CurrentFloor.Value(), b.spec.Min().Value(), b.spec.Max().Value())
	}
	if p.HomeFloor != nil && !b.spec.Contains(*p.HomeFloor) {
		return nil, fmt.Errorf("%w: home floor=%d outside [%d, %d]",
			ErrInvalidFloor, p.HomeFloor.Value(), b.spec.Min().Value(), b.spec.Max().Value())
	}
	if p.Direction != nil && !p.Direction.IsValid() {
		return nil, fmt.Errorf("%w: %q", ErrInvalidDirection, *p.Direction)
	}
	if p.DoorState != nil && !p.DoorState.IsValid() {
		return nil, fmt.Errorf("%w: %q", ErrInvalidDoorState, *p.DoorState)
	}
	if p.OperationState != nil && !p.OperationState.IsValid() {
		return nil, fmt.Errorf("%w: %q", ErrInvalidOperationState, *p.OperationState)
	}
	prevState := e.OperationState()
	if p.CurrentFloor != nil {
		e.currentFloor = *p.CurrentFloor
	}
	// 扉は doorState だけを書き換えない。「開」保持や dwell と食い違うと、閉じたはずの
	// 扉が次の tick で開き直す。閉は「閉」ボタン、開は到着時の開扉と同じ遷移を通す。
	// 閉扉は方向を決め直すので、明示された Direction より先に適用する。
	if p.DoorState != nil {
		if *p.DoorState == DoorStateOpen {
			e.openDoorOnArrival()
		} else {
			e.closeDoor(b.hallStopsOf(id))
		}
	}
	if p.Direction != nil {
		e.direction = *p.Direction
		// 回送中の印を残すと、書き込んだ方向が約束として扱われない。
		e.returning = false
	}
	if p.OperationState != nil && *p.OperationState != prevState {
		e.setOperationState(*p.OperationState, b.hallStopsOf(id))
		b.emit(ElevatorStateChanged{ElevatorID: id, From: prevState, To: *p.OperationState})
	}
	if p.HomeFloor != nil {
		e.setHomeFloor(*p.HomeFloor)
	}
	if p.AutoReturnEnabled != nil {
		e.setAutoReturnEnabled(*p.AutoReturnEnabled)
	}
	return e, nil
}

// 「開」ボタン: 扉を開けて hold-open 状態へ。
func (b *ElevatorBank) OpenDoor(eid ElevatorID) (*Elevator, error) {
	e, ok := b.elevators[eid]
	if !ok {
		return nil, fmt.Errorf("%w: %s", ErrElevatorNotFound, eid)
	}
	e.openDoor()
	return e, nil
}

// 「閉」ボタン: hold-open を解除し扉を閉じる。
func (b *ElevatorBank) CloseDoor(eid ElevatorID) (*Elevator, error) {
	e, ok := b.elevators[eid]
	if !ok {
		return nil, fmt.Errorf("%w: %s", ErrElevatorNotFound, eid)
	}
	e.closeDoor(b.hallStopsOf(eid))
	return e, nil
}

// 既存 hall call をキャンセル状態に遷移させる。
// 号機の停止要求は割当済みの呼びから導出するので、取り消した時点で担当号機は
// その階へ向かわなくなる。
func (b *ElevatorBank) CancelHallCall(id HallCallID) error {
	c, ok := b.hallCalls[id]
	if !ok {
		return fmt.Errorf("%w: %s", ErrHallCallNotFound, id)
	}
	if c.cancel() {
		b.emit(HallCallCanceled{CallID: id, Floor: c.Floor(), Direction: c.Direction()})
	}
	return nil
}

func (b *ElevatorBank) PressCarButton(eid ElevatorID, dest Floor) error {
	e, ok := b.elevators[eid]
	if !ok {
		return fmt.Errorf("%w: %s", ErrElevatorNotFound, eid)
	}
	if !b.spec.Contains(dest) {
		return fmt.Errorf("%w: floor=%d outside [%d, %d]",
			ErrInvalidDestinationFloor, dest.Value(), b.spec.Min().Value(), b.spec.Max().Value())
	}
	if err := e.pressCarButton(dest); err != nil {
		return err
	}
	b.emit(CarCallRequested{ElevatorID: eid, Floor: dest})
	return nil
}

// 各号機を進めた後、扉を開けている階の assigned な hall call を served にする。
// 進行と served 判定を別段階に分けることで多重遷移を避ける。
func (b *ElevatorBank) AdvanceOneTick() {
	// 号機を進める前に振り直す。この tick 中に新しい割当先が動き出せるようにするため。
	b.reassignHallCalls()
	// tick 内で扉が open に遷移した号機を arrived として記録。
	for _, e := range b.sortedElevators() {
		prevDoor := e.DoorState()
		e.advanceOneTick(b.hallStopsOf(e.ID()))
		if prevDoor != DoorStateOpen && e.DoorState() == DoorStateOpen {
			b.emit(ElevatorArrived{ElevatorID: e.ID(), Floor: e.CurrentFloor()})
		}
	}
	for _, c := range b.HallCalls() {
		if c.Status() != HallCallStatusAssigned {
			continue
		}
		eid := c.AssignedElevatorID()
		if eid == nil {
			continue
		}
		e, ok := b.elevators[*eid]
		if !ok {
			continue
		}
		// 扉が開いていても、号機が約束した出発方向と逆の呼びは消化しない。呼びは
		// 停止要求として残り、号機が折り返して戻ったときに消化される。
		if e.IsAtFloorWithDoorOpen(c.Floor()) && e.answerHallCallHere(c.Floor(), c.Direction()) {
			c.markServed()
			b.emit(HallCallServed{CallID: c.ID(), Floor: c.Floor(), ElevatorID: *eid})
		}
	}
	b.pruneCompletedHallCalls()
}

// 受付の古い順。同時刻は ID 昇順で決定論にする。
func olderHallCall(a, b *HallCall) bool {
	if !a.CreatedAt().Equal(b.CreatedAt()) {
		return a.CreatedAt().Before(b.CreatedAt())
	}
	return a.ID() < b.ID()
}

// 完了済みの呼びを新しい順に maxCompletedHallCalls 件だけ残す。active な呼びは対象外
// （何件あっても消さない）。同時刻は ID 昇順で決定論にする。
func (b *ElevatorBank) pruneCompletedHallCalls() {
	completed := make([]*HallCall, 0, len(b.hallCalls))
	for _, c := range b.hallCalls {
		if !c.IsActive() {
			completed = append(completed, c)
		}
	}
	if len(completed) <= maxCompletedHallCalls {
		return
	}
	sort.Slice(completed, func(i, j int) bool { return olderHallCall(completed[i], completed[j]) })
	for _, c := range completed[:len(completed)-maxCompletedHallCalls] {
		delete(b.hallCalls, c.ID())
	}
}

// 割当先が応答できなくなった呼び（非 running、または「開」保持でその呼びに応じられない）を
// 他号機へ振り直す。実機の群管理は号機が休止すると抱えていた呼びを他号機へ再配車する
// ため、動かない号機に呼びが張り付いて永久に応答されない状態を避ける。受け入れられる
// 号機が無い間は waiting で保持し、次 tick 以降に再試行する（呼び自体は消さない =
// ホールボタンは点灯し続ける）。
//
// 元の担当号機は、割当が外れた時点でその階へ向かう理由を失う（かご内で同じ階が
// 押されていれば、その行先としては残る）。
//
// 古い呼びから順に振り直す。ID 順（UUID）だと、長く待っている呼びより後から押された
// 呼びが先に号機を取ることがある。
func (b *ElevatorBank) reassignHallCalls() {
	calls := b.HallCalls()
	sort.SliceStable(calls, func(i, j int) bool { return olderHallCall(calls[i], calls[j]) })
	for _, c := range calls {
		if !c.IsActive() || b.assigneeCanRespond(c) {
			continue
		}
		candidate, err := b.policy.SelectElevator(c, b.dispatchCandidates(c.Floor(), c.Direction()))
		if err != nil {
			// 候補ゼロ。assigned → waiting の遷移が起きたときだけ通知する
			// （waiting のまま滞留している呼びで毎 tick イベントを出さない）。
			if c.unassign() {
				b.emit(HallCallReassigned{CallID: c.ID(), Floor: c.Floor(), Direction: c.Direction()})
			}
			continue
		}
		if cur := c.AssignedElevatorID(); cur != nil && *cur == candidate.ID() {
			// 動ける号機が他に無く、保持中の現担当がそのまま選ばれた。割当は変わらない
			// ので何もしない（毎 tick の reassigned イベント連打を避ける）。
			continue
		}
		served, err := b.assign(c, candidate)
		if err != nil {
			// 防御的: active な呼びと、policy が返す running の号機なので通常は失敗しない。
			continue
		}
		b.emit(HallCallReassigned{
			CallID:     c.ID(),
			Floor:      c.Floor(),
			Direction:  c.Direction(),
			ElevatorID: candidate.ID(),
		})
		if served {
			b.emit(HallCallServed{CallID: c.ID(), Floor: c.Floor(), ElevatorID: candidate.ID()})
		}
	}
}

func (b *ElevatorBank) assigneeCanRespond(c *HallCall) bool {
	eid := c.AssignedElevatorID()
	if eid == nil {
		return false
	}
	e, ok := b.elevators[*eid]
	return ok && e.IsRunning() && !e.isHeldUnableToAnswer(c.Floor(), c.Direction())
}

func (b *ElevatorBank) VisibleElevatorsFrom(viewer Floor) ([]VisibleElevator, error) {
	if !b.spec.Contains(viewer) {
		return nil, fmt.Errorf("%w: floor=%d outside [%d, %d]",
			ErrInvalidFloor, viewer.Value(), b.spec.Min().Value(), b.spec.Max().Value())
	}
	out := make([]VisibleElevator, 0, len(b.elevators))
	for _, e := range b.sortedElevators() {
		out = append(out, VisibleElevator{
			ElevatorID:     e.ID(),
			CurrentFloor:   e.CurrentFloor(),
			Direction:      e.Direction(),
			DoorState:      e.DoorState(),
			OperationState: e.OperationState(),
			VisibleStatus:  e.VisibleStatusFrom(viewer),
		})
	}
	return out, nil
}

func (b *ElevatorBank) findActiveHallCall(floor Floor, direction Direction) *HallCall {
	for _, c := range b.hallCalls {
		if c.IsActive() && c.Floor().Equals(floor) && c.Direction() == direction {
			return c
		}
	}
	return nil
}

func (b *ElevatorBank) sortedElevators() []*Elevator {
	out := make([]*Elevator, 0, len(b.elevators))
	for _, e := range b.elevators {
		out = append(out, e)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].ID() < out[j].ID() })
	return out
}

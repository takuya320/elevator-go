package elevator

import (
	"errors"
	"math/rand/v2"
	"testing"

	"github.com/google/go-cmp/cmp"
)

// 号機 id が扉を開けた階を、開けた順に返す。
func doorOpenings(bank *ElevatorBank, id ElevatorID, ticks int) []int {
	e, _ := bank.Elevator(id)
	opened := []int{}
	for range ticks {
		prev := e.DoorState()
		bank.AdvanceOneTick()
		if prev != DoorStateOpen && e.DoorState() == DoorStateOpen {
			opened = append(opened, e.CurrentFloor().Value())
		}
	}
	return opened
}

func mustPressHall(t *testing.T, bank *ElevatorBank, id string, floor int, d Direction) *HallCall {
	t.Helper()
	c, _, err := bank.PressHallButton(HallCallID(id), NewFloor(floor), d, fixedClock(new(int)))
	if err != nil {
		t.Fatalf("PressHallButton(%d,%s): %v", floor, d, err)
	}
	return c
}

func mustPressCar(t *testing.T, bank *ElevatorBank, id ElevatorID, floor int) {
	t.Helper()
	if err := bank.PressCarButton(id, NewFloor(floor)); err != nil {
		t.Fatalf("PressCarButton(%d): %v", floor, err)
	}
}

// 取り消した呼びの階へは向かわない。
func TestBank_CanceledHallCall_ElevatorDoesNotVisit(t *testing.T) {
	bank := mkBank(t, 1, 10, elevSpec{"ev-1", 3})
	mustPressHall(t, bank, "c1", 6, DirectionUp)
	bank.AdvanceOneTick() // 4F まで進んだところで取り消す
	if err := bank.CancelHallCall("c1"); err != nil {
		t.Fatalf("CancelHallCall: %v", err)
	}

	opened := doorOpenings(bank, "ev-1", 6)

	ev, _ := bank.Elevator("ev-1")
	type state struct {
		Opened    []int
		Floor     int
		Direction Direction
	}
	want := state{Opened: []int{}, Floor: 4, Direction: DirectionIdle}
	got := state{Opened: opened, Floor: ev.CurrentFloor().Value(), Direction: ev.Direction()}
	if diff := cmp.Diff(want, got); diff != "" {
		t.Errorf("after cancel mismatch (-want +got):\n%s", diff)
	}
}

// 上昇中の号機は、途中の階の「下」呼びでは止まらない。先の用事を済ませて折り返して
// から拾う（下へ行きたい人を上行きに乗せない）。
func TestBank_OppositeDirectionHallCall_ServedOnTheWayBack(t *testing.T) {
	bank := mkBank(t, 1, 10, elevSpec{"ev-1", 3})
	mustPressCar(t, bank, "ev-1", 9)
	bank.AdvanceOneTick() // 4F, 上昇中
	down := mustPressHall(t, bank, "c1", 6, DirectionDown)

	// 4→9 は 5 tick。6F を通過する時点ではまだ消化しない。
	opened := doorOpenings(bank, "ev-1", 5)
	if diff := cmp.Diff([]int{9}, opened); diff != "" {
		t.Fatalf("stops on the way up mismatch (-want +got):\n%s", diff)
	}
	if down.Status() != HallCallStatusAssigned {
		t.Fatalf("6F down status at 9F = %s want assigned", down.Status())
	}

	opened = doorOpenings(bank, "ev-1", 6)
	ev, _ := bank.Elevator("ev-1")
	type state struct {
		Opened    []int
		Status    HallCallStatus
		Direction Direction
	}
	want := state{Opened: []int{6}, Status: HallCallStatusServed, Direction: DirectionDown}
	got := state{Opened: opened, Status: down.Status(), Direction: ev.Direction()}
	if diff := cmp.Diff(want, got); diff != "" {
		t.Errorf("way back mismatch (-want +got):\n%s", diff)
	}
}

// 最も先にある逆方向の呼びは折り返し点として迎えに行く。手前の逆方向呼びは戻りで拾う。
func TestBank_OppositeDirectionHallCalls_FarthestFirst(t *testing.T) {
	bank := mkBank(t, 1, 10, elevSpec{"ev-1", 2})
	mustPressHall(t, bank, "c1", 5, DirectionDown)
	mustPressHall(t, bank, "c2", 8, DirectionDown)

	opened := doorOpenings(bank, "ev-1", 14)
	if diff := cmp.Diff([]int{8, 5}, opened); diff != "" {
		t.Errorf("visit order mismatch (-want +got):\n%s", diff)
	}
}

// 着いた階で折り返すなら、出発方向はその時点で反転する。同じ階の呼びは、これから
// 向かう方向のものだけをその場で受ける。
func TestBank_Turnaround_CommitsToNextDirectionOnArrival(t *testing.T) {
	bank := mkBank(t, 1, 10, elevSpec{"ev-1", 3})
	mustPressCar(t, bank, "ev-1", 5)
	mustPressCar(t, bank, "ev-1", 1)
	bank.AdvanceOneTick()
	bank.AdvanceOneTick() // 5F 到着。残りは 1F だけ

	ev, _ := bank.Elevator("ev-1")
	if ev.Direction() != DirectionDown {
		t.Fatalf("direction at turnaround = %s want down", ev.Direction())
	}
	down := mustPressHall(t, bank, "c-down", 5, DirectionDown)
	_, _, upErr := bank.PressHallButton("c-up", NewFloor(5), DirectionUp, fixedClock(new(int)))

	type result struct {
		Down      HallCallStatus
		UpRefused bool
	}
	want := result{Down: HallCallStatusServed, UpRefused: true}
	got := result{Down: down.Status(), UpRefused: errors.Is(upErr, ErrNoAvailableElevator)}
	if diff := cmp.Diff(want, got); diff != "" {
		t.Errorf("turnaround mismatch (-want +got):\n%s", diff)
	}
}

// 出発方向を約束して扉を開けたが行先が押されなかった場合、閉扉で約束を解く。
func TestBank_UnusedDepartureCommitment_ReleasedOnDoorClose(t *testing.T) {
	bank := mkBank(t, 1, 10, elevSpec{"ev-1", 3})
	mustPressHall(t, bank, "c1", 5, DirectionUp)
	mustPressCar(t, bank, "ev-1", 1) // 5F と同距離。同距離は上を先に回る
	doorOpenings(bank, "ev-1", 2)    // 5F 到着。上の呼びに応じたので出発方向は up

	ev, _ := bank.Elevator("ev-1")
	if ev.Direction() != DirectionUp {
		t.Fatalf("direction while serving up call = %s want up", ev.Direction())
	}
	bank.AdvanceOneTick() // dwell
	bank.AdvanceOneTick() // 閉扉。上には用事が無いので下（1F）へ向き直る
	if ev.Direction() != DirectionDown {
		t.Errorf("direction after close = %s want down", ev.Direction())
	}
}

// 再割当で外れた呼びの階へ、元の担当は再開後も向かわない。
func TestBank_Reassignment_FormerAssigneeDropsTheStop(t *testing.T) {
	bank := mkBank(t, 1, 10, elevSpec{"ev-1", 1}, elevSpec{"ev-2", 10})
	call := mustPressHall(t, bank, "c1", 4, DirectionUp)

	stopped, running := OperationStateStopped, OperationStateRunning
	if _, err := bank.PatchElevator("ev-1", ElevatorPatch{OperationState: &stopped}); err != nil {
		t.Fatalf("stop: %v", err)
	}
	bank.AdvanceOneTick() // ev-2 に振り直し
	if _, err := bank.PatchElevator("ev-1", ElevatorPatch{OperationState: &running}); err != nil {
		t.Fatalf("resume: %v", err)
	}

	opened := doorOpenings(bank, "ev-1", 10)
	ev1, _ := bank.Elevator("ev-1")
	type state struct {
		Ev1Opened []int
		Ev1Floor  int
		Assignee  string
		Status    HallCallStatus
	}
	want := state{Ev1Opened: []int{}, Ev1Floor: 1, Assignee: "ev-2", Status: HallCallStatusServed}
	got := state{
		Ev1Opened: opened, Ev1Floor: ev1.CurrentFloor().Value(),
		Assignee: string(*call.AssignedElevatorID()), Status: call.Status(),
	}
	if diff := cmp.Diff(want, got); diff != "" {
		t.Errorf("after reassignment mismatch (-want +got):\n%s", diff)
	}
}

// 走行中に止めた号機は進行方向を持ち続けない。かご内の行先は残り、再開すると向かう。
func TestBank_StoppingClearsDirectionButKeepsCarCalls(t *testing.T) {
	bank := mkBank(t, 1, 10, elevSpec{"ev-1", 3})
	mustPressCar(t, bank, "ev-1", 7)
	bank.AdvanceOneTick()

	stopped, running := OperationStateStopped, OperationStateRunning
	ev, err := bank.PatchElevator("ev-1", ElevatorPatch{OperationState: &stopped})
	if err != nil {
		t.Fatalf("stop: %v", err)
	}
	type state struct {
		Direction Direction
		CarCalls  []int
	}
	want := state{Direction: DirectionIdle, CarCalls: []int{7}}
	got := state{Direction: ev.Direction(), CarCalls: floorsToInts(ev.CarCalls())}
	if diff := cmp.Diff(want, got); diff != "" {
		t.Errorf("stopped state mismatch (-want +got):\n%s", diff)
	}

	if _, err := bank.PatchElevator("ev-1", ElevatorPatch{OperationState: &running}); err != nil {
		t.Fatalf("resume: %v", err)
	}
	if diff := cmp.Diff([]int{7}, doorOpenings(bank, "ev-1", 3)); diff != "" {
		t.Errorf("after resume mismatch (-want +got):\n%s", diff)
	}
}

// ホール呼びの階は「かご内の行先」には現れない（押していないボタンを点けない）。
func TestBank_HallCallFloorIsNotACarCall(t *testing.T) {
	bank := mkBank(t, 1, 10, elevSpec{"ev-1", 1})
	mustPressHall(t, bank, "c1", 6, DirectionUp)
	mustPressCar(t, bank, "ev-1", 4)

	ev, _ := bank.Elevator("ev-1")
	if diff := cmp.Diff([]int{4}, floorsToInts(ev.CarCalls())); diff != "" {
		t.Errorf("CarCalls mismatch (-want +got):\n%s", diff)
	}
}

func TestBank_AutoReturn(t *testing.T) {
	enable := func(t *testing.T, bank *ElevatorBank, home int) {
		t.Helper()
		on, h := true, NewFloor(home)
		if _, err := bank.PatchElevator("ev-1", ElevatorPatch{HomeFloor: &h, AutoReturnEnabled: &on}); err != nil {
			t.Fatalf("enable auto-return: %v", err)
		}
	}

	t.Run("changing home mid-return heads to the new home", func(t *testing.T) {
		bank := mkBank(t, 1, 10, elevSpec{"ev-1", 5})
		enable(t, bank, 1)
		bank.AdvanceOneTick() // 4F、1F へ回送中
		h := NewFloor(7)
		if _, err := bank.PatchElevator("ev-1", ElevatorPatch{HomeFloor: &h}); err != nil {
			t.Fatalf("change home: %v", err)
		}
		if diff := cmp.Diff([]int{7}, doorOpenings(bank, "ev-1", 6)); diff != "" {
			t.Errorf("door openings mismatch (-want +got):\n%s", diff)
		}
	})

	t.Run("disabling mid-return stops where it is", func(t *testing.T) {
		bank := mkBank(t, 1, 10, elevSpec{"ev-1", 5})
		enable(t, bank, 1)
		bank.AdvanceOneTick()
		off := false
		if _, err := bank.PatchElevator("ev-1", ElevatorPatch{AutoReturnEnabled: &off}); err != nil {
			t.Fatalf("disable: %v", err)
		}
		opened := doorOpenings(bank, "ev-1", 5)
		ev, _ := bank.Elevator("ev-1")
		type state struct {
			Opened    []int
			Floor     int
			Direction Direction
		}
		want := state{Opened: []int{}, Floor: 4, Direction: DirectionIdle}
		got := state{Opened: opened, Floor: ev.CurrentFloor().Value(), Direction: ev.Direction()}
		if diff := cmp.Diff(want, got); diff != "" {
			t.Errorf("after disable mismatch (-want +got):\n%s", diff)
		}
	})

	// 回送中の号機は誰も乗せていないので、逆方向の呼びでも近ければ引き受ける。
	t.Run("returning elevator is dispatched like an idle one", func(t *testing.T) {
		bank := mkBank(t, 1, 10, elevSpec{"ev-1", 9}, elevSpec{"ev-2", 2})
		enable(t, bank, 1)
		bank.AdvanceOneTick() // ev-1: 8F、下へ回送中
		call := mustPressHall(t, bank, "c1", 9, DirectionUp)
		if got := string(*call.AssignedElevatorID()); got != "ev-1" {
			t.Fatalf("assignee = %s want ev-1", got)
		}
		bank.AdvanceOneTick()
		if call.Status() != HallCallStatusServed {
			t.Errorf("status = %s want served", call.Status())
		}
	})
}

// 乱数で操作（呼び・行先・扉の開閉・停止と再開・取消）を続けても、やめれば全ての
// 呼びと行先が消化される（どの号機も
// 行き先を失って固まらない）。あわせて、呼びを消化した号機は必ずその呼びの方向へ
// 出発を約束していることを確かめる。seed 固定なので決定論。
func TestBank_RandomTraffic_EventuallyServesEverything(t *testing.T) {
	const (
		minFloor, maxFloor = -1, 12
		pressTicks         = 300
		drainTicks         = 120
	)
	ids := []ElevatorID{"ev-1", "ev-2", "ev-3"}
	for seed := uint64(1); seed <= 20; seed++ {
		rng := rand.New(rand.NewPCG(seed, seed))
		bank := mkBank(t, minFloor, maxFloor, elevSpec{"ev-1", 1}, elevSpec{"ev-2", 6}, elevSpec{"ev-3", 12})
		on, home := true, NewFloor(1)
		if _, err := bank.PatchElevator("ev-3", ElevatorPatch{HomeFloor: &home, AutoReturnEnabled: &on}); err != nil {
			t.Fatalf("seed %d: enable auto-return: %v", seed, err)
		}
		randFloor := func() Floor { return NewFloor(minFloor + rng.IntN(maxFloor-minFloor+1)) }
		cid, clock := 0, 0
		setState := func(eid ElevatorID, s OperationState) {
			if _, err := bank.PatchElevator(eid, ElevatorPatch{OperationState: &s}); err != nil {
				t.Fatalf("seed %d: set %s %s: %v", seed, eid, s, err)
			}
		}

		checkServed := func() {
			for _, ev := range bank.DrainEvents() {
				served, ok := ev.(HallCallServed)
				if !ok {
					continue
				}
				e, _ := bank.Elevator(served.ElevatorID)
				var call *HallCall
				for _, c := range bank.HallCalls() {
					if c.ID() == served.CallID {
						call = c
					}
				}
				if call != nil && e.Direction() != call.Direction() {
					t.Fatalf("seed %d: %s served %dF %s call while heading %s",
						seed, e.ID(), call.Floor().Value(), call.Direction(), e.Direction())
				}
			}
		}

		for range pressTicks {
			eid := ids[rng.IntN(len(ids))]
			switch rng.IntN(12) {
			case 0, 1, 2:
				d := DirectionUp
				if rng.IntN(2) == 0 {
					d = DirectionDown
				}
				// 最上階の上などの不正な組み合わせや、応じられる号機が無い場合は弾かれてよい。
				_, _, _ = bank.PressHallButton(nextHallCallID(&cid), randFloor(), d, fixedClock(&clock))
			case 3, 4, 5:
				_ = bank.PressCarButton(eid, randFloor())
			case 6:
				_, _ = bank.OpenDoor(eid)
			case 7:
				_, _ = bank.CloseDoor(eid)
			case 8:
				setState(eid, OperationStateStopped)
			case 9:
				setState(eid, OperationStateRunning)
			case 10:
				if calls := bank.HallCalls(); len(calls) > 0 {
					_ = bank.CancelHallCall(calls[rng.IntN(len(calls))].ID())
				}
			}
			checkServed()
			bank.AdvanceOneTick()
			checkServed()
		}
		// 止めたまま・開けたままの号機を戻してから、消化しきるのを待つ。
		for _, eid := range ids {
			setState(eid, OperationStateRunning)
			_, _ = bank.CloseDoor(eid)
		}
		for range drainTicks {
			bank.AdvanceOneTick()
			checkServed()
		}

		for _, c := range bank.HallCalls() {
			if c.IsActive() {
				t.Errorf("seed %d: hall call %dF %s still %s", seed, c.Floor().Value(), c.Direction(), c.Status())
			}
		}
		for _, e := range bank.Elevators() {
			if len(e.CarCalls()) != 0 || e.DoorState() != DoorStateClosed || e.Direction() != DirectionIdle {
				t.Errorf("seed %d: %s not at rest: floor=%d dir=%s door=%s carCalls=%v", seed, e.ID(),
					e.CurrentFloor().Value(), e.Direction(), e.DoorState(), floorsToInts(e.CarCalls()))
			}
		}
		if e, _ := bank.Elevator("ev-3"); e.CurrentFloor().Value() != 1 {
			t.Errorf("seed %d: ev-3 did not return home, at %dF", seed, e.CurrentFloor().Value())
		}
	}
}

// 「開」保持中の号機は、保持している階でも約束と逆方向の呼びには応じられない。
// 動ける号機が他に居れば、そちらへ振り直す（閉が押されるまで放置しない）。
func TestBank_HeldOpenElevator_OppositeCallAtSameFloorIsReassigned(t *testing.T) {
	bank := mkBank(t, 1, 10, elevSpec{"ev-1", 3}, elevSpec{"ev-2", 10})
	stopped, running := OperationStateStopped, OperationStateRunning
	if _, err := bank.PatchElevator("ev-2", ElevatorPatch{OperationState: &stopped}); err != nil {
		t.Fatalf("stop ev-2: %v", err)
	}
	mustPressCar(t, bank, "ev-1", 9)
	bank.AdvanceOneTick() // ev-1: 4F 上昇中
	down := mustPressHall(t, bank, "c1", 6, DirectionDown)
	if _, err := bank.PatchElevator("ev-2", ElevatorPatch{OperationState: &running}); err != nil {
		t.Fatalf("resume ev-2: %v", err)
	}
	bank.AdvanceOneTick()
	bank.AdvanceOneTick() // ev-1: 6F を上向きで通過中
	if _, err := bank.OpenDoor("ev-1"); err != nil {
		t.Fatalf("OpenDoor: %v", err)
	}

	for range 6 {
		bank.AdvanceOneTick()
	}

	type state struct {
		Status   HallCallStatus
		Assignee string
	}
	want := state{Status: HallCallStatusServed, Assignee: "ev-2"}
	got := state{Status: down.Status(), Assignee: string(*down.AssignedElevatorID())}
	if diff := cmp.Diff(want, got); diff != "" {
		t.Errorf("held-open reassignment mismatch (-want +got):\n%s", diff)
	}
}

// 扉を開けたまま止めて再開しても、その停止で約束していた方向と逆の呼びは受けない。
func TestBank_StopAndResumeWithDoorOpen_KeepsDepartureDirection(t *testing.T) {
	bank := mkBank(t, 1, 10, elevSpec{"ev-1", 5})
	mustPressHall(t, bank, "c-up", 5, DirectionUp)
	mustPressCar(t, bank, "ev-1", 8)
	stopped, running := OperationStateStopped, OperationStateRunning
	for _, s := range []OperationState{stopped, running} {
		if _, err := bank.PatchElevator("ev-1", ElevatorPatch{OperationState: &s}); err != nil {
			t.Fatalf("set %s: %v", s, err)
		}
	}

	_, _, err := bank.PressHallButton("c-down", NewFloor(5), DirectionDown, fixedClock(new(int)))
	if !errors.Is(err, ErrNoAvailableElevator) {
		t.Errorf("5F down while departing up: err = %v, want ErrNoAvailableElevator", err)
	}
}

// 「閉」ボタンでも出発方向の約束は決め直される。用事の無くなった号機は、同じ階の
// 逆方向の呼びをその場で受ける。
func TestBank_CloseDoorButton_ReleasesUnusedCommitment(t *testing.T) {
	bank := mkBank(t, 1, 10, elevSpec{"ev-1", 5}, elevSpec{"ev-2", 10})
	mustPressHall(t, bank, "c-up", 5, DirectionUp)
	if _, err := bank.CloseDoor("ev-1"); err != nil {
		t.Fatalf("CloseDoor: %v", err)
	}

	down := mustPressHall(t, bank, "c-down", 5, DirectionDown)

	type state struct {
		Status   HallCallStatus
		Assignee string
	}
	want := state{Status: HallCallStatusServed, Assignee: "ev-1"}
	got := state{Status: down.Status(), Assignee: string(*down.AssignedElevatorID())}
	if diff := cmp.Diff(want, got); diff != "" {
		t.Errorf("after close button mismatch (-want +got):\n%s", diff)
	}
}

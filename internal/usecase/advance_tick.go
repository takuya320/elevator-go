package usecase

import (
	"context"
	"fmt"

	"elevator-go/internal/domain/elevator"
)

type AdvanceTickOutput struct {
	Tick      int
	Elevators []ElevatorSnapshot
	HallCalls []HallCallSnapshot
	Events    []EventSnapshot
}

type AdvanceTick struct {
	repo   elevator.ElevatorBankRepository
	simClk SimulationClock
	locker Locker
	clock  Clock
}

func NewAdvanceTick(
	repo elevator.ElevatorBankRepository,
	simClk SimulationClock,
	locker Locker,
	clock Clock,
) *AdvanceTick {
	return &AdvanceTick{repo: repo, simClk: simClk, locker: locker, clock: clock}
}

func (u *AdvanceTick) Execute(ctx context.Context) (*AdvanceTickOutput, error) {
	u.locker.Lock()
	defer u.locker.Unlock()

	bank, err := u.repo.Find(ctx)
	if err != nil {
		return nil, err
	}
	bank.AdvanceOneTick()
	// drain は集約を書き換える（イベントバッファを空にする）ので Save の前に済ませる。
	// 後に回すと、Find がコピーを返す永続化実装では「配信済みのイベントが残った状態」が
	// 保存され、次の tick で同じイベントをもう一度配ることになる。
	//
	// drain の対象は tick 中のイベントだけでなく、前回 drain 以降の mutation 由来も含む。
	domainEvents := bank.DrainEvents()
	if err := u.repo.Save(ctx, bank); err != nil {
		return nil, err
	}
	if err := u.simClk.Advance(ctx); err != nil {
		return nil, fmt.Errorf("advance simulation clock: %w", err)
	}
	tick, err := u.simClk.Tick(ctx)
	if err != nil {
		return nil, fmt.Errorf("read simulation clock: %w", err)
	}

	// すべて同じ tick の wall clock 時刻でタイムスタンプする。
	now := u.clock.Now()

	out := &AdvanceTickOutput{
		Tick:      tick,
		HallCalls: activeHallCallSnapshots(bank),
		Events:    eventSnapshotsFromDomain(domainEvents, now),
	}
	for _, e := range bank.Elevators() {
		out.Elevators = append(out.Elevators, toElevatorSnapshot(e, bank))
	}
	return out, nil
}

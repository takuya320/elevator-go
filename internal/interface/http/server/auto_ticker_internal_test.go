package server

import (
	"context"
	"encoding/json"
	"testing"
	"time"

	"github.com/google/go-cmp/cmp"

	"elevator-go/internal/infrastructure/persistence/memory"
	syncpkg "elevator-go/internal/infrastructure/sync"
	"elevator-go/internal/interface/http/oapi"
	"elevator-go/internal/usecase"
)

type fixedClock struct{}

func (fixedClock) Now() time.Time { return time.Unix(1700000000, 0).UTC() }

// run が未公開（時刻源を差し替えるための継ぎ目）なので、このテストだけパッケージ内に置く。
func TestAutoTicker_AdvancesAndPublishesOncePerTick(t *testing.T) {
	repo := memory.NewElevatorBankRepository()
	simClk := memory.NewSimulationClock()
	locker := syncpkg.NewMutexLocker()
	reset := usecase.NewResetSimulation(repo, simClk, locker, usecase.DefaultFloorRange, usecase.DefaultElevators)
	if _, err := reset.Execute(context.Background(), usecase.ResetSimulationInput{}); err != nil {
		t.Fatalf("seed reset: %v", err)
	}
	bc := NewBroadcaster()
	id, published := bc.Subscribe()
	defer bc.Unsubscribe(id)

	ticker := NewAutoTicker(time.Hour, NewTickRunner(usecase.NewAdvanceTick(repo, simClk, locker, fixedClock{}), bc))
	ticks := make(chan time.Time)
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() {
		ticker.run(ctx, ticks)
		close(done)
	}()

	got := []int{}
	for range 3 {
		ticks <- time.Time{}
		var payload oapi.SimulationTickResponse
		if err := json.Unmarshal(<-published, &payload); err != nil {
			t.Fatalf("unmarshal published payload: %v", err)
		}
		got = append(got, payload.Tick)
	}
	if diff := cmp.Diff([]int{1, 2, 3}, got); diff != "" {
		t.Errorf("published ticks mismatch (-want +got):\n%s", diff)
	}

	// ctx を止めたらループを抜ける（goroutine を残さない）。
	cancel()
	<-done
}

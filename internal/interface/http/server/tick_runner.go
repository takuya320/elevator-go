package server

import (
	"context"
	"encoding/json"
	"fmt"
	"sync"

	"elevator-go/internal/interface/http/oapi"
	"elevator-go/internal/usecase"
)

// tick の実行と SSE 配信をひとまとめにする。auto-ticker と POST /simulation/tick の
// 両方がここを通る。
//
// ドメインイベントは「次に tick を実行した呼び出し元」が一度だけ受け取る。手動 tick が
// 配信を経由しないと、そのとき溜まっていたイベントは HTTP レスポンスにしか載らず、
// SSE 購読者（UI のイベントログ）からは消えてしまう。
//
// 実行と配信を同じ排他区間に入れるのは、2 経路が並行したときに tick N+1 が N より先に
// 配信され、購読者が古い状態で止まるのを防ぐため。
type TickRunner struct {
	mu          sync.Mutex
	advance     *usecase.AdvanceTick
	broadcaster *Broadcaster
}

func NewTickRunner(advance *usecase.AdvanceTick, b *Broadcaster) *TickRunner {
	return &TickRunner{advance: advance, broadcaster: b}
}

func (t *TickRunner) Run(ctx context.Context) (oapi.SimulationTickResponse, error) {
	t.mu.Lock()
	defer t.mu.Unlock()

	out, err := t.advance.Execute(ctx)
	if err != nil {
		return oapi.SimulationTickResponse{}, err
	}
	resp := tickResponseToOAPI(out.Tick, out.Elevators, out.HallCalls, out.Events)
	payload, err := json.Marshal(resp)
	if err != nil {
		return oapi.SimulationTickResponse{}, fmt.Errorf("marshal tick: %w", err)
	}
	t.broadcaster.Publish(payload)
	return resp, nil
}

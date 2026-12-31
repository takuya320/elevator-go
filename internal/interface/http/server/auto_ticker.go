package server

import (
	"context"
	"log/slog"
	"time"
)

type AutoTicker struct {
	interval time.Duration
	runner   *TickRunner
}

func NewAutoTicker(interval time.Duration, runner *TickRunner) *AutoTicker {
	return &AutoTicker{interval: interval, runner: runner}
}

// ctx が Done になるまで間隔ごとに tick を進めて全クライアントへ配信する。
func (t *AutoTicker) Run(ctx context.Context) {
	tk := time.NewTicker(t.interval)
	defer tk.Stop()
	t.run(ctx, tk.C)
}

// 時刻源を引数で受ける。テストが実時間を待たずに tick を 1 つずつ送り込めるようにするため。
func (t *AutoTicker) run(ctx context.Context, ticks <-chan time.Time) {
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticks:
			if _, err := t.runner.Run(ctx); err != nil {
				slog.Error("auto tick failed", "err", err)
			}
		}
	}
}

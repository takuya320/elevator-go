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
	for {
		select {
		case <-ctx.Done():
			return
		case <-tk.C:
			if _, err := t.runner.Run(ctx); err != nil {
				slog.Error("auto tick failed", "err", err)
			}
		}
	}
}

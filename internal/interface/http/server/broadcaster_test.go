package server_test

import (
	"sync"
	"testing"

	"github.com/google/go-cmp/cmp"

	"elevator-go/internal/interface/http/server"
)

func drain(ch <-chan []byte) []string {
	out := []string{}
	for {
		select {
		case p, ok := <-ch:
			if !ok {
				return out
			}
			out = append(out, string(p))
		default:
			return out
		}
	}
}

func TestBroadcaster_PublishReachesEverySubscriber(t *testing.T) {
	b := server.NewBroadcaster()
	_, ch1 := b.Subscribe()
	_, ch2 := b.Subscribe()

	b.Publish([]byte("a"))
	b.Publish([]byte("b"))

	want := []string{"a", "b"}
	if diff := cmp.Diff(want, drain(ch1)); diff != "" {
		t.Errorf("subscriber 1 mismatch (-want +got):\n%s", diff)
	}
	if diff := cmp.Diff(want, drain(ch2)); diff != "" {
		t.Errorf("subscriber 2 mismatch (-want +got):\n%s", diff)
	}
}

// 遅い購読者が居ても Publish は止まらない。溢れた分は捨て、他の購読者には届く。
func TestBroadcaster_DropsWhenSubscriberBufferIsFull(t *testing.T) {
	b := server.NewBroadcaster()
	_, slow := b.Subscribe()
	const published = 20
	for range published {
		b.Publish([]byte("x"))
	}
	_, fresh := b.Subscribe()
	b.Publish([]byte("last"))

	got := drain(slow)
	if len(got) == 0 || len(got) >= published {
		t.Errorf("slow subscriber got %d payloads, want some but fewer than %d", len(got), published)
	}
	if diff := cmp.Diff([]string{"last"}, drain(fresh)); diff != "" {
		t.Errorf("fresh subscriber mismatch (-want +got):\n%s", diff)
	}
}

func TestBroadcaster_UnsubscribeClosesChannelAndIsIdempotent(t *testing.T) {
	b := server.NewBroadcaster()
	id, ch := b.Subscribe()
	b.Unsubscribe(id)
	b.Unsubscribe(id) // 二重解除で panic しない

	if _, ok := <-ch; ok {
		t.Error("channel should be closed after Unsubscribe")
	}
	b.Publish([]byte("after")) // 閉じたチャネルへ送って panic しない
}

// race detector 用: 購読・解除・配信が並行しても壊れない。
func TestBroadcaster_ConcurrentUse(t *testing.T) {
	b := server.NewBroadcaster()
	var wg sync.WaitGroup
	for range 8 {
		wg.Add(2)
		go func() {
			defer wg.Done()
			for range 100 {
				id, ch := b.Subscribe()
				drain(ch)
				b.Unsubscribe(id)
			}
		}()
		go func() {
			defer wg.Done()
			for range 100 {
				b.Publish([]byte("p"))
			}
		}()
	}
	wg.Wait()
}

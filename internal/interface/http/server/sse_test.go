package server_test

import (
	"bufio"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/google/go-cmp/cmp"

	"elevator-go/internal/infrastructure/persistence/memory"
	syncpkg "elevator-go/internal/infrastructure/sync"
	"elevator-go/internal/interface/http/oapi"
	"elevator-go/internal/interface/http/server"
	"elevator-go/internal/usecase"
)

// 次の SSE イベント 1 件（event 名と data 行）を読む。
func readEvent(t *testing.T, r *bufio.Reader) (name, data string) {
	t.Helper()
	for {
		line, err := r.ReadString('\n')
		if err != nil {
			t.Fatalf("read SSE stream: %v", err)
		}
		line = strings.TrimRight(line, "\n")
		switch {
		case strings.HasPrefix(line, "event: "):
			name = strings.TrimPrefix(line, "event: ")
		case strings.HasPrefix(line, "data: "):
			data = strings.TrimPrefix(line, "data: ")
		case line == "" && data != "":
			return name, data
		}
	}
}

func TestSSE_SendsInitialStateThenPublishedTicks(t *testing.T) {
	router, bc := newRouterWithBroadcaster(t)
	srv := httptest.NewServer(router)
	defer srv.Close()

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, srv.URL+"/events", nil)
	if err != nil {
		t.Fatalf("NewRequest: %v", err)
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatalf("GET /events: %v", err)
	}
	defer func() { _ = resp.Body.Close() }()

	type head struct {
		Status      int
		ContentType string
	}
	wantHead := head{Status: http.StatusOK, ContentType: "text/event-stream"}
	if diff := cmp.Diff(wantHead, head{resp.StatusCode, resp.Header.Get("Content-Type")}); diff != "" {
		t.Fatalf("response head mismatch (-want +got):\n%s", diff)
	}

	r := bufio.NewReader(resp.Body)

	// 接続直後に現在状態が 1 回届く（最初の tick を待たずに UI が描画できる）。
	name, data := readEvent(t, r)
	var initial oapi.SimulationTickResponse
	if err := json.Unmarshal([]byte(data), &initial); err != nil {
		t.Fatalf("unmarshal initial payload: %v", err)
	}
	type summary struct {
		Event     string
		Tick      int
		Elevators int
	}
	wantInitial := summary{Event: "tick", Tick: 0, Elevators: len(usecase.DefaultElevators)}
	if diff := cmp.Diff(wantInitial, summary{name, initial.Tick, len(initial.Elevators)}); diff != "" {
		t.Errorf("initial event mismatch (-want +got):\n%s", diff)
	}

	// 初期状態を受け取れた時点でハンドラは購読済み（購読 → 初期状態送信の順）なので、
	// ここからの Publish は必ず届く。
	bc.Publish([]byte(`{"tick":7}`))
	name, data = readEvent(t, r)
	if diff := cmp.Diff([]string{"tick", `{"tick":7}`}, []string{name, data}); diff != "" {
		t.Errorf("published event mismatch (-want +got):\n%s", diff)
	}
}

// 初期状態が取れないなら SSE ヘッダを出す前に 500 で返す。200 の空ストリームにすると
// EventSource が無言で再接続し続け、原因が分からなくなる。
func TestSSE_Returns500WhenInitialStateUnavailable(t *testing.T) {
	repo := memory.NewElevatorBankRepository() // reset していない = 未初期化
	getState := usecase.NewGetState(repo, memory.NewSimulationClock(), syncpkg.NewMutexLocker())
	h := server.NewSSEHandler(server.NewBroadcaster(), getState)

	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/events", nil))

	type head struct {
		Status      int
		IsEventType bool
	}
	got := head{rec.Code, strings.HasPrefix(rec.Header().Get("Content-Type"), "text/event-stream")}
	if diff := cmp.Diff(head{Status: http.StatusInternalServerError}, got); diff != "" {
		t.Errorf("mismatch (-want +got):\n%s", diff)
	}
}

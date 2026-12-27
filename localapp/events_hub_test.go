package localapp

import (
	"bufio"
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

func TestBridgeEventHubMultiplexesOneUpstreamAndWakesImmediately(t *testing.T) {
	var judgeConns atomic.Int32
	judgeSSE := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		judgeConns.Add(1)
		fl, _ := w.(http.Flusher)
		w.Header().Set("Content-Type", "text/event-stream")
		_, _ = w.Write([]byte("data: {\"topic\":\"connected\",\"kind\":\"judge\"}\n\n"))
		if fl != nil {
			fl.Flush()
		}
		_, _ = w.Write([]byte("data: {\"topic\":\"rules\",\"kind\":\"updated\",\"payload\":{\"space\":\"personal\"}}\n\n"))
		if fl != nil {
			fl.Flush()
		}
		<-r.Context().Done()
	}))
	defer judgeSSE.Close()

	b, err := newBridgeServer(Config{
		Version: "test",
		DataDir: t.TempDir(),
		CWD:     t.TempDir(),
		ResolveEndpoints: func() Endpoints {
			return Endpoints{JudgeURL: judgeSSE.URL, JudgeToken: "tok"}
		},
	})
	if err != nil {
		t.Fatalf("newBridgeServer: %v", err)
	}
	defer b.close()

	const numClients = 3
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()

	done := make(chan bool, numClients)
	for range numClients {
		go func() {
			req, _ := http.NewRequestWithContext(ctx, http.MethodGet, b.baseURL+"/api/host/events?s="+b.sessionTok, nil)
			resp, rErr := (&http.Client{}).Do(req)
			if rErr != nil {
				done <- false
				return
			}
			defer func() { _ = resp.Body.Close() }()
			sc := bufio.NewScanner(resp.Body)
			for sc.Scan() {
				if strings.Contains(sc.Text(), `"topic":"rules"`) || strings.Contains(sc.Text(), `"kind":"judge_online"`) {
					done <- true
					return
				}
			}
			done <- false
		}()
	}

	okCnt := 0
	for range numClients {
		if <-done {
			okCnt++
		}
	}
	if okCnt != numClients {
		t.Fatalf("expected all %d clients to receive multiplexed events, got %d", numClients, okCnt)
	}
	if got := judgeConns.Load(); got != 1 {
		t.Fatalf("expected exactly 1 shared upstream Judge SSE connection for %d clients, got %d", numClients, got)
	}
}

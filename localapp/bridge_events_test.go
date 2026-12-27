package localapp

import (
	"bufio"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func TestBridgeNormalizedSSEAndGateEvents(t *testing.T) {
	memSSE := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		flusher, _ := w.(http.Flusher)
		w.Header().Set("Content-Type", "text/event-stream")
		_, _ = w.Write([]byte("event: shard:nedzo\ndata: {\"client\":\"claude-code\",\"op\":\"write\"}\n\n"))
		if flusher != nil {
			flusher.Flush()
		}
		<-r.Context().Done()
	}))
	defer memSSE.Close()

	b, err := newBridgeServer(Config{
		Version: "test",
		DataDir: t.TempDir(),
		CWD:     t.TempDir(),
		ResolveEndpoints: func() Endpoints {
			return Endpoints{MemoryURL: memSSE.URL, MemoryToken: "mem-tok", JudgeURL: memSSE.URL, JudgeToken: "judge-tok"}
		},
	})
	if err != nil {
		t.Fatalf("newBridgeServer: %v", err)
	}
	defer b.close()

	// 1. Named SSE event from nektar-memory is flattened into unnamed `data:` frame with topic + source preserved.
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	req, _ := http.NewRequestWithContext(ctx, http.MethodGet, b.baseURL+"/api/host/memory-events?s="+b.sessionTok, nil)
	resp, err := (&http.Client{}).Do(req)
	if err != nil {
		t.Fatalf("GET memory-events: %v", err)
	}
	defer func() { _ = resp.Body.Close() }()
	sc := bufio.NewScanner(resp.Body)
	var payload map[string]any
	for sc.Scan() {
		line := sc.Text()
		if !strings.HasPrefix(line, "data: ") {
			continue
		}
		if json.Unmarshal([]byte(strings.TrimPrefix(line, "data: ")), &payload) == nil && payload["topic"] == "shard:nedzo" {
			break
		}
	}
	if payload["topic"] != "shard:nedzo" || payload["client"] != "claude-code" || payload["source"] != "memory" {
		t.Fatalf("expected normalized shard:nedzo frame from memory hub, got %+v", payload)
	}

	// 2. Unauthenticated query session is rejected.
	badResp, err := http.Get(b.baseURL + "/api/host/events?s=wrong")
	if err != nil {
		t.Fatal(err)
	}
	_ = badResp.Body.Close()
	if badResp.StatusCode != http.StatusUnauthorized {
		t.Fatalf("expected 401 on wrong session token, got %d", badResp.StatusCode)
	}

	// 3. Unified /api/host/events receives zero-polling gate + host events immediately.
	gCtx, gCancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer gCancel()
	gReq, _ := http.NewRequestWithContext(gCtx, http.MethodGet, b.baseURL+"/api/host/events?s="+b.sessionTok, nil)
	gResp, err := (&http.Client{}).Do(gReq)
	if err != nil {
		t.Fatalf("GET /api/host/events: %v", err)
	}
	defer func() { _ = gResp.Body.Close() }()
	gSc := bufio.NewScanner(gResp.Body)
	if !gSc.Scan() || !strings.Contains(gSc.Text(), `"topic":"connected"`) {
		t.Fatalf("expected connected frame from /api/host/events, got %q err=%v", gSc.Text(), gSc.Err())
	}

	b.publishGateDecision(GateDecision{AtUnix: 200, Agent: "hermes", Decision: "BLOCKED", Category: "shell", Why: "strict default-deny"})
	b.publishHostEvent("host_mode", "updated", map[string]any{"mode": "Strict"})

	var gotGate, gotHost bool
	for gSc.Scan() {
		l := gSc.Text()
		if strings.Contains(l, `"agent":"hermes"`) && strings.Contains(l, `"decision":"BLOCKED"`) {
			gotGate = true
		}
		if strings.Contains(l, `"topic":"host_mode"`) && strings.Contains(l, `"Strict"`) {
			gotHost = true
		}
		if gotGate && gotHost {
			break
		}
	}
	if !gotGate || !gotHost {
		t.Fatalf("expected immediate event-driven gate (%v) and host (%v) frames with zero polling", gotGate, gotHost)
	}
}

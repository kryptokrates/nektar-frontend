package localapp

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestBridgeSessionAuthHostGuardAndLoopbackProxy(t *testing.T) {
	var gotJudgeBearer, gotMemBearer, gotMemEscapedPath string
	mockJudge := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotJudgeBearer = r.Header.Get("Authorization")
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"ok":true,"network":"main"}`))
	}))
	defer mockJudge.Close()

	mockMem := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotMemBearer = r.Header.Get("Authorization")
		gotMemEscapedPath = r.URL.EscapedPath()
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"ok":true,"app":"nektar-memory"}`))
	}))
	defer mockMem.Close()

	curMode := ModeGuardrail
	b, err := newBridgeServer(Config{
		Version: "1.3.0-test",
		Network: "main",
		DataDir: t.TempDir(),
		CWD:     t.TempDir(),
		ResolveEndpoints: func() Endpoints {
			return Endpoints{
				JudgeURL:    mockJudge.URL,
				JudgeToken:  "judge-op-tok",
				MemoryURL:   mockMem.URL,
				MemoryToken: "mem-http-tok",
			}
		},
		LoadDiscipline: func() DisciplineInfo {
			return DisciplineInfo{RequireVerify: curMode == ModeStrict, TDD: curMode == ModeStrict}
		},
		SetMode: func(_ context.Context, m RuleMode, _ string) (string, error) {
			curMode = m
			return "ok", nil
		},
		VerifyPayload: func(_ context.Context, filename string, rawBytes []byte, textInput string) (string, error) {
			if len(rawBytes) > 0 {
				return "verified:" + filename, nil
			}
			return "verified:" + textInput, nil
		},
	})
	if err != nil {
		t.Fatalf("newBridgeServer: %v", err)
	}
	defer b.close()

	cli := &http.Client{}

	// 1. Static embedded index.html loads on exact loopback Host, rejects DNS-rebinding Host.
	respIndex, err := cli.Get(b.baseURL + "/")
	if err != nil {
		t.Fatalf("GET /: %v", err)
	}
	rawIndex, _ := io.ReadAll(respIndex.Body)
	_ = respIndex.Body.Close()
	if respIndex.StatusCode != http.StatusOK || !strings.Contains(string(rawIndex), "tab-memory") || !strings.Contains(string(rawIndex), "tab-law") || !strings.Contains(string(rawIndex), "/logo.svg") {
		t.Fatalf("expected Startpage-Unified Control Panel HTML, got code=%d len=%d", respIndex.StatusCode, len(rawIndex))
	}
	respFont, err := cli.Get(b.baseURL + "/fonts/plus-jakarta-sans-latin.woff2")
	if err != nil {
		t.Fatalf("GET offline WOFF2 font: %v", err)
	}
	fontBytes, _ := io.ReadAll(respFont.Body)
	_ = respFont.Body.Close()
	if respFont.StatusCode != http.StatusOK || len(fontBytes) < 20_000 {
		t.Fatalf("expected embedded offline WOFF2 font (>=20KB), got code=%d len=%d", respFont.StatusCode, len(fontBytes))
	}

	rebindReq, _ := http.NewRequest(http.MethodGet, b.baseURL+"/", nil)
	rebindReq.Host = "evil.attacker.invalid"
	respRebind, err := cli.Do(rebindReq)
	if err != nil {
		t.Fatalf("rebind req: %v", err)
	}
	_ = respRebind.Body.Close()
	if respRebind.StatusCode != http.StatusForbidden {
		t.Fatalf("SECURITY REGRESSION: expected 403 on DNS-rebinding Host header, got %d", respRebind.StatusCode)
	}

	// 2. /api/host/state without X-Nektar-App-Session MUST fail closed with 401.
	respNoAuth, err := cli.Get(b.baseURL + "/api/host/state")
	if err != nil {
		t.Fatal(err)
	}
	_ = respNoAuth.Body.Close()
	if respNoAuth.StatusCode != http.StatusUnauthorized {
		t.Fatalf("SECURITY REGRESSION: expected 401 without session token, got %d", respNoAuth.StatusCode)
	}

	doAuth := func(method, path string, body any) (int, map[string]any) {
		var buf bytes.Buffer
		if body != nil {
			_ = json.NewEncoder(&buf).Encode(body)
		}
		req, _ := http.NewRequest(method, b.baseURL+path, &buf)
		req.Header.Set(sessionHeaderName, b.sessionTok)
		if body != nil {
			req.Header.Set("Content-Type", "application/json")
		}
		r, rErr := cli.Do(req)
		if rErr != nil {
			t.Fatalf("%s %s: %v", method, path, rErr)
		}
		defer func() { _ = r.Body.Close() }()
		var out map[string]any
		_ = json.NewDecoder(r.Body).Decode(&out)
		return r.StatusCode, out
	}

	// 3. Authenticated state, persistent alert dismissal, mode switch, and loopback token injection.
	code, stOut := doAuth(http.MethodGet, "/api/host/state", nil)
	if code != http.StatusOK || stOut["mode"] != string(ModeGuardrail) {
		t.Fatalf("expected Guardrail state, got code=%d out=%+v", code, stOut)
	}
	code, _ = doAuth(http.MethodPost, "/api/host/dismiss", map[string]any{"key": "drifted", "fingerprint": "drifted:3"})
	if code != http.StatusOK {
		t.Fatalf("dismiss failed: %d", code)
	}
	code, modeOut := doAuth(http.MethodPost, "/api/host/mode", map[string]any{"mode": "Strict"})
	if code != http.StatusOK || modeOut["mode"] != string(ModeStrict) {
		t.Fatalf("mode switch failed: code=%d out=%+v", code, modeOut)
	}

	code, _ = doAuth(http.MethodGet, "/api/judge/v1/status", nil)
	if code != http.StatusOK || gotJudgeBearer != "Bearer judge-op-tok" {
		t.Fatalf("judge proxy failed to inject server-side bearer token: code=%d bearer=%q", code, gotJudgeBearer)
	}
	code, _ = doAuth(http.MethodGet, "/api/memory/v1/health", nil)
	if code != http.StatusOK || gotMemBearer != "Bearer mem-http-tok" {
		t.Fatalf("memory proxy failed to inject server-side bearer token: code=%d bearer=%q", code, gotMemBearer)
	}
	// Verify parameterless /api/memory/v1/rpc proxy works without URL parameters.
	code, _ = doAuth(http.MethodPost, "/api/memory/v1/rpc", map[string]any{"op": "memory.feed"})
	if code != http.StatusOK || gotMemEscapedPath != "/v1/rpc" {
		t.Fatalf("memory /v1/rpc proxy failed: code=%d got=%q", code, gotMemEscapedPath)
	}

	code, vOut := doAuth(http.MethodPost, "/api/host/verify", map[string]any{
		"filename":      "verdict.receipt.json",
		"payloadBase64": base64.StdEncoding.EncodeToString([]byte(`{"ok":true}`)),
	})
	if code != http.StatusOK || vOut["ok"] != true || vOut["detail"] != "verified:verdict.receipt.json" {
		t.Fatalf("expected in-memory /api/host/verify to succeed without path prompt, got code=%d out=%+v", code, vOut)
	}
}

func TestBridgeTestRuleWithToolAndEmbeddedEightTemplates(t *testing.T) {
	var gotTool, gotInput, gotSpace string
	b, err := newBridgeServer(Config{
		Version: "1.3.0-test",
		Network: "main",
		DataDir: t.TempDir(),
		CWD:     t.TempDir(),
		TestRuleWithTool: func(_ context.Context, space, tool, input string) (RuleTestResult, error) {
			gotSpace, gotTool, gotInput = space, tool, input
			return RuleTestResult{
				Input:   input,
				Tool:    tool,
				Space:   space,
				Verdict: "DENIED",
				Reason:  "Blocked MCP server stripe",
				Receipt: "nektarr1.test",
			}, nil
		},
	})
	if err != nil {
		t.Fatalf("newBridgeServer: %v", err)
	}
	defer b.close()

	cli := &http.Client{}
	respJS, err := cli.Get(b.baseURL + "/law_view.js")
	if err != nil {
		t.Fatalf("GET /law_view.js: %v", err)
	}
	rawJS, _ := io.ReadAll(respJS.Body)
	_ = respJS.Body.Close()
	jsText := string(rawJS)
	for _, want := range []string{
		"forbid_cmd", "forbid_write", "forbid_read", "forbid_delete",
		"forbid_network", "forbid_mcp", "forbid_door", "forbid_untrusted_memory",
		"/api/judge/v1/ilang/custom-rules",
	} {
		if !strings.Contains(jsText, want) {
			t.Fatalf("embedded law_view.js missing %q", want)
		}
	}
	if strings.Contains(jsText, "action:${action}") {
		t.Fatal("regression: law_view.js still emits broken action:${action} in buildTemplateILang")
	}

	var buf bytes.Buffer
	_ = json.NewEncoder(&buf).Encode(map[string]any{
		"space": "project/nektar",
		"tool":  "mcp",
		"input": "mcp__stripe__create_refund",
	})
	req, _ := http.NewRequest(http.MethodPost, b.baseURL+"/api/host/test-rule", &buf)
	req.Header.Set(sessionHeaderName, b.sessionTok)
	req.Header.Set("Content-Type", "application/json")
	resp, err := cli.Do(req)
	if err != nil {
		t.Fatalf("POST /api/host/test-rule: %v", err)
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode != http.StatusOK || gotTool != "mcp" || gotInput != "mcp__stripe__create_refund" || gotSpace != "project/nektar" {
		t.Fatalf("unexpected TestRuleWithTool dispatch: code=%d space=%q tool=%q input=%q", resp.StatusCode, gotSpace, gotTool, gotInput)
	}

	// Verify simplified 2-part Proofs tab is embedded cleanly (no legacy Proof Card or duplicate Memory Activity).
	respProofs, err := cli.Get(b.baseURL + "/proofs_market.js")
	if err != nil {
		t.Fatalf("GET /proofs_market.js: %v", err)
	}
	rawProofs, _ := io.ReadAll(respProofs.Body)
	_ = respProofs.Body.Close()
	proofsJS := string(rawProofs)
	for _, want := range []string{"Verify a proof", "Your proofs", "Get proof", "/view-as", "payloadBase64", "humanizeRuleSummary"} {
		if !strings.Contains(proofsJS, want) {
			t.Fatalf("embedded proofs_market.js missing %q", want)
		}
	}
	for _, legacy := range []string{"Proof Card ·", "Recent Memory Activity", "Kept Private on Your Machine", "Verify a receipt", "Your receipts", "Get receipt", "Valid receipt"} {
		if strings.Contains(proofsJS, legacy) {
			t.Fatalf("regression: embedded proofs_market.js still contains legacy %q", legacy)
		}
	}

	// Verify zero user-facing "receipt" or legacy "Working Memory" / "Locked Vault" labels remain across all embedded desktop UI assets.
	for _, asset := range []string{"/app.js", "/live_hub.js", "/law_view.js", "/memory_view.js", "/vault_view.js", "/proofs_market.js"} {
		r, err := cli.Get(b.baseURL + asset)
		if err != nil {
			t.Fatalf("GET %s: %v", asset, err)
		}
		raw, _ := io.ReadAll(r.Body)
		_ = r.Body.Close()
		body := string(raw)
		for _, legacy := range []string{
			"Check Receipt", "Copy Receipt", "Linked Receipts", "Verified receipt",
			"Copied receipt", "Verify a receipt", "Your receipts", "Get receipt",
			"Valid receipt", "Invalid receipt", "nektarr1.* receipts",
			"Working Memory", "Locked Vault",
		} {
			if strings.Contains(body, legacy) {
				t.Fatalf("regression: %s still contains user-facing legacy string %q", asset, legacy)
			}
		}
	}
}

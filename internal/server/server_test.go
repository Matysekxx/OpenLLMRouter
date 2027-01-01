package server

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"openllmrouter/internal/catalog"
	"openllmrouter/internal/core"
	"openllmrouter/internal/routing"
)

const testToken = "unit-test-token-1234567890"

func provider(id string, s *httptest.Server, cap core.Capabilities, tier core.Tier) core.ProviderConfig {
	return core.ProviderConfig{ID: id, BaseURL: s.URL + "/v1", Enabled: true, AllowHTTP: true, Discovery: "manual", Rules: []core.ModelRule{{ID: "upstream-" + id, Canonical: "shared-model", Tier: tier, Evidence: "test fixture, no real provider", FreeUntil: time.Now().Add(time.Hour), Capabilities: cap}}}
}
func gateway(t *testing.T, providers ...core.ProviderConfig) *Gateway {
	t.Helper()
	t.Setenv("OLR_TOKEN", testToken)
	cfg := core.Defaults()
	cfg.DataDir = t.TempDir()
	cfg.Providers = providers
	cfg.RequestTimeoutSeconds = 3
	cat, e := catalog.New(cfg, core.HTTPClient())
	if e != nil {
		t.Fatal(e)
	}
	if e = cat.Sync(context.Background()); e != nil {
		t.Fatal(e)
	}
	g, e := New(cfg, cat, routing.New(cfg), core.HTTPClient())
	if e != nil {
		t.Fatal(e)
	}
	return g
}
func call(g http.Handler, method, path, body string, auth bool) *httptest.ResponseRecorder {
	r := httptest.NewRequest(method, path, strings.NewReader(body))
	if auth {
		r.Header.Set("Authorization", "Bearer "+testToken)
	}
	if method == "POST" {
		r.Header.Set("Content-Type", "application/json")
	}
	w := httptest.NewRecorder()
	g.ServeHTTP(w, r)
	return w
}
func caps() core.Capabilities {
	return core.Capabilities{Context: 200000, Tools: true, Vision: true, Structured: true, Reasoning: true}
}

const chatReq = `{"model":"shared-model","messages":[{"role":"user","content":"Hi"}]}`

func TestGateAuthFreeFallbackAndRedaction(t *testing.T) {
	var nA, nB, nPaid atomic.Int32
	a := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		nA.Add(1)
		w.WriteHeader(503)
		fmt.Fprint(w, "sensitive error secret")
	}))
	defer a.Close()
	b := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		nB.Add(1)
		if r.URL.Path != "/v1/chat/completions" {
			t.Errorf("path %s", r.URL.Path)
		}
		if r.Header.Get("Authorization") != "Bearer "+"mock-upstream-key" {
			t.Error("wrong upstream token")
		}
		var body map[string]any
		_ = json.NewDecoder(r.Body).Decode(&body)
		if body["model"] != "upstream-b" {
			t.Errorf("incorrect model %v", body)
		}
		w.Header().Set("Content-Type", "application/json")
		fmt.Fprint(w, `{"object":"chat.completion","choices":[{"message":{"role":"assistant","content":"ok"}}],"usage":{"completion_tokens":2}}`)
	}))
	defer b.Close()
	paid := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { nPaid.Add(1); w.WriteHeader(500) }))
	defer paid.Close()
	t.Setenv("MOCK_PROVIDER_KEY", "mock-upstream-key")
	p1, p2, p3 := provider("a", a, caps(), core.VerifiedFree), provider("b", b, caps(), core.VerifiedFree), provider("paid", paid, caps(), core.Paid)
	p2.Priority = 10
	p2.APIKeyEnv = "MOCK_PROVIDER_KEY"
	g := gateway(t, p1, p2, p3)
	if w := call(g, "GET", "/v1/models", "", false); w.Code != 401 {
		t.Fatal(w.Code)
	}
	w := call(g, "GET", "/v1/models", "", true)
	if w.Code != 200 || strings.Count(w.Body.String(), "shared-model") != 1 {
		t.Fatal(w.Code, w.Body.String())
	}
	w = call(g, "POST", "/v1/chat/completions", chatReq, true)
	if w.Code != 200 || nA.Load() != 1 || nB.Load() != 1 || nPaid.Load() != 0 {
		t.Fatal(w.Code, w.Body.String(), nA.Load(), nB.Load(), nPaid.Load())
	}
	w = call(g, "GET", "/admin/state", "", true)
	if strings.Contains(w.Body.String(), "mock-upstream-key") || strings.Contains(w.Body.String(), "sensitive error secret") {
		t.Fatal("secret leaked")
	}
	h := g.routing.History()
	if len(h) != 2 || h[0].RequestID != h[1].RequestID || !h[0].Success || h[1].Success {
		t.Fatalf("history: %+v", h)
	}
}
func TestStrictRequests(t *testing.T) {
	u := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { t.Error("invalid request reached upstream") }))
	defer u.Close()
	g := gateway(t, provider("p", u, caps(), core.VerifiedFree))
	for _, body := range []string{
		`{"model":"shared-model","messages":[{"role":"user","content":"Hi"}],"models":["paid"]}`,
		`{"model":"shared-model","messages":[{"role":"user","content":"Hi"}],"plugins":[{"id":"web"}]}`,
		`{"model":"shared-model","messages":[{"role":"user","content":"Hi"}],"tools":[{"type":"web_search"}]}`,
		`{"model":"shared-model","messages":[{"role":"user","content":[{"type":"file","file":{}}]}]}`,
		`{"model":"shared-model","messages":[]}`,
	} {
		if w := call(g, "POST", "/v1/chat/completions", body, true); w.Code != 400 {
			t.Fatalf("%d: %s", w.Code, w.Body.String())
		}
	}
	if w := call(g, "POST", "/v1/responses", `{"model":"shared-model","input":"a","previous_response_id":"resp_abc"}`, true); w.Code != 400 {
		t.Fatal(w.Code)
	}
	if w := call(g, "POST", "/v1/responses", `{"model":"shared-model","input":"a","store":true}`, true); w.Code != 400 {
		t.Fatal(w.Code)
	}
}
func TestNoFallbackAfterStreamingCommit(t *testing.T) {
	var backup atomic.Int32
	a := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/event-stream")
		fmt.Fprint(w, "data: {\"choices\":[{\"delta\":{\"content\":\"partial\"}}]}\n\n")
		w.(http.Flusher).Flush()
	}))
	defer a.Close()
	b := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { backup.Add(1); t.Error("unsafe fallback") }))
	defer b.Close()
	x, y := provider("a", a, caps(), core.VerifiedFree), provider("b", b, caps(), core.VerifiedFree)
	y.Priority = 10
	g := gateway(t, x, y)
	w := call(g, "POST", "/v1/chat/completions", `{"model":"shared-model","messages":[{"role":"user","content":"Hi"}],"stream":true}`, true)
	if w.Code != 200 || !strings.Contains(w.Body.String(), "partial") || backup.Load() != 0 {
		t.Fatal(w.Code, w.Body.String())
	}
	h := g.routing.History()
	if len(h) != 1 || h[0].Success || h[0].TTFT <= 0 {
		t.Fatalf("%+v", h)
	}
}
func TestResponsesBridgeToolAndTextStream(t *testing.T) {
	u := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var m map[string]any
		_ = json.NewDecoder(r.Body).Decode(&m)
		if r.URL.Path != "/v1/chat/completions" || m["model"] != "upstream-p" {
			t.Error(r.URL.Path, m)
		}
		if m["stream"] == true {
			w.Header().Set("Content-Type", "text/event-stream")
			fmt.Fprint(w, "data: {\"choices\":[{\"delta\":{\"content\":\"Hello\"}}]}\n\n")
			fmt.Fprint(w, "data: {\"choices\":[{\"delta\":{\"tool_calls\":[{\"index\":0,\"id\":\"call_1\",\"function\":{\"name\":\"work\",\"arguments\":\"{\"}}]}}]}\n\n")
			fmt.Fprint(w, "data: {\"choices\":[{\"delta\":{\"tool_calls\":[{\"index\":0,\"function\":{\"arguments\":\"}\"}}]},\"finish_reason\":\"tool_calls\"}]}\n\n")
			fmt.Fprint(w, "data: {\"choices\":[],\"usage\":{\"prompt_tokens\":3,\"completion_tokens\":4}}\n\ndata: [DONE]\n\n")
		} else {
			w.Header().Set("Content-Type", "application/json")
			fmt.Fprint(w, `{"choices":[{"message":{"role":"assistant","content":"ok","tool_calls":[{"id":"call_2","type":"function","function":{"name":"work","arguments":"{}"}}]},"finish_reason":"tool_calls"}],"usage":{"prompt_tokens":3,"completion_tokens":4}}`)
		}
	}))
	defer u.Close()
	p := provider("p", u, caps(), core.VerifiedFree)
	p.TranslateResponses = true
	g := gateway(t, p)
	w := call(g, "POST", "/v1/responses", `{"model":"shared-model","input":"hello","tools":[{"type":"function","name":"work","parameters":{"type":"object"}}],"stream":true,"store":false}`, true)
	for _, s := range []string{"response.created", "response.output_text.delta", "response.function_call_arguments.delta", "response.function_call_arguments.done", "response.completed", "call_1"} {
		if !strings.Contains(w.Body.String(), s) {
			t.Fatalf("missing %s: %d %s", s, w.Code, w.Body.String())
		}
	}
	if w.Code != 200 {
		t.Fatal(w.Code)
	}
	w = call(g, "POST", "/v1/responses", `{"model":"shared-model","input":"hello","tools":[{"type":"function","name":"work","parameters":{"type":"object"}}],"store":false}`, true)
	if w.Code != 200 || !strings.Contains(w.Body.String(), "\"object\":\"response\"") || !strings.Contains(w.Body.String(), "call_2") {
		t.Fatal(w.Code, w.Body.String())
	}
}
func TestNativeResponses(t *testing.T) {
	u := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/v1/responses" {
			t.Error(r.URL.Path)
		}
		raw, _ := io.ReadAll(r.Body)
		if !strings.Contains(string(raw), "\"store\":false") {
			t.Error(string(raw))
		}
		w.Header().Set("Content-Type", "text/event-stream")
		fmt.Fprint(w, "event: response.created\ndata: {\"type\":\"response.created\",\"response\":{\"id\":\"resp_1\"}}\n\nevent: response.output_text.delta\ndata: {\"type\":\"response.output_text.delta\",\"delta\":\"Hi\"}\n\nevent: response.completed\ndata: {\"type\":\"response.completed\",\"response\":{\"usage\":{\"output_tokens\":1}}}\n\n")
	}))
	defer u.Close()
	c := caps()
	c.Responses = true
	g := gateway(t, provider("p", u, c, core.VerifiedFree))
	w := call(g, "POST", "/v1/responses", `{"model":"shared-model","input":"hi","stream":true}`, true)
	if w.Code != 200 || !strings.Contains(w.Body.String(), "response.completed") {
		t.Fatal(w.Code, w.Body.String())
	}
}
func TestTimeoutAndLimit(t *testing.T) {
	u := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		select {
		case <-r.Context().Done():
		case <-time.After(5 * time.Second):
		}
	}))
	defer u.Close()
	g := gateway(t, provider("p", u, caps(), core.VerifiedFree))
	g.cfg.RequestTimeoutSeconds = 1
	w := call(g, "POST", "/v1/chat/completions", chatReq, true)
	if w.Code != 504 {
		t.Fatal(w.Code, w.Body.String())
	}
	g.cfg.MaxBodyBytes = 1024
	w = call(g, "POST", "/v1/chat/completions", strings.Repeat("x", 1025), true)
	if w.Code != 413 {
		t.Fatal(w.Code)
	}
}
func TestPreferencePersistenceAndStrictFallback(t *testing.T) {
	a := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprint(w, `{"choices":[{"message":{"content":"a"}}]}`)
	}))
	defer a.Close()
	b := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprint(w, `{"choices":[{"message":{"content":"b"}}]}`)
	}))
	defer b.Close()
	x, y := provider("a", a, caps(), core.VerifiedFree), provider("b", b, caps(), core.VerifiedFree)
	y.Priority = 10
	g := gateway(t, x, y)
	w := call(g, "POST", "/admin/preference", `{"model":"shared-model","provider_id":"b","model_id":"upstream-b"}`, true)
	if w.Code != 200 {
		t.Fatal(w.Code, w.Body.String())
	}
	p, e := openPreferences(g.cfg.DataDir)
	if e != nil || p.snapshot()["shared-model"].ProviderID != "b" {
		t.Fatal(e)
	}
	w = call(g, "POST", "/v1/chat/completions", chatReq, true)
	if w.Code != 200 || w.Header().Get("X-OLR-Provider") != "b" {
		t.Fatal(w.Code, w.Body.String())
	}
	w = call(g, "POST", "/admin/preference", `{"model":"shared-model","provider_id":"paid","model_id":"fake"}`, true)
	if w.Code != 400 {
		t.Fatal(w.Code)
	}
	w = call(g, "POST", "/admin/preference", `{"model":"shared-model","provider_id":"","model_id":""}`, true)
	if w.Code != 200 || len(g.preferences.snapshot()) != 0 {
		t.Fatal(w.Code)
	}
}
func TestInvalidStreamCanFallbackBeforeCommit(t *testing.T) {
	a := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/event-stream")
		fmt.Fprint(w, "data: {\"unrelated\":true}\n\n")
	}))
	defer a.Close()
	b := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/event-stream")
		fmt.Fprint(w, "data: {\"choices\":[{\"delta\":{\"content\":\"valid\"}}]}\n\ndata: {\"choices\":[{\"delta\":{},\"finish_reason\":\"stop\"}]}\n\ndata: [DONE]\n\n")
	}))
	defer b.Close()
	x, y := provider("a", a, caps(), core.VerifiedFree), provider("b", b, caps(), core.VerifiedFree)
	y.Priority = 10
	g := gateway(t, x, y)
	w := call(g, "POST", "/v1/chat/completions", `{"model":"shared-model","messages":[{"role":"user","content":"Hi"}],"stream":true}`, true)
	if w.Code != 200 || !strings.Contains(w.Body.String(), "valid") || strings.Contains(w.Body.String(), "unrelated") {
		t.Fatal(w.Code, w.Body.String())
	}
	h := g.routing.History()
	if len(h) != 2 || !h[0].Success || h[1].Success {
		t.Fatalf("%+v", h)
	}
}
func TestNestedBillingAndNoStoredOrOpaqueBridge(t *testing.T) {
	base := `{"model":"p","messages":[{"role":"user","content":"x"}],"tools":[{"type":"function","function":{"name":"x","plugins":["paid"]}}]}`
	if _, e := parseRequest([]byte(base), false); e == nil {
		t.Fatal("nested extension accepted")
	}
	p, e := parseRequest([]byte(`{"model":"p","input":[{"type":"reasoning","id":"rs_1","encrypted_content":"opaque"}]}`), true)
	if e != nil || p.bridgeError == nil {
		t.Fatal("opaque reasoning must not translate", e, p.bridgeError)
	}
}
func TestOpaqueReasoningPinsNativeOffering(t *testing.T) {
	var countA, countB atomic.Int32
	a := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		countA.Add(1)
		fmt.Fprint(w, `{"object":"response","status":"completed","output":[{"type":"reasoning","id":"rs_a","encrypted_content":"opaque_from_a"}]}`)
	}))
	defer a.Close()
	b := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		countB.Add(1)
		fmt.Fprint(w, `{"object":"response","status":"completed","output":[]}`)
	}))
	defer b.Close()
	c := caps()
	c.Responses = true
	x, y := provider("a", a, c, core.VerifiedFree), provider("b", b, c, core.VerifiedFree)
	y.Priority = 10
	g := gateway(t, x, y)
	w := call(g, "POST", "/v1/responses", `{"model":"shared-model","input":"hi"}`, true)
	if w.Code != 200 || countA.Load() != 1 {
		t.Fatal(w.Code, w.Body.String())
	}
	if e := g.preferences.apply("shared-model", preference{"b", "upstream-b"}); e != nil {
		t.Fatal(e)
	}
	w = call(g, "POST", "/v1/responses", `{"model":"shared-model","input":[{"type":"reasoning","id":"rs_a","encrypted_content":"opaque_from_a"},{"role":"user","content":"next"}]}`, true)
	if w.Code != 200 || countA.Load() != 2 || countB.Load() != 0 {
		t.Fatal(w.Code, w.Body.String(), countA.Load(), countB.Load())
	}
	w = call(g, "POST", "/v1/responses", `{"model":"shared-model","input":[{"type":"reasoning","id":"rs_a","encrypted_content":"unrecognized"}]}`, true)
	if w.Code != 400 || countB.Load() != 0 {
		t.Fatal(w.Code, w.Body.String())
	}
}
func TestCustomClientToolNativeOnly(t *testing.T) {
	p, e := parseRequest([]byte(`{"model":"p","input":"hi","tools":[{"type":"custom","name":"apply_patch","format":{"type":"grammar","syntax":"lark","definition":"start: \"x\""}}]}`), true)
	if e != nil || !p.req.Tools || p.bridgeError == nil {
		t.Fatal(e, p.bridgeError)
	}
	if _, e := parseRequest([]byte(`{"model":"p","input":"hi","tools":[{"type":"web_search"}]}`), true); e == nil {
		t.Fatal("hosted tool accepted")
	}
}
func TestCodexResponsesCompatibilityAndNamespaceValidation(t *testing.T) {
	payload := `{
		"model":"auto",
		"input":[{"type":"message","role":"user","content":[{"type":"input_text","text":"hi"}]}],
		"client_metadata":{"codex_version":"0.180.0"},
		"reasoning":{"summary":"auto"},
		"include":["reasoning.encrypted_content"],
		"tools":[
			{"type":"function","name":"exec_command","description":"run","parameters":{"type":"object"},"strict":false},
			{"type":"namespace","name":"message_user","description":"ask","tools":[
				{"type":"function","name":"request_user_input","description":"ask","parameters":{"type":"object"},"strict":false}
			]}
		]
	}`
	p, err := parseRequest([]byte(payload), true)
	if err != nil {
		t.Fatalf("expected Codex v0.180.0 payload to parse, got %v", err)
	}
	if p.bridgeError != nil {
		t.Fatalf("expected Codex v0.180.0 payload to bridge cleanly, got %v", p.bridgeError)
	}
	tools := asArray(p.bridge["tools"])
	if len(tools) != 1 || stringField(asObject(asObject(tools[0])["function"]), "name") != "exec_command" {
		t.Fatalf("expected only top-level function tool after skipping namespace, got %#v", tools)
	}

	// Hosted tool nested inside a namespace must still be rejected.
	bad := `{"model":"auto","input":"hi","tools":[{"type":"namespace","name":"bad","tools":[{"type":"web_search"}]}]}`
	if _, err := parseRequest([]byte(bad), true); err == nil {
		t.Fatal("hosted web_search inside namespace must be rejected")
	}
}
func TestMaxAttemptsHeaderPreventsBenchmarkFallback(t *testing.T) {
	var countA, countB atomic.Int32
	a := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { countA.Add(1); w.WriteHeader(503) }))
	defer a.Close()
	b := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		countB.Add(1)
		fmt.Fprint(w, `{"choices":[{"message":{"content":"ok"}}]}`)
	}))
	defer b.Close()
	x, y := provider("a", a, caps(), core.VerifiedFree), provider("b", b, caps(), core.VerifiedFree)
	y.Priority = 10
	g := gateway(t, x, y)
	r := httptest.NewRequest("POST", "/v1/chat/completions", strings.NewReader(chatReq))
	r.Header.Set("Authorization", "Bearer "+testToken)
	r.Header.Set("Content-Type", "application/json")
	r.Header.Set("X-OLR-Max-Attempts", "1")
	w := httptest.NewRecorder()
	g.ServeHTTP(w, r)
	if w.Code != 503 || countA.Load() != 1 || countB.Load() != 0 {
		t.Fatal(w.Code, countA.Load(), countB.Load())
	}
}
func TestConcurrencyLimitAndLongStream(t *testing.T) {
	entered := make(chan struct{}, 4)
	release := make(chan struct{})
	u := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		entered <- struct{}{}
		<-release
		w.Header().Set("Content-Type", "text/event-stream")
		for i := 0; i < 32; i++ {
			fmt.Fprint(w, "data: {\"choices\":[{\"delta\":{\"content\":\"x\"}}]}\n\n")
			w.(http.Flusher).Flush()
		}
		fmt.Fprint(w, "data: {\"choices\":[{\"delta\":{},\"finish_reason\":\"stop\"}]}\n\ndata: [DONE]\n\n")
	}))
	defer u.Close()
	g := gateway(t, provider("p", u, caps(), core.VerifiedFree))
	g.sem = make(chan struct{}, 4)
	const body = `{"model":"shared-model","messages":[{"role":"user","content":"Hi"}],"stream":true}`
	results := make(chan int, 4)
	for i := 0; i < 4; i++ {
		go func() {
			w := call(g, "POST", "/v1/chat/completions", body, true)
			if w.Code == 200 && strings.Count(w.Body.String(), "\"content\":\"x\"") != 32 {
				results <- 999
				return
			}
			results <- w.Code
		}()
	}
	for i := 0; i < 4; i++ {
		select {
		case <-entered:
		case <-time.After(2 * time.Second):
			close(release)
			t.Fatal("upstream did not receive expected concurrent requests")
		}
	}
	fifth := call(g, "POST", "/v1/chat/completions", body, true)
	close(release)
	if fifth.Code != 429 {
		t.Fatal(fifth.Code)
	}
	for i := 0; i < 4; i++ {
		if x := <-results; x != 200 {
			t.Fatal(x)
		}
	}
}

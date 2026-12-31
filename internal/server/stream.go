package server

import (
	"bufio"
	"errors"
	"fmt"
	"io"
	"net/http"
	"openllmrouter/internal/core"
	"strings"
	"time"
)

type sseEvent struct {
	raw  string
	data string
}
type sseReader struct {
	scanner *bufio.Scanner
	total   int
}

func newSSEReader(r io.Reader) *sseReader {
	sc := bufio.NewScanner(r)
	sc.Buffer(make([]byte, 16<<10), 1<<20)
	return &sseReader{scanner: sc}
}
func (r *sseReader) next() (sseEvent, error) {
	var raw, data strings.Builder
	for r.scanner.Scan() {
		line := strings.TrimSuffix(r.scanner.Text(), "\r")
		r.total += len(line) + 1
		if r.total > 64<<20 {
			return sseEvent{}, errors.New("upstream stream exceeds 64 MiB")
		}
		if raw.Len()+len(line) > 2<<20 {
			return sseEvent{}, errors.New("SSE event too large")
		}
		if line == "" {
			if data.Len() > 0 {
				return sseEvent{raw.String() + "\n", strings.TrimSuffix(data.String(), "\n")}, nil
			}
			raw.Reset()
			continue
		}
		raw.WriteString(line + "\n")
		if strings.HasPrefix(line, "data:") {
			data.WriteString(strings.TrimPrefix(strings.TrimPrefix(line, "data:"), " ") + "\n")
		}
	}
	if err := r.scanner.Err(); err != nil {
		return sseEvent{}, err
	}
	if data.Len() > 0 {
		return sseEvent{}, errors.New("unterminated SSE event")
	}
	return sseEvent{}, io.EOF
}
func observeUsage(m object, at *core.Attempt) {
	if u := asObject(m["usage"]); u != nil {
		at.OutputTokens = numberField(u, "completion_tokens")
		if n := numberField(u, "output_tokens"); n > 0 {
			at.OutputTokens = n
		}
	}
	if r := asObject(m["response"]); r != nil {
		if u := asObject(r["usage"]); u != nil {
			at.OutputTokens = numberField(u, "output_tokens")
		}
	}
}
func observe(m object, at *core.Attempt, start time.Time) {
	if at.TTFT == 0 {
		kind := stringField(m, "type")
		if (kind == "response.output_text.delta" || kind == "response.function_call_arguments.delta" || kind == "response.refusal.delta" || kind == "response.reasoning_text.delta" || kind == "response.reasoning_summary_text.delta") && stringField(m, "delta") != "" {
			at.TTFT = time.Since(start)
		}
		for _, v := range asArray(m["choices"]) {
			delta := asObject(asObject(v)["delta"])
			if stringField(delta, "content") != "" || stringField(delta, "reasoning_content") != "" || stringField(delta, "refusal") != "" {
				at.TTFT = time.Since(start)
				break
			}
			for _, t := range asArray(delta["tool_calls"]) {
				if stringField(asObject(asObject(t)["function"]), "arguments") != "" {
					at.TTFT = time.Since(start)
					break
				}
			}
		}
	}
	observeUsage(m, at)
}
func nativeStreamEvent(m object, first bool) bool {
	kind := stringField(m, "type")
	if first {
		return kind == "response.created" && asObject(m["response"]) != nil
	}
	return strings.HasPrefix(kind, "response.")
}
func chatStreamEvent(m object) bool {
	a, ok := m["choices"].([]any)
	if !ok {
		return false
	}
	for _, v := range a {
		c := asObject(v)
		if c == nil || asObject(c["delta"]) == nil {
			return false
		}
	}
	return true
}

type streamResult struct {
	committed  bool
	err        error
	affinities []string
}

func streamResponse(w http.ResponseWriter, res *http.Response, p parsed, model string, bridge bool, a *core.Attempt, start time.Time) streamResult {
	fl, ok := w.(http.Flusher)
	if !ok {
		return streamResult{err: errors.New("streaming not supported by server")}
	}
	if !strings.Contains(strings.ToLower(res.Header.Get("Content-Type")), "text/event-stream") {
		return streamResult{err: errors.New("upstream did not return SSE")}
	}
	reader := newSSEReader(res.Body)
	first, e := reader.next()
	if e != nil {
		return streamResult{err: e}
	}
	if first.data == "[DONE]" {
		return streamResult{err: errors.New("upstream empty stream")}
	}
	m, e := parseObject([]byte(first.data))
	if e != nil || m["error"] != nil || stringField(m, "type") == "error" || stringField(m, "type") == "response.failed" {
		return streamResult{err: errors.New("invalid or failed initial stream event")}
	}
	native := p.body["input"] != nil && !bridge
	if native && !nativeStreamEvent(m, true) || !native && !chatStreamEvent(m) {
		return streamResult{err: errors.New("upstream returned unexpected stream protocol")}
	}
	observe(m, a, start)
	w.Header().Set("Content-Type", "text/event-stream")
	w.Header().Set("Cache-Control", "no-cache, no-transform")
	w.Header().Set("X-Accel-Buffering", "no")
	w.WriteHeader(http.StatusOK)
	result := streamResult{committed: true}
	var bs *bridgeStream
	finishedChat := false
	if bridge {
		bs = newBridgeStream(w, fl.Flush, model, p.body)
		bs.start()
	}
	emit := func(ev sseEvent, m object) (done bool, err error) {
		if ev.data == "[DONE]" {
			if !native && !finishedChat {
				return false, errors.New("chat stream ended before finish_reason")
			}
			if bridge {
				return true, bs.complete()
			}
			if native {
				return false, errors.New("native Responses stream ended without terminal event")
			}
			_, e := io.WriteString(w, ev.raw)
			fl.Flush()
			return true, e
		}
		if m["error"] != nil || stringField(m, "type") == "error" || stringField(m, "type") == "response.failed" {
			return false, errors.New("upstream stream failed")
		}
		if native && !nativeStreamEvent(m, false) || !native && !chatStreamEvent(m) {
			return false, errors.New("invalid upstream stream event")
		}
		for _, v := range asArray(m["choices"]) {
			if stringField(asObject(v), "finish_reason") != "" {
				finishedChat = true
			}
		}
		observe(m, a, start)
		if bridge {
			return false, bs.consume(m)
		}
		_, e := io.WriteString(w, ev.raw)
		fl.Flush()
		if e != nil {
			return false, e
		}

		kind := stringField(m, "type")
		if native {
			if kind == "response.output_item.done" {
				if k := reasoningKey(asObject(m["item"])); k != "" {
					result.affinities = append(result.affinities, k)
				}
			}
			if kind == "response.completed" || kind == "response.incomplete" {
				result.affinities = append(result.affinities, reasoningKeys(asObject(m["response"])["output"])...)
			}
		}
		return kind == "response.completed" || kind == "response.incomplete", nil
	}
	fail := func(err error) streamResult {
		if bridge {
			bs.event("error", object{"code": "upstream_stream_error", "message": "Upstream stream interrupted", "param": nil})
		} else if native {
			_, _ = io.WriteString(w, "event: error\ndata: {\"type\":\"error\",\"code\":\"upstream_stream_error\",\"message\":\"Upstream stream interrupted\"}\n\n")
			fl.Flush()
		} else {
			_, _ = io.WriteString(w, "data: {\"error\":{\"code\":\"upstream_stream_error\",\"message\":\"Upstream stream interrupted\"}}\n\n")
			fl.Flush()
		}
		result.err = err
		return result
	}
	if done, e := emit(first, m); e != nil {
		return fail(e)
	} else if done {
		return result
	}
	for {
		ev, e := reader.next()
		if e != nil {
			return fail(fmt.Errorf("stream interrupted before terminal event: %w", e))
		}
		var obj object
		if ev.data != "[DONE]" {
			obj, e = parseObject([]byte(ev.data))
			if e != nil {
				return fail(e)
			}
		}
		done, e := emit(ev, obj)
		if e != nil {
			return fail(e)
		}
		if done {
			return result
		}
	}
}

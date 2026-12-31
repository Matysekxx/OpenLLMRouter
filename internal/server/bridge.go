package server

import (
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"strings"
	"time"
)

func uid(prefix string) string {
	b := make([]byte, 16)
	if _, e := rand.Read(b); e != nil {
		return fmt.Sprintf("%s%d", prefix, time.Now().UnixNano())
	}
	return prefix + hex.EncodeToString(b)
}

func usageResponse(v any) object {
	u := asObject(v)
	if u == nil {
		return nil
	}
	input, output := numberField(u, "prompt_tokens"), numberField(u, "completion_tokens")
	reasoning := numberField(asObject(u["completion_tokens_details"]), "reasoning_tokens")
	cache := numberField(asObject(u["prompt_tokens_details"]), "cached_tokens")
	return object{"input_tokens": input, "output_tokens": output, "total_tokens": input + output, "input_tokens_details": object{"cached_tokens": cache}, "output_tokens_details": object{"reasoning_tokens": reasoning}}
}
func responseObject(id, model, status string, created int64, out []any, usage any, request object) object {
	r := object{"id": id, "object": "response", "created_at": created, "status": status, "model": model, "output": out, "usage": usage, "error": nil, "incomplete_details": nil, "instructions": request["instructions"], "metadata": object{}, "parallel_tool_calls": true, "tools": []any{}, "tool_choice": "auto", "temperature": 1, "top_p": 1, "text": object{"format": object{"type": "text"}}, "store": false}
	for _, k := range []string{"metadata", "parallel_tool_calls", "tools", "tool_choice", "temperature", "top_p", "text", "reasoning", "max_output_tokens"} {
		if v, ok := request[k]; ok {
			r[k] = v
		}
	}
	return r
}
func bridgeNonStream(b []byte, model string, request object) ([]byte, int, error) {
	m, e := parseObject(b)
	if e != nil {
		return nil, 0, e
	}
	choices := asArray(m["choices"])
	if len(choices) != 1 {
		return nil, 0, fmt.Errorf("upstream returned %d choices", len(choices))
	}
	c := asObject(choices[0])
	msg := asObject(c["message"])
	if msg == nil {
		return nil, 0, fmt.Errorf("missing assistant message")
	}
	output := []any{}
	if s := stringField(msg, "content"); s != "" {
		output = append(output, object{"id": uid("msg_"), "type": "message", "role": "assistant", "status": "completed", "content": []any{object{"type": "output_text", "text": s, "annotations": []any{}}}})
	}
	if s := stringField(msg, "refusal"); s != "" {
		output = append(output, object{"id": uid("msg_"), "type": "message", "role": "assistant", "status": "completed", "content": []any{object{"type": "refusal", "refusal": s}}})
	}
	for _, v := range asArray(msg["tool_calls"]) {
		t := asObject(v)
		f := asObject(t["function"])
		if stringField(t, "id") == "" || stringField(f, "name") == "" {
			return nil, 0, fmt.Errorf("invalid tool call")
		}
		output = append(output, object{"id": uid("fc_"), "type": "function_call", "status": "completed", "call_id": t["id"], "name": f["name"], "arguments": stringField(f, "arguments")})
	}
	status := "completed"
	var incomplete any
	switch stringField(c, "finish_reason") {
	case "length":
		status = "incomplete"
		incomplete = object{"reason": "max_output_tokens"}
	case "content_filter":
		status = "incomplete"
		incomplete = object{"reason": "content_filter"}
	}
	if status == "incomplete" {
		for _, v := range output {
			asObject(v)["status"] = "incomplete"
		}
	}
	res := responseObject(uid("resp_"), model, status, time.Now().Unix(), output, usageResponse(m["usage"]), request)
	res["incomplete_details"] = incomplete
	if m["usage"] == nil {
		res["usage"] = nil
	}
	data, e := json.Marshal(res)
	return data, numberField(asObject(m["usage"]), "completion_tokens"), e
}

type streamItem struct {
	id, kind, name, callID string
	text, args             strings.Builder
	index                  int
	announced              bool
}
type bridgeStream struct {
	w          io.Writer
	flush      func()
	request    object
	id, model  string
	created    int64
	seq        int
	items      []*streamItem
	text       *streamItem
	refusal    *streamItem
	tools      map[int]*streamItem
	usage      any
	finish     string
	totalBytes int
	started    bool
	err        error
}

func newBridgeStream(w io.Writer, flush func(), model string, request object) *bridgeStream {
	return &bridgeStream{w: w, flush: flush, request: request, id: uid("resp_"), model: model, created: time.Now().Unix(), items: []*streamItem{}, tools: map[int]*streamItem{}}
}
func (s *bridgeStream) event(t string, data object) {
	if s.err != nil {
		return
	}
	data["type"] = t
	data["sequence_number"] = s.seq
	s.seq++
	b, e := json.Marshal(data)
	if e != nil {
		s.err = e
		return
	}
	_, s.err = fmt.Fprintf(s.w, "event: %s\ndata: %s\n\n", t, b)
	if s.err == nil {
		s.flush()
	}
}
func (s *bridgeStream) start() {
	if s.started {
		return
	}
	s.started = true
	r := responseObject(s.id, s.model, "in_progress", s.created, []any{}, nil, s.request)
	s.event("response.created", object{"response": r})
	s.event("response.in_progress", object{"response": r})
}
func (s *bridgeStream) addItem(kind string) *streamItem {
	prefix := "msg_"
	if kind == "function_call" {
		prefix = "fc_"
	}
	i := &streamItem{id: uid(prefix), kind: kind, index: len(s.items)}
	s.items = append(s.items, i)
	return i
}
func (i *streamItem) object(status string, empty bool) object {
	if i.kind == "function_call" {
		args := i.args.String()
		if empty {
			args = ""
		}
		return object{"id": i.id, "type": "function_call", "status": status, "call_id": i.callID, "name": i.name, "arguments": args}
	}
	content := []any{}
	if !empty {
		if i.kind == "refusal" {
			content = append(content, object{"type": "refusal", "refusal": i.text.String()})
		} else {
			content = append(content, object{"type": "output_text", "text": i.text.String(), "annotations": []any{}})
		}
	}
	return object{"id": i.id, "type": "message", "role": "assistant", "status": status, "content": content}
}
func (s *bridgeStream) textDelta(kind, delta string) {
	p := &s.text
	if kind == "refusal" {
		p = &s.refusal
	}
	if *p == nil {
		*p = s.addItem(kind)
		i := *p
		i.announced = true
		s.event("response.output_item.added", object{"output_index": i.index, "item": i.object("in_progress", true)})
		part := object{"type": "output_text", "text": "", "annotations": []any{}}
		if kind == "refusal" {
			part = object{"type": "refusal", "refusal": ""}
		}
		s.event("response.content_part.added", object{"item_id": i.id, "output_index": i.index, "content_index": 0, "part": part})
	}
	i := *p
	i.text.WriteString(delta)
	t := "response.output_text.delta"
	if kind == "refusal" {
		t = "response.refusal.delta"
	}
	s.event(t, object{"item_id": i.id, "output_index": i.index, "content_index": 0, "delta": delta})
}
func (s *bridgeStream) toolDelta(v any) error {
	t := asObject(v)
	idxRaw, ok := t["index"].(json.Number)
	if !ok {
		return fmt.Errorf("tool index missing or invalid")
	}
	rawIdx, e := idxRaw.Int64()
	if e != nil || rawIdx < 0 || rawIdx > 128 {
		return fmt.Errorf("invalid tool index")
	}
	idx := int(rawIdx)
	if idx > 128 {
		return fmt.Errorf("tool index exceeds limit")
	}
	i := s.tools[idx]
	if i == nil {
		i = s.addItem("function_call")
		s.tools[idx] = i
	}
	f := asObject(t["function"])
	name := stringField(f, "name")
	call := stringField(t, "id")
	args := stringField(f, "arguments")
	if call != "" {
		if i.announced && call != i.callID {
			return fmt.Errorf("tool ID changed")
		}
		i.callID = call
	}
	if name != "" {
		if i.announced && name != i.name {
			return fmt.Errorf("split tool name unsupported")
		}
		if name != i.name {
			i.name += name
		}
	}
	if !i.announced {
		i.args.WriteString(args)
		if i.callID != "" && i.name != "" && i.args.Len() > 0 {
			i.announced = true
			s.event("response.output_item.added", object{"output_index": i.index, "item": i.object("in_progress", true)})
			if i.args.Len() != 0 {
				s.event("response.function_call_arguments.delta", object{"item_id": i.id, "output_index": i.index, "delta": i.args.String()})
			}
		}
	} else if args != "" {
		i.args.WriteString(args)
		s.event("response.function_call_arguments.delta", object{"item_id": i.id, "output_index": i.index, "delta": args})
	}
	return nil
}
func (s *bridgeStream) consume(m object) error {
	if m["error"] != nil {
		return fmt.Errorf("upstream stream error")
	}
	c := asArray(m["choices"])
	if len(c) > 1 {
		return fmt.Errorf("multiple chat choices unsupported")
	}
	if u := usageResponse(m["usage"]); u != nil && m["usage"] != nil {
		s.usage = u
	}
	if len(c) == 0 {
		return nil
	}
	ch := asObject(c[0])
	if v := stringField(ch, "finish_reason"); v != "" {
		s.finish = v
	}
	d := asObject(ch["delta"])
	if text := stringField(d, "content"); text != "" {
		s.totalBytes += len(text)
		s.textDelta("text", text)
	}
	if text := stringField(d, "refusal"); text != "" {
		s.totalBytes += len(text)
		s.textDelta("refusal", text)
	}
	for _, t := range asArray(d["tool_calls"]) {
		s.totalBytes += len(stringField(asObject(asObject(t)["function"]), "arguments"))
		if e := s.toolDelta(t); e != nil {
			return e
		}
	}
	if s.totalBytes > 16<<20 {
		return fmt.Errorf("translated stream exceeds 16 MiB")
	}
	return s.err
}
func (s *bridgeStream) complete() error {
	status := "completed"
	var incomplete any
	switch s.finish {
	case "length":
		status = "incomplete"
		incomplete = object{"reason": "max_output_tokens"}
	case "content_filter":
		status = "incomplete"
		incomplete = object{"reason": "content_filter"}
	}
	out := []any{}
	for _, i := range s.items {
		if !i.announced {
			if i.kind != "function_call" || i.callID == "" || i.name == "" {
				return fmt.Errorf("incomplete tool call")
			}
			i.announced = true
			s.event("response.output_item.added", object{"output_index": i.index, "item": i.object("in_progress", true)})
		}
		if i.kind == "function_call" {
			s.event("response.function_call_arguments.done", object{"item_id": i.id, "output_index": i.index, "arguments": i.args.String(), "name": i.name})
		} else {
			if i.kind == "refusal" {
				s.event("response.refusal.done", object{"item_id": i.id, "output_index": i.index, "content_index": 0, "refusal": i.text.String()})
			} else {
				s.event("response.output_text.done", object{"item_id": i.id, "output_index": i.index, "content_index": 0, "text": i.text.String(), "logprobs": []any{}})
			}
			item := i.object(status, false)
			s.event("response.content_part.done", object{"item_id": i.id, "output_index": i.index, "content_index": 0, "part": asArray(item["content"])[0]})
		}
		item := i.object(status, false)
		s.event("response.output_item.done", object{"output_index": i.index, "item": item})
		out = append(out, item)
	}
	r := responseObject(s.id, s.model, status, s.created, out, s.usage, s.request)
	r["incomplete_details"] = incomplete
	s.event("response."+status, object{"response": r})
	return s.err
}

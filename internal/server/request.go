package server

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"openllmrouter/internal/core"
	"strings"
)

type object = map[string]any
type parsed struct {
	body         object
	model        string
	stream       bool
	req          core.Requirements
	bridge       object
	bridgeError  error
	affinityKeys []string
}

func parseObject(b []byte) (object, error) {
	var m object
	d := json.NewDecoder(bytes.NewReader(b))
	d.UseNumber()
	if e := d.Decode(&m); e != nil || m == nil {
		return nil, errors.New("expected a JSON object")
	}
	var extra any
	if d.Decode(&extra) != io.EOF {
		return nil, errors.New("unexpected trailing data")
	}
	return m, nil
}
func stringField(m object, k string) string { s, _ := m[k].(string); return s }
func numberField(m object, k string) int {
	switch n := m[k].(type) {
	case json.Number:
		i, e := n.Int64()
		if e == nil && i >= 0 && i <= 1<<30 {
			return int(i)
		}
	case float64:
		if n >= 0 && n <= 1<<30 {
			return int(n)
		}
	}
	return 0
}
func asObject(v any) object { m, _ := v.(map[string]any); return m }
func asArray(v any) []any   { a, _ := v.([]any); return a }
func fields(s string) map[string]bool {
	m := map[string]bool{}
	for _, k := range strings.Fields(s) {
		m[k] = true
	}
	return m
}

var chatFields = fields("model messages stream stream_options tools tool_choice parallel_tool_calls temperature top_p max_tokens max_completion_tokens stop response_format seed frequency_penalty presence_penalty n reasoning_effort logprobs top_logprobs logit_bias user metadata")
var responseFields = fields("model input instructions stream tools tool_choice parallel_tool_calls temperature top_p max_output_tokens text reasoning include metadata client_metadata previous_response_id store background truncation prompt_cache_key safety_identifier")

func parseRequest(body []byte, responses bool) (parsed, error) {
	m, e := parseObject(body)
	if e != nil {
		return parsed{}, e
	}
	allowed := chatFields
	if responses {
		allowed = responseFields
	}
	for k := range m {
		if !allowed[k] {
			return parsed{}, fmt.Errorf("unsupported request field %q (provider extensions disabled in free-only mode)", k)
		}
	}
	if e := validateNested(m, responses); e != nil {
		return parsed{}, e
	}
	model := stringField(m, "model")
	if model == "" || len(model) > 512 {
		return parsed{}, errors.New("model must be a nonempty string")
	}
	p := parsed{body: m, model: model}
	if v, ok := m["stream"]; ok {
		var b bool
		b, ok = v.(bool)
		if !ok {
			return p, errors.New("stream must be boolean")
		}
		p.stream = b
	}
	if v, ok := m["tools"]; ok && v != nil {
		a, ok := v.([]any)
		if !ok {
			return p, errors.New("tools must be an array")
		}
		for _, t := range a {
			o := asObject(t)
			if stringField(o, "type") != "function" && !(responses && (stringField(o, "type") == "custom" || stringField(o, "type") == "namespace")) {
				return p, errors.New("only client function/custom tools are allowed; hosted tools disabled")
			}
			if e := validateTool(o, responses); e != nil {
				return p, e
			}
		}
		p.req.Tools = len(a) > 0
	}
	if v, ok := m["tool_choice"]; ok && v != nil {
		switch x := v.(type) {
		case string:
			if x != "auto" && x != "none" && x != "required" {
				return p, errors.New("unsupported tool_choice")
			}
		case map[string]any:
			if stringField(x, "type") != "function" && !(responses && stringField(x, "type") == "custom") {
				return p, errors.New("only client function/custom tools are allowed; hosted tools disabled")
			}
		default:
			return p, errors.New("invalid tool_choice")
		}
	}
	if responses {
		if m["previous_response_id"] != nil {
			return p, errors.New("stateful previous_response_id is not supported by this router; resend complete input")
		}
		if v, ok := m["background"]; ok && v != false {
			return p, errors.New("background responses are not supported")
		}
		if v, ok := m["store"]; ok && v != false {
			return p, errors.New("stored responses are not supported; use store:false")
		}
		m["store"] = false
		if _, ok := m["input"]; !ok {
			return p, errors.New("input is required")
		}
		if a, ok := m["input"].([]any); ok {
			for _, v := range a {
				o := asObject(v)
				if o == nil {
					return p, errors.New("invalid input item")
				}
				if e := validateMessage(o, true); e != nil {
					return p, e
				}
				switch stringField(o, "type") {
				case "", "message":
					if e := inspectContent(o["content"], &p.req, true); e != nil {
						return p, e
					}
				case "function_call", "function_call_output", "custom_tool_call", "custom_tool_call_output":
					p.req.Tools = true
				case "reasoning":
					p.req.Reasoning = true
					key := reasoningKey(o)
					if key == "" {
						return p, errors.New("prior reasoning item lacks a stable ID or encrypted content")
					}
					p.affinityKeys = append(p.affinityKeys, key)
				default:
					return p, errors.New("unsupported input item type (hosted tools and attachments disabled)")
				}
			}
		} else if _, ok := m["input"].(string); !ok {
			return p, errors.New("input must be a string or item array")
		}
		if r := asObject(m["reasoning"]); r != nil && stringField(r, "effort") != "" && stringField(r, "effort") != "none" {
			p.req.Reasoning = true
		}
		if t := asObject(m["text"]); t != nil {
			if f := asObject(t["format"]); f != nil && stringField(f, "type") != "text" {
				p.req.Structured = true
			}
		}
		p.bridge, p.bridgeError = bridgeRequest(m)
	} else {
		a, ok := m["messages"].([]any)
		if !ok || len(a) == 0 {
			return p, errors.New("messages must be a nonempty array")
		}
		for _, v := range a {
			o := asObject(v)
			if o == nil {
				return p, errors.New("invalid message")
			}
			if e := validateMessage(o, false); e != nil {
				return p, e
			}
			switch stringField(o, "role") {
			case "system", "developer", "user", "assistant", "tool":
			default:
				return p, errors.New("unsupported message role")
			}
			if e := inspectContent(o["content"], &p.req, false); e != nil {
				return p, e
			}
			if len(asArray(o["tool_calls"])) > 0 || stringField(o, "role") == "tool" {
				p.req.Tools = true
			}
		}
		if f := asObject(m["response_format"]); f != nil && stringField(f, "type") != "text" {
			p.req.Structured = true
		}
		if s := stringField(m, "reasoning_effort"); s != "" && s != "none" {
			p.req.Reasoning = true
		}
	}
	// Context estimated conservatively as bytes of input text + output budget.
	// Not a tokenizer; a deliberately conservative filter, not billing telemetry.
	input, _ := json.Marshal(m["messages"])
	if responses {
		input, _ = json.Marshal(m["input"])
	}
	inst := stringField(m, "instructions")
	out := numberField(m, "max_output_tokens")
	if !responses {
		out = numberField(m, "max_completion_tokens")
		if out == 0 {
			out = numberField(m, "max_tokens")
		}
	}
	tools, _ := json.Marshal(m["tools"])
	p.req.Context = len(input) + len(inst) + len(tools) + out
	return p, nil
}
func inspectContent(v any, r *core.Requirements, response bool) error {
	if v == nil {
		return nil
	}
	if _, ok := v.(string); ok {
		return nil
	}
	a, ok := v.([]any)
	if !ok {
		return errors.New("invalid message content")
	}
	for _, p := range a {
		m := asObject(p)
		if e := validatePart(m, response); e != nil {
			return e
		}
		switch stringField(m, "type") {
		case "text", "input_text", "output_text", "refusal":
		case "image_url", "input_image":
			r.Vision = true
			if response && m["file_id"] != nil {
				return errors.New("file references are not allowed")
			}
		default:
			return errors.New("only text and image message parts are supported")
		}
	}
	return nil
}
func bridgeRequest(m object) (object, error) {
	// Deliberately limited to stateless text/image and client function tools.
	// include (reasoning.encrypted_content) and reasoning.summary are treated as
	// best-effort hints ignored by the Chat Completions bridge.
	// prompt_cache_key is a caching hint, not output semantics; the bridge intentionally does not forward it.
	for _, k := range []string{"safety_identifier"} {
		if m[k] != nil {
			return nil, fmt.Errorf("%s requires native Responses", k)
		}
	}
	if v := stringField(m, "truncation"); v != "" && v != "disabled" {
		return nil, errors.New("automatic truncation needs native Responses")
	}
	if t := asObject(m["text"]); t != nil {
		for k := range t {
			if k != "format" {
				return nil, errors.New("text options need native Responses")
			}
		}
	}
	a := []any{}
	if s := stringField(m, "instructions"); s != "" {
		a = append(a, object{"role": "system", "content": s})
	}
	if s, ok := m["input"].(string); ok {
		a = append(a, object{"role": "user", "content": s})
	} else {
		for _, v := range asArray(m["input"]) {
			o := asObject(v)
			switch stringField(o, "type") {
			case "", "message":
				role := stringField(o, "role")
				switch role {
				case "system", "developer", "user", "assistant":
				default:
					return nil, errors.New("unsupported input role")
				}
				if role == "developer" {
					role = "system"
				}
				c := o["content"]
				if parts, ok := c.([]any); ok {
					converted := []any{}
					for _, part := range parts {
						p := asObject(part)
						switch stringField(p, "type") {
						case "text", "input_text", "output_text":
							converted = append(converted, object{"type": "text", "text": stringField(p, "text")})
						case "input_image":
							if stringField(p, "image_url") == "" {
								return nil, errors.New("image must use URL")
							}
							image := object{"url": stringField(p, "image_url")}
							if s := stringField(p, "detail"); s != "" {
								image["detail"] = s
							}
							converted = append(converted, object{"type": "image_url", "image_url": image})
						case "refusal":
							converted = append(converted, object{"type": "text", "text": stringField(p, "refusal")})
						default:
							return nil, errors.New("unsupported content in bridge")
						}
					}
					c = converted
				}
				a = append(a, object{"role": role, "content": c})
			case "function_call":
				id, name, args := stringField(o, "call_id"), stringField(o, "name"), stringField(o, "arguments")
				if id == "" || name == "" {
					return nil, errors.New("function_call requires call_id and name")
				}
				t := object{"id": id, "type": "function", "function": object{"name": name, "arguments": args}}
				if len(a) > 0 {
					last := asObject(a[len(a)-1])
					if stringField(last, "role") == "assistant" {
						last["tool_calls"] = append(asArray(last["tool_calls"]), t)
						continue
					}
				}
				a = append(a, object{"role": "assistant", "content": nil, "tool_calls": []any{t}})
			case "function_call_output":
				if stringField(o, "call_id") == "" {
					return nil, errors.New("function_call_output requires call_id")
				}
				output, ok := o["output"].(string)
				if !ok {
					return nil, errors.New("bridge supports string tool output only")
				}
				a = append(a, object{"role": "tool", "tool_call_id": stringField(o, "call_id"), "content": output})
			case "reasoning":
				return nil, errors.New("opaque or prior reasoning items need native Responses")
			default:
				return nil, errors.New("unsupported input item")
			}
		}
	}
	if len(a) == 0 {
		return nil, errors.New("empty bridge messages")
	}
	out := object{"model": m["model"], "messages": a, "stream": m["stream"]}
	for _, k := range []string{"temperature", "top_p", "parallel_tool_calls"} {
		if v, ok := m[k]; ok {
			out[k] = v
		}
	}
	if v, ok := m["max_output_tokens"]; ok {
		out["max_completion_tokens"] = v
	}
	if r := asObject(m["reasoning"]); r != nil {
		if s := stringField(r, "effort"); s != "" && s != "none" {
			out["reasoning_effort"] = s
		}
	}
	if v, ok := m["tools"]; ok {
		tools := []any{}
		for _, item := range asArray(v) {
			t := asObject(item)
			switch stringField(t, "type") {
			case "namespace":
				// Codex v0.180.0 groups optional internal tools (message_user,
				// multi_agent_v1, goals) in namespace wrappers; skip them when
				// bridging to Chat Completions.
				continue
			case "function":
			default:
				return nil, errors.New("custom tools require native Responses; bridge supports function tools only")
			}
			f := object{}
			for _, k := range []string{"name", "description", "parameters", "strict"} {
				if v, ok := t[k]; ok {
					f[k] = v
				}
			}
			if stringField(f, "name") == "" {
				return nil, errors.New("function tool requires name")
			}
			tools = append(tools, object{"type": "function", "function": f})
		}
		if len(tools) > 0 {
			out["tools"] = tools
		}
	}
	if v, ok := m["tool_choice"]; ok {
		if t := asObject(v); t != nil {
			if stringField(t, "type") != "function" {
				return nil, errors.New("custom tool choice requires native Responses")
			}
			out["tool_choice"] = object{"type": "function", "function": object{"name": t["name"]}}
		} else {
			out["tool_choice"] = v
		}
	}
	if t := asObject(m["text"]); t != nil {
		if f := asObject(t["format"]); f != nil {
			switch stringField(f, "type") {
			case "json_schema":
				schema := object{}
				for _, k := range []string{"name", "description", "schema", "strict"} {
					if v, ok := f[k]; ok {
						schema[k] = v
					}
				}
				out["response_format"] = object{"type": "json_schema", "json_schema": schema}
			case "json_object":
				out["response_format"] = object{"type": "json_object"}
			case "text":
			default:
				return nil, errors.New("unsupported text format")
			}
		}
	}
	return out, nil
}
func withModel(m object, id string) []byte {
	n := object{}
	for k, v := range m {
		n[k] = v
	}
	n["model"] = id
	if n["stream"] == nil {
		delete(n, "stream")
	}
	b, _ := json.Marshal(n)
	return b
}

func withSingleToolCall(raw []byte) []byte {
	m, err := parseObject(raw)
	if err != nil {
		return raw
	}
	if tools, ok := m["tools"].([]any); ok && len(tools) > 0 {
		m["parallel_tool_calls"] = false
		b, err := json.Marshal(m)
		if err == nil {
			return b
		}
	}
	return raw
}

package server

import (
	"fmt"
)

func only(m object, allowed string) error {
	if m == nil {
		return fmt.Errorf("expected JSON object")
	}
	keys := fields(allowed)
	for k := range m {
		if !keys[k] {
			return fmt.Errorf("unsupported nested field %q", k)
		}
	}
	return nil
}
func validateTool(t object, responses bool) error {
	if responses {
		switch stringField(t, "type") {
		case "custom":
			if e := only(t, "type name description format"); e != nil {
				return e
			}
			if f := t["format"]; f != nil {
				if e := only(asObject(f), "type syntax definition"); e != nil {
					return e
				}
				kind := stringField(asObject(f), "type")
				if kind != "text" && kind != "grammar" {
					return fmt.Errorf("unsupported custom tool format")
				}
			}
			return nil
		case "namespace":
			if e := only(t, "type name description tools"); e != nil {
				return e
			}
			nested, ok := t["tools"].([]any)
			if !ok {
				return fmt.Errorf("namespace tools must be an array")
			}
			for _, item := range nested {
				nt := asObject(item)
				kind := stringField(nt, "type")
				if kind != "function" && kind != "custom" {
					return fmt.Errorf("only client function/custom tools are allowed inside namespace; hosted tools disabled")
				}
				if e := validateTool(nt, true); e != nil {
					return e
				}
			}
			return nil
		}
		return only(t, "type name description parameters strict")
	}
	if e := only(t, "type function"); e != nil {
		return e
	}
	return only(asObject(t["function"]), "name description parameters strict")
}
func validateMessage(m object, responses bool) error {
	if responses {
		switch stringField(m, "type") {
		case "", "message":
			return only(m, "type id status role content")
		case "function_call":
			return only(m, "type id status call_id name arguments")
		case "function_call_output", "custom_tool_call_output":
			return only(m, "type id status call_id output")
		case "custom_tool_call":
			return only(m, "type id status call_id name input")
		case "reasoning":
			return only(m, "type id status summary encrypted_content content")
		default:
			return fmt.Errorf("unsupported input item type")
		}
	}
	if e := only(m, "role content name tool_calls tool_call_id refusal"); e != nil {
		return e
	}
	if v, ok := m["tool_calls"]; ok && v != nil {
		a, ok := v.([]any)
		if !ok {
			return fmt.Errorf("invalid tool_calls")
		}
		for _, v := range a {
			t := asObject(v)
			if e := only(t, "id type function"); e != nil {
				return e
			}
			if stringField(t, "type") != "function" {
				return fmt.Errorf("unsupported tool call")
			}
			if e := only(asObject(t["function"]), "name arguments"); e != nil {
				return e
			}
		}
	}
	return nil
}
func validatePart(m object, responses bool) error {
	switch stringField(m, "type") {
	case "text":
		if responses {
			return fmt.Errorf("invalid Responses text part")
		}
		return only(m, "type text")
	case "input_text", "output_text":
		if !responses {
			return fmt.Errorf("invalid chat content part")
		}
		return only(m, "type text annotations")
	case "refusal":
		if !responses {
			return fmt.Errorf("invalid chat refusal part")
		}
		return only(m, "type refusal")
	case "image_url":
		if responses {
			return fmt.Errorf("invalid Responses image part")
		}
		if e := only(m, "type image_url"); e != nil {
			return e
		}
		return only(asObject(m["image_url"]), "url detail")
	case "input_image":
		if !responses {
			return fmt.Errorf("invalid chat image part")
		}
		return only(m, "type image_url detail")
	default:
		return fmt.Errorf("unsupported message part")
	}
}
func validateNested(m object, responses bool) error {
	for _, k := range []string{"max_tokens", "max_completion_tokens", "max_output_tokens"} {
		if v, ok := m[k]; ok && v != nil {
			if n := numberField(m, k); n < 1 || n > 1000000 {
				return fmt.Errorf("%s must be an integer between 1 and 1000000", k)
			}
		}
	}
	if m["max_tokens"] != nil && m["max_completion_tokens"] != nil {
		return fmt.Errorf("provide only one max token field")
	}

	if v, ok := m["n"]; ok {
		if numberField(m, "n") != 1 || v == nil {
			return fmt.Errorf("only one completion per request is supported")
		}
	}
	if v, ok := m["stream_options"]; ok && v != nil {
		o := asObject(v)
		if e := only(o, "include_usage"); e != nil {
			return e
		}
		if val, ok := o["include_usage"]; ok {
			if _, ok := val.(bool); !ok {
				return fmt.Errorf("invalid include_usage")
			}
		}
	}
	if v := m["tool_choice"]; asObject(v) != nil {
		o := asObject(v)
		if responses {
			if e := only(o, "type name"); e != nil {
				return e
			}
		} else {
			if e := only(o, "type function"); e != nil {
				return e
			}
			if e := only(asObject(o["function"]), "name"); e != nil {
				return e
			}
		}
	}
	if responses {
		if v := m["reasoning"]; v != nil {
			if e := only(asObject(v), "effort summary"); e != nil {
				return e
			}
		}
		if v := m["text"]; v != nil {
			o := asObject(v)
			if e := only(o, "format verbosity"); e != nil {
				return e
			}
			if f := o["format"]; f != nil {
				if e := only(asObject(f), "type name description schema strict"); e != nil {
					return e
				}
			}
		}
		if v := m["include"]; v != nil {
			a, ok := v.([]any)
			if !ok {
				return fmt.Errorf("include must be an array")
			}
			for _, v := range a {
				if v != "reasoning.encrypted_content" {
					return fmt.Errorf("unsupported include option")
				}
			}
		}
	} else if v := m["response_format"]; v != nil {
		o := asObject(v)
		if e := only(o, "type json_schema"); e != nil {
			return e
		}
		if j := o["json_schema"]; j != nil {
			if e := only(asObject(j), "name description schema strict"); e != nil {
				return e
			}
		}
	}
	return nil
}

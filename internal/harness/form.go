package harness

import (
	"cmp"
	"encoding/json"
	"maps"
	"slices"
	"strconv"
	"strings"

	"moshpit/internal/session"
)

// Keep provider field names and raw option values out of the terminal. A
// translated label, for example, need not match the value the tool expects.
type formField struct {
	session.Question
	name, kind, custom string
	values             []string
}

func (f *formField) option(label, value string, selected bool) {
	if selected {
		if !f.Multiple {
			f.Selected = nil
		}
		f.Selected = append(f.Selected, len(f.Options))
	}
	f.Options = append(f.Options, session.Option{Label: cmp.Or(label, value)})
	f.values = append(f.values, value)
}

func formQuestions(fields []formField) []session.Question {
	qs := make([]session.Question, len(fields))
	for i, f := range fields {
		qs[i] = f.Question
	}
	return qs
}

func formValues(fields []formField, answers []session.Answer) object {
	out := object{}
	for i, a := range answers {
		f := fields[i]
		values := make([]string, 0, len(a.Selected)+1)
		for _, index := range a.Selected {
			values = append(values, f.values[index])
		}
		if f.custom != "" && a.Text != "" {
			out[f.custom] = a.Text
		} else if a.Text != "" {
			values = append(values, a.Text)
		}
		switch {
		case f.kind == "array":
			out[f.name] = values
		case len(values) == 0:
			continue
		case f.kind == "boolean":
			out[f.name] = values[0] == "true"
		case f.Number != "":
			out[f.name], _ = strconv.ParseFloat(strings.TrimSpace(a.Text), 64)
		default:
			out[f.name] = values[0]
		}
	}
	return out
}

// ACP and Codex MCP elicitation share the flat JSON Schema form format.
// URL/authentication flows and nested structures are not text questions.
type elicitation struct {
	Mode, Message, ServerName string
	RequestedSchema           json.RawMessage
}

type schemaField struct {
	Type, Title, Description, Format                           string
	Enum, EnumNames                                            []string
	OneOf, AnyOf                                               []struct{ Const, Title string }
	Items                                                      *schemaField
	Default                                                    json.RawMessage
	Minimum, Maximum, MinLength, MaxLength, MinItems, MaxItems *float64
}

func (e elicitation) fields(openCode bool) []formField {
	var schema struct {
		Type       string
		Properties map[string]schemaField
		Required   []string
	}
	if e.Mode != "form" || json.Unmarshal(e.RequestedSchema, &schema) != nil || schema.Type != "object" {
		return nil
	}
	var fields []formField
	for _, name := range slices.Sorted(maps.Keys(schema.Properties)) {
		p := schema.Properties[name]
		f := formField{name: name, kind: p.Type}
		f.Header = e.ServerName
		label := cmp.Or(p.Title, name)
		if label == e.Message || p.Title == "" && e.Message != "" && len(schema.Properties) == 1 {
			label = ""
		}
		f.Text = strings.TrimSpace(e.Message + "\n" + label + "\n" + p.Description)
		f.Optional = !slices.Contains(schema.Required, name)
		switch p.Type {
		case "boolean":
			f.option("Yes", "true", string(p.Default) == "true")
			f.option("No", "false", string(p.Default) == "false")
		case "integer", "number":
			f.Number, f.Min, f.Max = p.Type, p.Minimum, p.Maximum
			if string(p.Default) != "null" {
				f.Prefill = string(p.Default)
			}
		case "string", "array":
			var defaults []string
			if p.Type == "array" {
				if p.Items == nil || p.Items.Type != "string" {
					return nil
				}
				f.Multiple, f.Min, f.Max = true, p.MinItems, p.MaxItems
				_ = json.Unmarshal(p.Default, &defaults)
				p = *p.Items
			} else {
				if p.Format == "password" || p.Format == "secret" {
					return nil
				}
				f.Min, f.Max = p.MinLength, p.MaxLength
				var value string
				if json.Unmarshal(p.Default, &value) == nil && string(p.Default) != "null" {
					defaults = []string{value}
				}
			}
			for i, value := range p.Enum {
				label := value
				if i < len(p.EnumNames) {
					label = p.EnumNames[i]
				}
				f.option(label, value, slices.Contains(defaults, value))
			}
			for _, opt := range append(p.OneOf, p.AnyOf...) {
				f.option(opt.Title, opt.Const, slices.Contains(defaults, opt.Const))
			}
			if len(f.Options) == 0 {
				if f.Multiple {
					return nil
				}
				if len(defaults) > 0 {
					f.Prefill = defaults[0]
				}
			}
		default:
			return nil
		}
		fields = append(fields, f)
	}
	if openCode {
		// OpenCode pairs a choice with an optional <name>_custom string.
		// Present it as Other but return the two native fields.
		choices := map[string]int{}
		var visible []formField
		for _, f := range fields {
			if i, ok := choices[f.name]; ok && f.Optional && f.kind == "string" && len(f.Options) == 0 {
				visible[i].AllowOther, visible[i].custom = true, f.name
				continue
			}
			if len(f.Options) > 0 {
				choices[f.name+"_custom"] = len(visible)
			}
			visible = append(visible, f)
		}
		return visible
	}
	return fields
}

func (w wire) elicit(id json.RawMessage, e elicitation, send func(object) error) error {
	fields := e.fields(w.live != nil && w.live.Agent == session.OpenCode)
	return w.ask(string(id), 0, formQuestions(fields), func(answers []session.Answer) error {
		result := object{"action": "cancel"}
		if len(answers) > 0 {
			result = object{"action": "accept", "content": formValues(fields, answers)}
		}
		return send(object{"jsonrpc": "2.0", "id": id, "result": result})
	})
}

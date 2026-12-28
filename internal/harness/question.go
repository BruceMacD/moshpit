package harness

import (
	"encoding/json"
	"strings"

	"moshpit/internal/session"
)

// Claude, Codex and Omp share the question/label shape but use different
// answer keys, multiple-choice flags and response envelopes.
type toolQuestion struct {
	ID, Header, Question                  string
	Options                               []session.Option
	MultiSelect, Multi, IsOther, IsSecret bool
}

func (w wire) piQuestion(f piFrame) error {
	var qs []session.Question
	var fields []formField
	switch {
	case f.Secret || f.Approval:
		// Never turn a secret or an unrecognized approval into a text prompt.
	case f.Method == "form":
		fields = ompForm(f.HTML)
		qs = formQuestions(fields)
	case f.Method == "ask":
		qs = toolQuestions(f.Questions, session.OMP)
	case f.Method == "input" || f.Method == "editor":
		qs = []session.Question{{Text: f.Title, Placeholder: f.Placeholder, Prefill: f.Prefill}}
	case f.Method == "select" && len(f.Options) > 0:
		q := session.Question{Text: f.Title}
		for i, label := range f.Options {
			option := session.Option{Label: label}
			if i < len(f.OptionDetails) {
				option.Description = f.OptionDetails[i].Description
			}
			q.Options = append(q.Options, option)
		}
		qs = []session.Question{q}
	}
	return w.ask(f.ID, f.Timeout, qs, func(answers []session.Answer) error {
		response := object{"type": "extension_ui_response", "id": f.ID}
		switch {
		case len(answers) == 0:
			response["cancelled"] = true
		case f.Method == "form":
			response["data"] = formValues(fields, answers)
		case f.Method == "ask":
			results := make([]object, len(answers))
			for i, a := range answers {
				selected := qs[i].Labels(session.Answer{Selected: a.Selected})
				results[i] = object{"id": f.Questions[i].ID, "selectedOptions": selected}
				if a.Text != "" {
					results[i]["customInput"] = a.Text
				}
			}
			response["answers"] = results
		default:
			response["value"] = qs[0].Labels(answers[0])[0]
		}
		return w.Encode(response)
	})
}

func toolQuestions(input []toolQuestion, agent int) []session.Question {
	qs := make([]session.Question, len(input))
	seen := make(map[string]bool)
	for i, f := range input {
		key := f.ID
		if agent == session.Claude {
			key = f.Question
		}
		if f.IsSecret || key == "" || seen[key] || strings.TrimSpace(f.Question) == "" {
			return nil
		}
		seen[key] = true
		qs[i] = session.Question{
			Header: f.Header, Text: f.Question, Options: f.Options,
			AllowOther: agent != session.Codex || f.IsOther,
			Multiple:   agent == session.Claude && f.MultiSelect || agent == session.OMP && f.Multi,
		}
	}
	return qs
}

func (w wire) claudeQuestion(id string, raw json.RawMessage) error {
	var input map[string]json.RawMessage
	var fields []toolQuestion
	if json.Unmarshal(raw, &input) != nil || json.Unmarshal(input["questions"], &fields) != nil {
		return w.claudeDecision(id, nil)
	}
	qs := toolQuestions(fields, session.Claude)
	return w.ask(id, 0, qs, func(answers []session.Answer) error {
		if len(answers) == 0 {
			return w.claudeDecision(id, nil)
		}
		values := make(map[string]string)
		for i, a := range answers {
			q := qs[i]
			values[q.Text] = strings.Join(q.Labels(a), ", ")
		}
		input["answers"], _ = json.Marshal(values)
		// Forward the original questions, including any previews and metadata.
		return w.claudeDecision(id, input)
	})
}

func (w wire) claudeDecision(id string, input any) error {
	decision := object{"behavior": "deny", "message": "Moshpit declined this request."}
	if input != nil {
		decision = object{"behavior": "allow", "updatedInput": input}
	}
	response := object{"subtype": "success", "request_id": id, "response": decision}
	return w.Encode(object{"type": "control_response", "response": response})
}

func (w wire) codexQuestion(f codexFrame, thread, turn string) error {
	var p struct {
		ThreadID, TurnID string
		Questions        []toolQuestion
		AutoResolutionMs int64
	}
	var qs []session.Question
	if json.Unmarshal(f.Params, &p) == nil && thread != "" && (p.ThreadID == "" || p.ThreadID == thread) &&
		(turn == "" || p.TurnID == "" || p.TurnID == turn) {
		qs = toolQuestions(p.Questions, session.Codex)
	}
	return w.ask(string(f.ID), p.AutoResolutionMs, qs, func(answers []session.Answer) error {
		values := object{}
		for i, a := range answers {
			values[p.Questions[i].ID] = object{"answers": qs[i].Labels(a)}
		}
		return w.Encode(object{"id": f.ID, "result": object{"answers": values}})
	})
}

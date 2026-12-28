package harness

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"path/filepath"
	"slices"
	"strings"

	"moshpit/internal/session"
)

type codexFrame struct {
	ID             json.RawMessage
	Method         string
	Result, Params json.RawMessage
	Error          *struct{ Message string }
}

// The command is authoritative. Parsed actions and proposed policy changes
// can each repeat the whole script and aren't part of an allow-once decision.
func codexApproval(method string, raw json.RawMessage) session.Approval {
	var p struct {
		Command, Cwd, EnvironmentID, Reason, Kind, GrantRoot string
		NetworkApprovalContext                               *struct{ Host, Protocol string }
		AdditionalPermissions                                map[string]json.RawMessage
		CommandActions                                       []struct{ Command string }
	}
	if json.Unmarshal(raw, &p) != nil {
		return session.Approval{Text: string(raw)}
	}
	a := session.Approval{Title: "Run this command?", Reason: p.Reason, Text: p.Command, IsCommand: p.Command != ""}
	var details []string
	switch {
	case method == "item/fileChange/requestApproval":
		a.Title = "Allow file changes?"
		if p.GrantRoot != "" {
			details = append(details, "Write access under "+p.GrantRoot)
		}
	case p.NetworkApprovalContext != nil:
		a.Title = "Allow network access?"
		n := p.NetworkApprovalContext
		target := n.Host
		if n.Protocol != "" {
			target = n.Protocol + "://" + n.Host
		}
		details = append(details, target)
	case p.Kind == "writeStdin":
		a.Title, a.IsCommand = "Send input to the terminal?", false
	case p.Command == "":
		a.Text = "Full command unavailable"
		for _, action := range p.CommandActions {
			if action.Command != "" {
				a.Text += "\n" + action.Command
			}
		}
	}
	if p.EnvironmentID != "" && p.EnvironmentID != "local" {
		details = append(details, "Environment  "+p.EnvironmentID)
	}
	if p.Cwd != "" {
		details = append(details, "In "+p.Cwd)
	}
	if permissions := approvalFields(p.AdditionalPermissions); permissions != "" {
		details = append(details, "Additional permissions", permissions)
	}
	a.Context = strings.Join(details, "\n")
	return a
}

func (w wire) nextCodex() (codexFrame, error) {
	return w.nextCodexInTurn("", "")
}

func (w wire) nextCodexInTurn(thread, turn string) (codexFrame, error) {
	for {
		var f codexFrame
		if err := w.Decode(&f); err != nil {
			return f, err
		}
		if f.Error != nil {
			return f, errors.New(f.Error.Message)
		}
		if f.ID == nil || f.Method == "" {
			return f, nil
		}
		// Do not leave an unattended turn waiting on a client-side decision.
		response := object{"id": f.ID}
		switch f.Method {
		case "item/commandExecution/requestApproval", "item/fileChange/requestApproval":
			decision := "decline"
			if w.approve != nil && w.approve(codexApproval(f.Method, f.Params)) {
				decision = "accept"
			}
			response["result"] = object{"decision": decision}
		case "item/permissions/requestApproval":
			response["result"] = object{"permissions": object{}, "scope": "turn"}
		case "item/tool/requestUserInput":
			if err := w.codexQuestion(f, thread, turn); err != nil {
				return f, err
			}
			continue
		case "mcpServer/elicitation/request":
			var p struct {
				elicitation
				ThreadID, TurnID string
			}
			if json.Unmarshal(f.Params, &p) != nil || thread == "" || p.ThreadID != thread ||
				(turn != "" && p.TurnID != "" && p.TurnID != turn) {
				p.elicitation = elicitation{}
			}
			if err := w.elicit(f.ID, p.elicitation, func(reply object) error { return w.Encode(reply) }); err != nil {
				return f, err
			}
			continue
		default:
			response["error"] = object{"code": -32601, "message": "Unsupported request: " + f.Method}
		}
		if err := w.Encode(response); err != nil {
			return f, err
		}
	}
}

func (w wire) codexCall(id int, method string, params object, result any) error {
	if err := w.Encode(object{"method": method, "id": id, "params": params}); err != nil {
		return err
	}
	for {
		f, err := w.nextCodex()
		if err != nil {
			return fmt.Errorf("%s: %w", method, err)
		}
		if string(f.ID) == fmt.Sprint(id) {
			return json.Unmarshal(f.Result, result)
		}
	}
}

func withCodex(ctx context.Context, dir string, experimental bool, fn func(wire) error) error {
	return runCLI(ctx, dir, "codex", []string{"app-server"}, func(w wire) error {
		init := object{"clientInfo": object{"name": "moshpit", "title": "Moshpit", "version": "0.1.0"}}
		if experimental {
			// Used for the title thread's empty environment list and predictions.
			init["capabilities"] = object{"experimentalApi": true}
		}
		if err := w.codexCall(0, "initialize", init, &struct{}{}); err != nil {
			return err
		}
		if err := w.Encode(object{"method": "initialized", "params": object{}}); err != nil {
			return err
		}
		return fn(w)
	})
}

func runCodex(ctx context.Context, req Request, emit func(Event)) error {
	return withCodex(ctx, req.Directory, req.Suggest != nil || req.AskQuestions != nil, func(w wire) error {
		w.approve = req.Approve
		w.suggest = req.Suggest
		w.live = &req
		method := "thread/start"
		// Set the policy on both start and resume without changing the sandbox.
		params := object{"cwd": req.Directory, "approvalPolicy": "on-request"}
		switch req.ApprovalMode {
		case session.NoApprovals:
			params["approvalPolicy"] = "never"
		case session.AutoReview:
			params["approvalsReviewer"] = "auto_review"
		default:
			params["approvalsReviewer"] = "user"
		}
		config := object{}
		if req.AskQuestions != nil {
			// Otherwise Codex only offers request_user_input in Plan mode.
			config["features.default_mode_request_user_input"] = true
		}
		if req.MCP != nil {
			mcp, err := req.MCP.config()
			if err != nil {
				return err
			}
			config["mcp_servers.moshpit"] = mcp
		}
		if len(config) > 0 {
			params["config"] = config
		}
		if req.Model != "" {
			params["model"] = req.Model
		}
		if req.SessionID != "" {
			method = "thread/resume"
			params["threadId"] = req.SessionID
			params["excludeTurns"] = true
		}
		turn := object{}
		if req.Model != "" {
			turn["model"] = req.Model
		}
		if req.Thinking != "" {
			turn["effort"] = req.Thinking
		}
		switch req.Speed {
		case session.Fast:
			params["serviceTier"] = "priority"
		case session.Standard:
			// Null clears the configured tier. Omitting it inherits the CLI's.
			params["serviceTier"] = nil
		}
		return w.codexPrompt(method, params, turn, req.codexInput(), emit)
	})
}

func (req Request) codexInput() []object {
	input := []object{{"type": "text"}}
	for _, img := range req.Images {
		input = append(input, object{"type": "image", "url": "data:" + img.MimeType + ";base64," + base64.StdEncoding.EncodeToString(img.Data)})
	}
	var other []session.Skill
	for _, s := range req.referencedSkills() {
		if s.Native {
			// Match the canonical SKILL.md path returned by skills/list.
			path, err := filepath.EvalSymlinks(s.Path)
			if err == nil {
				input = append(input, object{"type": "skill", "name": s.Name, "path": path})
			}
		} else {
			other = append(other, s)
		}
	}
	input[0]["text"] = withSkillPaths(req.Prompt, other)
	return input
}

func (w wire) codexPrompt(method string, params, turn object, input []object, emit func(Event)) error {
	var result struct{ Thread struct{ ID string } }
	if err := w.codexCall(1, method, params, &result); err != nil {
		return err
	}
	thread := result.Thread.ID
	if thread == "" {
		return errors.New("missing Codex thread ID")
	}
	emit(Event{Kind: "session", SessionID: thread})
	turn["threadId"] = thread
	turn["input"] = input
	if err := w.Encode(object{"id": 2, "method": "turn/start", "params": turn}); err != nil {
		return err
	}
	return w.codexTurn(thread, emit)
}

type codexTurn struct {
	ID, Status string
	Error      *struct{ Message string }
}

type codexItem struct {
	ID, Type, Text, Command, Tool, Server, Query, AggregatedOutput, Status string
	SavedPath                                                              string
	Changes                                                                []struct{ Path, Diff string }
	CommandActions                                                         []struct{ Type, Name, Query, Path string }
	Summary                                                                []string
	Result                                                                 codexToolResult
}

// Tool results are objects, but imageGeneration.result is a base64 string.
// Skip the latter without making a second copy or dropping the entire item.
type codexToolResult struct{ Content []struct{ Text string } }

func (r *codexToolResult) UnmarshalJSON(data []byte) error {
	if data[0] != '{' {
		return nil
	}
	type result codexToolResult
	return json.Unmarshal(data, (*result)(r))
}

func (w wire) codexTurn(thread string, emit func(Event)) error {
	pending := partials{}
	turnID := ""
	steerID := 3 // IDs 0..3 are reserved for startup and suggestions.
	var generated []string
	for {
		frame, err := w.nextCodexInTurn(thread, turnID)
		if steerID > 3 && frame.Method == "" && string(frame.ID) == fmt.Sprint(steerID) {
			var result struct{ TurnID string }
			if err != nil {
				emit(Event{Kind: "steer_error", Text: err.Error()})
			} else if json.Unmarshal(frame.Result, &result) != nil || result.TurnID != turnID {
				emit(Event{Kind: "steer_error", Text: "Codex did not confirm the active turn"})
			} else {
				emit(Event{Kind: "steered"})
			}
			continue
		}
		if err != nil {
			return err
		}
		var p struct {
			ThreadID, TurnID, ItemID, Delta, TextDelta string
			Turn                                       codexTurn
			RequestID                                  json.RawMessage
			TokenUsage                                 json.RawMessage
			Item                                       codexItem
			WillRetry                                  bool
			Error                                      struct{ Message string }
		}
		if string(frame.ID) == "2" {
			if err := json.Unmarshal(frame.Result, &p); err != nil {
				return err
			}
			turnID = p.Turn.ID
			if turnID != "" && w.steer == nil {
				w.listen(emit, func(req Request) error {
					steerID++
					return w.Encode(object{"id": steerID, "method": "turn/steer", "params": object{
						"threadId": thread, "expectedTurnId": turnID, "input": req.codexInput(),
					}})
				})
			}
			continue
		}
		if len(frame.Params) == 0 {
			continue
		}
		if err := json.Unmarshal(frame.Params, &p); err != nil {
			continue
		}
		if p.ThreadID != "" && p.ThreadID != thread {
			continue
		}
		if turnID != "" && ((p.TurnID != "" && p.TurnID != turnID) || (p.Turn.ID != "" && p.Turn.ID != turnID)) {
			continue
		}
		if p.Delta == "" {
			p.Delta = p.TextDelta
		}
		item := p.Item
		switch frame.Method {
		case "thread/tokenUsage/updated":
			u := codexUsage(p.TokenUsage)
			// Resume replays the previous turn before turn/start replies.
			if turnID == "" && w.live != nil && w.live.SessionID != "" {
				u.Before, u.Total = u.Total, nil
			}
			u.send(emit)
		case "serverRequest/resolved":
			w.withdraw(string(p.RequestID))
		case "item/agentMessage/delta", "item/agentMessage/textDelta", "item/plan/delta":
			pending.delta(p.ItemID, "text", p.Delta, emit)
		case "item/reasoning/summaryTextDelta", "item/reasoning/textDelta":
			pending.delta(p.ItemID, "thinking", p.Delta, emit)
		case "item/started":
			switch item.Type {
			case "reasoning":
				emit(Event{Kind: "thinking"})
			case "commandExecution":
				e := Event{Kind: "tool", ToolID: item.ID, Text: "Run " + item.Command}
				if len(item.CommandActions) == 1 {
					a := item.CommandActions[0]
					switch {
					case a.Type == "read" && a.Name != "":
						e.Step = "Reading " + a.Name
					case a.Type == "listFiles" && a.Path != "":
						e.Step = "Listing files in " + a.Path
					case a.Type == "search" && a.Query != "":
						e.Step = "Searching for " + a.Query
					}
				}
				emit(e)
			case "fileChange":
				for _, change := range item.Changes {
					emit(Event{Kind: "tool", ToolID: item.ID, Text: "Edit " + change.Path})
				}
			case "mcpToolCall", "dynamicToolCall":
				emit(Event{Kind: "tool", ToolID: item.ID, Text: strings.TrimSpace(item.Server + " " + item.Tool)})
			case "webSearch":
				emit(Event{Kind: "tool", ToolID: item.ID, Text: "Search " + item.Query})
			}
		case "item/completed":
			switch item.Type {
			case "imageGeneration":
				if item.Status == "completed" && filepath.IsAbs(item.SavedPath) {
					// Escape Markdown delimiters and literal HTML entities in filenames.
					path := strings.ReplaceAll((&url.URL{Path: item.SavedPath}).EscapedPath(), "&", "%26")
					if !slices.Contains(generated, path) {
						generated = append(generated, path)
					}
				}
			case "agentMessage", "plan":
				pending.complete(item.ID, "text", item.Text, emit)
				// Some replies already embed the saved image themselves.
				if len(generated) > 0 && strings.Contains(item.Text, "![") {
					generated = slices.DeleteFunc(generated, func(path string) bool {
						return strings.Contains(item.Text, "]("+path+")") || strings.Contains(item.Text, "](file://"+path+")")
					})
				}
			case "reasoning":
				pending.complete(item.ID, "thinking", strings.Join(item.Summary, "\n"), emit)
			case "commandExecution", "mcpToolCall", "fileChange", "dynamicToolCall", "webSearch":
				output := item.AggregatedOutput
				for _, part := range item.Result.Content {
					output += part.Text + "\n"
				}
				for _, change := range item.Changes {
					output += change.Diff + "\n"
				}
				emit(toolResult(item.ID, output, item.Status == "failed" || item.Status == "declined"))
			}
		case "error":
			if !p.WillRetry && p.Error.Message != "" {
				return errors.New(p.Error.Message)
			}
		case "turn/completed", "turn/failed", "turn/aborted":
			w.endTurn()
			// Keep the saved path with the final reply, including after reconnect.
			for _, path := range generated {
				emit(Event{Kind: "text", Text: "\n\n![Generated image](" + path + ")"})
			}
			if p.Turn.Error != nil {
				return errors.New(p.Turn.Error.Message)
			}
			if p.Turn.Status != "completed" {
				return fmt.Errorf("turn %s", p.Turn.Status)
			}
			if p.Turn.ID != "" {
				turnID = p.Turn.ID
			}
			if w.suggest != nil && turnID != "" {
				w.suggest(func() string { return w.codexSuggestion(thread, turnID) })
			}
			return nil
		}
	}
}

// The RPC response only acknowledges the request. The prediction arrives
// separately and can precede the acknowledgement.
func (w wire) codexSuggestion(thread, turn string) string {
	params := object{"threadId": thread, "sourceTurnId": turn}
	if w.Encode(object{"id": 3, "method": "thread/prediction/request", "params": params}) != nil {
		return ""
	}
	w.approve = nil
	for {
		f, err := w.nextCodex()
		if err != nil {
			return ""
		}
		if f.Method != "thread/prediction/updated" {
			continue
		}
		var p struct {
			ThreadID, SourceTurnID string
			Result                 struct{ Type, Text string }
		}
		if json.Unmarshal(f.Params, &p) != nil || p.ThreadID != thread || p.SourceTurnID != turn {
			continue
		}
		if p.Result.Type != "completed" {
			return ""
		}
		return p.Result.Text
	}
}

func codexModels(ctx context.Context, dir string) (ModelCatalog, error) {
	var models ModelCatalog
	err := withCodex(ctx, dir, false, func(w wire) error {
		var err error
		models, err = w.codexModels()
		if err != nil || len(models.IDs) < 2 {
			return err
		}
		// A project override takes precedence over model/list's recommendation.
		var settings struct{ Config struct{ Model string } }
		if w.codexCall(-1, "config/read", object{"cwd": dir}, &settings) == nil {
			preferModel(models.IDs, settings.Config.Model)
		}
		return nil
	})
	return models, err
}

type codexModel struct {
	Model                string
	Hidden, IsDefault    bool
	ServiceTiers         []struct{ ID string }
	AdditionalSpeedTiers []string
}

func (m codexModel) supportsFastMode() bool {
	for _, tier := range m.ServiceTiers {
		if tier.ID == "priority" {
			return true
		}
	}
	return slices.Contains(m.AdditionalSpeedTiers, "fast") // Older app-servers.
}

func (w wire) codexModels() (ModelCatalog, error) {
	var models ModelCatalog
	var preferred string
	params := object{}
	for id := 1; ; id++ {
		var page struct {
			Data       []codexModel
			NextCursor string
		}
		if err := w.codexCall(id, "model/list", params, &page); err != nil {
			return ModelCatalog{}, err
		}
		for _, entry := range page.Data {
			if !entry.Hidden && entry.Model != "" {
				models.IDs = append(models.IDs, entry.Model)
				if entry.supportsFastMode() {
					models.FastModels = append(models.FastModels, entry.Model)
				}
				if entry.IsDefault {
					preferred = entry.Model
				}
			}
		}
		if page.NextCursor == "" {
			preferModel(models.IDs, preferred)
			return models, nil
		}
		params["cursor"] = page.NextCursor
	}
}

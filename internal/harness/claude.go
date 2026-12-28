package harness

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"os"
	"slices"
	"strconv"
	"strings"

	"github.com/google/uuid"
	"moshpit/internal/session"
)

const claudeLoginHint = "Run claude auth login in a separate terminal, then resend your message here."

func claudeUserPrompt(req Request) (string, error) {
	// In --print mode Claude reports /login as a successful turn even
	// though it can't start the interactive sign-in flow.
	if strings.TrimSpace(req.Prompt) == "/login" {
		return "", errors.New("/login isn't available in Moshpit. " + claudeLoginHint)
	}
	return req.textPrompt(), nil
}

func runClaude(ctx context.Context, req Request, emit func(Event)) error {
	prompt, err := claudeUserPrompt(req)
	if err != nil {
		return err
	}
	mode := "default"
	switch req.ApprovalMode {
	case session.AutoReview:
		mode = "auto"
	case session.NoApprovals:
		mode = "bypassPermissions"
	}
	args := []string{"--print", "--input-format", "stream-json", "--output-format", "stream-json",
		"--verbose", "--include-partial-messages", "--permission-prompt-tool", "stdio", "--permission-mode", mode}
	if req.Steer != nil {
		args = append(args, "--replay-user-messages")
	}
	if req.Model != "" {
		args = append(args, "--model", claudeModel(req.Model))
	}
	if req.Thinking != "" {
		args = append(args, "--effort", req.Thinking)
	}
	switch req.Speed {
	case session.Fast:
		args = append(args, "--settings", `{"fastMode":true}`)
	case session.Standard:
		args = append(args, "--settings", `{"fastMode":false}`)
	}
	if req.SessionID != "" {
		args = append(args, "--resume", req.SessionID)
	}
	if req.MCP != nil {
		path, err := req.MCP.file(false)
		if err != nil {
			return err
		}
		defer os.Remove(path)
		args = append(args, "--mcp-config", path)
	}
	var received bool
	talk := func(w wire) error {
		w.approve, w.suggest = req.Approve, req.Suggest
		w.live = &req
		err := w.claudePrompt(prompt, emit, req.Images...)
		received = w.InputOffset() != 0
		return err
	}
	if req.Suggest != nil {
		err := runCLI(ctx, req.Directory, "claude", append(args, "--prompt-suggestions", "true"), talk)
		// An older CLI can reject the flag before startup. Never retry a turn
		// that has already produced a frame.
		if err == nil || received || !strings.HasPrefix(err.Error(), "error: unknown option '--prompt-suggestions'") {
			return err
		}
		req.Suggest = nil
	}
	return runCLI(ctx, req.Directory, "claude", args, talk)
}

func (w wire) claudePrompt(prompt string, emit func(Event), images ...session.Image) error {
	if err := w.claudeInput("", prompt, images); err != nil {
		return err
	}
	return w.claudeStream(emit)
}

func (w wire) claudeInput(id, prompt string, images []session.Image) error {
	var content any = prompt
	if len(images) > 0 {
		blocks := []object{{"type": "text", "text": prompt}}
		for _, img := range images {
			blocks = append(blocks, object{"type": "image", "source": object{"type": "base64", "media_type": img.MimeType, "data": img.Data}})
		}
		content = blocks
	}
	msg := object{"type": "user", "message": object{"role": "user", "content": content}}
	if id != "" {
		msg["uuid"] = id
	}
	return w.Encode(msg)
}

// claudeAliases is the catalog when the CLI cannot report its own, for
// example when it is too old for the initialize request or not signed in.
var claudeAliases = []string{"Sonnet", "Opus", "Haiku"}

// claudeModels asks the CLI which models it offers. Each alias resolves to a
// concrete ID such as claude-opus-5-5, and the CLI's default comes first.
func claudeModels(ctx context.Context, dir string) ModelCatalog {
	// Some supported models only appear when the client opts into Fast.
	// This session is discovery-only and never sends a user prompt.
	info, err := claudeInitialize(ctx, dir, `{"disableAllHooks":true,"fastMode":true}`)
	catalog := claudeCatalog(info.Models)
	if err != nil || len(catalog.IDs) == 0 {
		return ModelCatalog{IDs: slices.Clone(claudeAliases)}
	}
	return catalog
}

type claudeInfo struct {
	Models   []claudeModelEntry
	Commands []struct {
		session.SlashCommand
		Aliases []string
		Builtin bool
	}
}

func claudeInitialize(ctx context.Context, dir, settings string) (claudeInfo, error) {
	args := []string{"--print", "--input-format", "stream-json", "--output-format", "stream-json",
		"--verbose", "--strict-mcp-config", "--no-session-persistence", "--settings", settings}
	var info claudeInfo
	err := runCLI(ctx, dir, "claude", args, func(w wire) error {
		var err error
		info, err = w.claudeInitialize()
		return err
	}, "CLAUDE_CODE_AUTO_CONNECT_IDE=0")
	return info, err
}

type claudeModelEntry struct {
	Value, ResolvedModel, DisplayName string
	SupportsFastMode                  bool
}

func (w wire) claudeInitialize() (claudeInfo, error) {
	const id = "moshpit-models"
	if err := w.Encode(object{"type": "control_request", "request_id": id, "request": object{"subtype": "initialize"}}); err != nil {
		return claudeInfo{}, err
	}
	for {
		var frame struct {
			Type     string
			Response struct {
				Subtype, Error string
				RequestID      string `json:"request_id"`
				Response       claudeInfo
			}
		}
		if err := w.Decode(&frame); err != nil {
			return claudeInfo{}, err
		}
		if frame.Type != "control_response" || frame.Response.RequestID != id {
			continue
		}
		if frame.Response.Subtype != "success" {
			return claudeInfo{}, errors.New(frame.Response.Error)
		}
		return frame.Response.Response, nil
	}
}

func claudeCatalog(entries []claudeModelEntry) ModelCatalog {
	c := ModelCatalog{Labels: make(map[string]string), Aliases: make(map[string]string)}
	var preferred string
	for _, entry := range entries {
		value := strings.TrimSpace(entry.Value)
		id := cmp.Or(strings.TrimSpace(entry.ResolvedModel), value)
		if id == "" || strings.EqualFold(id, "default") {
			continue
		}
		if !slices.Contains(c.IDs, id) {
			c.IDs = append(c.IDs, id)
		}
		if entry.SupportsFastMode && !slices.Contains(c.FastModels, id) {
			c.FastModels = append(c.FastModels, id)
		}
		if value == "default" {
			preferred = id
			continue // "Default (recommended)" would hide the model's version.
		}
		if value != "" && value != id {
			c.Aliases[strings.ToLower(value)] = id
		}
		if label := strings.TrimSpace(entry.DisplayName); label != "" && !strings.EqualFold(label, value) {
			c.Labels[id] = label
		}
	}
	preferModel(c.IDs, preferred)
	return c
}

func claudeModel(model string) string {
	alias := LegacyClaudeLabel(model)
	if alias == "Sonnet" || alias == "Opus" || alias == "Haiku" {
		return strings.ToLower(alias)
	}
	return model
}

func claudeApproval(name string, input json.RawMessage) session.Approval {
	a := session.Approval{Title: "Allow " + name + "?"}
	var args map[string]json.RawMessage
	if json.Unmarshal(input, &args) != nil {
		a.Text = string(input)
		return a
	}
	if name == "Bash" && json.Unmarshal(args["command"], &a.Text) == nil && a.Text != "" {
		a.Title, a.IsCommand = "Run this command?", true
		delete(args, "command")
		if json.Unmarshal(args["description"], &a.Reason) == nil {
			delete(args, "description")
		}
		a.Context = approvalFields(args)
	} else {
		a.Text = approvalFields(args)
	}
	return a
}

func (w wire) claudeStream(emit func(Event)) error {
	var steerID string
	w.listen(emit, func(req Request) error {
		prompt, err := claudeUserPrompt(req)
		if err != nil {
			return err
		}
		steerID = uuid.NewString()
		return w.claudeInput(steerID, prompt, req.Images)
	})
	session := ""
	suggestion := ""
	pending := partials{}
	hasText := false
	blockIndex := 0
	for {
		var frame struct {
			UUID                              string
			UserMessages                      []string `json:"user_message_uuids"`
			Type, Subtype, Result, Suggestion string
			RequestID                         string `json:"request_id"`
			Request                           struct {
				Subtype string
				Name    string `json:"tool_name"`
				Input   json.RawMessage
			}
			Parent            string `json:"parent_tool_use_id"`
			SessionID         string `json:"session_id"`
			IsError           bool   `json:"is_error"`
			Usage, ModelUsage json.RawMessage
			TotalCost         json.RawMessage `json:"total_cost_usd"`
			Error             any
			Errors            []string
			Message           struct {
				Content json.RawMessage
			}
			Event json.RawMessage
		}
		if err := w.Decode(&frame); err != nil {
			return err
		}
		if frame.Type == "control_cancel_request" {
			w.withdraw(frame.RequestID)
			continue
		}
		if frame.Parent != "" && !(frame.Type == "control_request" && frame.Request.Name == "AskUserQuestion") {
			continue
		}
		if steerID != "" && (frame.Type == "user" && frame.UUID == steerID || slices.Contains(frame.UserMessages, steerID)) {
			steerID = ""
			emit(Event{Kind: "steered"})
		}
		if frame.Type == "prompt_suggestion" {
			if frame.SessionID == session || frame.SessionID == "" {
				suggestion = frame.Suggestion
			}
			continue
		}
		if frame.Parent == "" && frame.SessionID != "" && frame.SessionID != session {
			session = frame.SessionID
			emit(Event{Kind: "session", SessionID: session})
		}
		switch frame.Type {
		case "control_request":
			r := frame.Request
			if r.Subtype == "can_use_tool" && r.Name == "AskUserQuestion" {
				if err := w.claudeQuestion(frame.RequestID, r.Input); err != nil {
					return err
				}
				continue
			}
			var input any
			if r.Subtype == "can_use_tool" && w.approve != nil && w.approve(claudeApproval(r.Name, r.Input)) {
				input = r.Input
			}
			if err := w.claudeDecision(frame.RequestID, input); err != nil {
				return err
			}
		case "stream_event":
			// System frames such as ui_invalidate use a string for event.
			var event struct {
				Type  string
				Index int
				Delta struct{ Type, Text, Thinking string }
				Block struct{ Type string } `json:"content_block"`
			}
			if err := json.Unmarshal(frame.Event, &event); err != nil {
				return err
			}
			if event.Type == "message_start" {
				clear(pending)
				blockIndex = 0
			}
			if strings.HasPrefix(event.Type, "content_block_") {
				blockIndex = event.Index
			}
			if event.Type == "content_block_start" && event.Block.Type == "thinking" {
				emit(Event{Kind: "thinking"})
			}
			if event.Type != "content_block_delta" {
				continue
			}
			delta := event.Delta
			key := strconv.Itoa(event.Index)
			switch delta.Type {
			case "text_delta":
				hasText = true
				pending.delta(key, "text", delta.Text, emit)
			case "thinking_delta":
				pending.delta(key, "thinking", delta.Thinking, emit)
			}
		case "assistant", "user":
			// Claude repeats the sign-in error in the result. Show it once
			// with the terminal command instead of the interactive /login.
			if frame.Type == "assistant" && frame.Error == "authentication_failed" {
				continue
			}
			// Replayed stdin messages can have plain string content.
			var blocks []struct {
				Type, Text, Thinking, Name, ID string
				ToolUseID                      string `json:"tool_use_id"`
				Input, Content                 json.RawMessage
				IsError                        bool `json:"is_error"`
			}
			if json.Unmarshal(frame.Message.Content, &blocks) != nil {
				continue
			}
			for i, block := range blocks {
				// Claude may send a single assistant frame per block.
				key := strconv.Itoa(i)
				if len(blocks) == 1 {
					key = strconv.Itoa(blockIndex)
				}
				switch block.Type {
				case "text":
					if frame.Type == "assistant" {
						hasText = true
						pending.complete(key, "text", block.Text, emit)
					}
				case "thinking":
					pending.complete(key, "thinking", block.Thinking, emit)
				case "tool_use":
					emit(toolCall(block.ID, block.Name, block.Input))
				case "tool_result":
					var output string
					if json.Unmarshal(block.Content, &output) != nil {
						var parts []struct{ Text string }
						_ = json.Unmarshal(block.Content, &parts)
						for _, part := range parts {
							output += part.Text + "\n"
						}
					}
					emit(toolResult(block.ToolUseID, output, block.IsError))
				}
			}
		case "result":
			claudeUsage(frame.Usage, frame.ModelUsage, frame.TotalCost).send(emit)
			w.endTurn()
			if frame.IsError || frame.Subtype != "success" {
				detail := strings.Join(frame.Errors, "\n")
				if detail == "" {
					detail = frame.Result
				}
				if detail == "" {
					detail = "Claude Code failed"
				}
				return errors.New(strings.ReplaceAll(detail, "Please run /login", claudeLoginHint))
			}
			if !hasText && frame.Result != "" {
				emit(Event{Kind: "text", Text: frame.Result})
			}
			if w.suggest != nil {
				w.suggest(func() string {
					if suggestion != "" {
						return suggestion
					}
					return w.claudeSuggestion(session)
				})
			}
			return nil
		}
	}
}

func (w wire) claudeSuggestion(session string) string {
	// End input after the result so Claude can flush its prediction and exit
	// even when it decided to skip this turn's suggestion.
	if w.stdin != nil {
		w.stdin.Close()
	}
	for {
		var f struct {
			Type, Suggestion string
			SessionID        string `json:"session_id"`
			Parent           string `json:"parent_tool_use_id"`
		}
		if w.Decode(&f) != nil {
			return ""
		}
		if f.Type == "prompt_suggestion" && f.Parent == "" && (f.SessionID == "" || f.SessionID == session) {
			return f.Suggestion
		}
	}
}

func LegacyClaudeLabel(name string) string {
	// These three old UI labels selected floating aliases. Never collapse
	// a concrete ID or an arbitrary custom model sharing a family prefix.
	switch name {
	case "Sonnet 4.6":
		return "Sonnet"
	case "Opus 4.6":
		return "Opus"
	case "Haiku 4.5":
		return "Haiku"
	}
	return name
}

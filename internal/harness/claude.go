package harness

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"strconv"
	"strings"
)

func runClaude(ctx context.Context, req Request, emit func(Event)) error {
	args := []string{"--print", "--input-format", "stream-json", "--output-format", "stream-json",
		"--verbose", "--include-partial-messages", "--permission-prompt-tool", "stdio"}
	if req.Model != "" {
		args = append(args, "--model", claudeModel(req.Model))
	}
	if req.Thinking != "" {
		args = append(args, "--effort", req.Thinking)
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
	return runCLI(ctx, req.Directory, "claude", args, func(w wire) error {
		w.approve = req.Approve
		return w.claudePrompt(req.textPrompt(), emit)
	})
}

func (w wire) claudePrompt(prompt string, emit func(Event)) error {
	if err := w.Encode(object{"type": "user", "message": object{"role": "user", "content": prompt}}); err != nil {
		return err
	}
	return w.claudeStream(emit)
}

func claudeModel(model string) string {
	alias := LegacyClaudeLabel(model)
	if alias == "Sonnet" || alias == "Opus" || alias == "Haiku" {
		return strings.ToLower(alias)
	}
	return model
}

func (w wire) claudeStream(emit func(Event)) error {
	session := ""
	pending := partials{}
	hasText := false
	blockIndex := 0
	for {
		var frame struct {
			Type, Subtype, Result string
			RequestID             string `json:"request_id"`
			Request               struct {
				Subtype string
				Name    string `json:"tool_name"`
				Input   json.RawMessage
			}
			Parent    string `json:"parent_tool_use_id"`
			SessionID string `json:"session_id"`
			IsError   bool   `json:"is_error"`
			Errors    []string
			Message   struct {
				Content []struct {
					Type, Text, Thinking, Name, ID string
					ToolUseID                      string `json:"tool_use_id"`
					Input, Content                 json.RawMessage
					IsError                        bool `json:"is_error"`
				}
			}
			Event struct {
				Type  string
				Index int
				Delta struct{ Type, Text, Thinking string }
				Block struct{ Type string } `json:"content_block"`
			}
		}
		if err := w.Decode(&frame); err != nil {
			return err
		}
		if frame.Parent != "" {
			continue
		}
		if frame.SessionID != "" && frame.SessionID != session {
			session = frame.SessionID
			emit(Event{Kind: "session", SessionID: session})
		}
		switch frame.Type {
		case "control_request":
			r := frame.Request
			decision := object{"behavior": "deny", "message": "Moshpit declined this request."}
			if r.Subtype == "can_use_tool" && r.Name != "AskUserQuestion" && w.approve != nil && w.approve(approvalDetail(r.Name, r.Input)) {
				decision = object{"behavior": "allow", "updatedInput": r.Input}
			}
			response := object{"subtype": "success", "request_id": frame.RequestID, "response": decision}
			if err := w.Encode(object{"type": "control_response", "response": response}); err != nil {
				return err
			}
		case "stream_event":
			if frame.Event.Type == "message_start" {
				clear(pending)
				blockIndex = 0
			}
			if strings.HasPrefix(frame.Event.Type, "content_block_") {
				blockIndex = frame.Event.Index
			}
			if frame.Event.Type == "content_block_start" && frame.Event.Block.Type == "thinking" {
				emit(Event{Kind: "thinking"})
			}
			if frame.Event.Type != "content_block_delta" {
				continue
			}
			delta := frame.Event.Delta
			key := strconv.Itoa(frame.Event.Index)
			switch delta.Type {
			case "text_delta":
				hasText = true
				pending.delta(key, "text", delta.Text, emit)
			case "thinking_delta":
				pending.delta(key, "thinking", delta.Thinking, emit)
			}
		case "assistant", "user":
			for i, block := range frame.Message.Content {
				// Claude may send a single assistant frame per block.
				key := strconv.Itoa(i)
				if len(frame.Message.Content) == 1 {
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
			if frame.IsError || frame.Subtype != "success" {
				detail := strings.Join(frame.Errors, "\n")
				if detail == "" {
					detail = frame.Result
				}
				if detail == "" {
					detail = "Claude Code failed"
				}
				return errors.New(detail)
			}
			if !hasText && frame.Result != "" {
				emit(Event{Kind: "text", Text: frame.Result})
			}
			return nil
		}
	}
}

func LegacyClaudeLabel(name string) string {
	for _, label := range []string{"Sonnet", "Opus", "Haiku"} {
		if strings.HasPrefix(name, label) {
			return label
		}
	}
	return name
}

package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"strconv"
	"strings"
)

type piFrame struct {
	Type, ID, Command, Method, Error, ToolName, Title string
	Success, IsError                                  bool
	Data                                              struct {
		SessionFile, SessionID, Disposition string
		IsStreaming, IsCompacting           bool
		Models                              []struct{ Provider, ID string }
	}
	AssistantMessageEvent struct {
		Type, Delta  string
		ContentIndex int
	}
	Message, Args json.RawMessage
	Result        struct{ Content []struct{ Text string } }
}

func (w wire) nextPi() (piFrame, error) {
	for {
		var f piFrame
		if err := w.Decode(&f); err != nil {
			return f, err
		}
		if f.Type == "response" && !f.Success {
			return f, fmt.Errorf("%s: %s", f.Command, f.Error)
		}
		if f.Type != "extension_ui_request" {
			return f, nil
		}
		switch f.Method {
		case "confirm", "select", "input", "editor":
			response := object{"type": "extension_ui_response", "id": f.ID}
			if f.Method == "confirm" && w.approve != nil {
				response["confirmed"] = w.approve(f.Title + "\n" + string(f.Message))
			} else {
				response["cancelled"] = true
			}
			if err := w.Encode(response); err != nil {
				return f, err
			}
		}
	}
}

func runPi(ctx context.Context, req harnessRequest, emit func(harnessEvent)) error {
	args := []string{"--mode", "rpc"}
	if req.sessionID != "" {
		// Pi can create an empty file at a missing path. Never silently lose context.
		if _, err := os.Stat(req.sessionID); err != nil {
			return fmt.Errorf("resume Pi session: %w", err)
		}
		args = append(args, "--session", req.sessionID)
	}
	if req.model != "" {
		args = append(args, "--model", req.model)
	}
	return runCLI(ctx, req.directory, "pi", args, func(w wire) error {
		w.approve = req.approve
		if err := w.Encode(object{"id": "prompt", "type": "prompt", "message": req.prompt}); err != nil {
			return err
		}
		return w.piTurn(emit)
	})
}

func (w wire) piTurn(emit func(harnessEvent)) error {
	pending := partials{}
	var failure error
	var session string
	for {
		f, err := w.nextPi()
		if err != nil {
			return err
		}
		switch f.Type {
		case "response":
			switch f.ID {
			case "prompt":
				// Ordered state barrier also covers extension-handled prompts,
				// which can succeed without emitting any lifecycle events.
				if err := w.Encode(object{"id": "accepted", "type": "get_state"}); err != nil {
					return err
				}
			case "accepted", "settled":
				// Pi advertises a path before it writes the first assistant
				// message. A cancelled first turn must not pin a nonexistent file.
				file := f.Data.SessionFile
				_, statErr := os.Stat(file)
				if file != "" && file != session && statErr == nil {
					session = file
					emit(harnessEvent{kind: "session", sessionID: file})
				}
				if f.ID == "settled" || (!f.Data.IsStreaming && !f.Data.IsCompacting) {
					return failure
				}
			}
		case "message_start":
			clear(pending)
		case "message_update":
			u := f.AssistantMessageEvent
			switch u.Type {
			case "text_delta", "thinking_delta":
				pending.delta(strconv.Itoa(u.ContentIndex), strings.TrimSuffix(u.Type, "_delta"), u.Delta, emit)
			}
		case "message_end":
			var msg struct {
				Role, StopReason, ErrorMessage string
				Content                        []struct{ Type, Text, Thinking string }
			}
			if json.Unmarshal(f.Message, &msg) != nil || msg.Role != "assistant" {
				continue
			}
			failure = nil
			if msg.StopReason == "error" || msg.StopReason == "aborted" {
				if msg.ErrorMessage == "" {
					msg.ErrorMessage = "Pi run " + msg.StopReason
				}
				failure = errors.New(msg.ErrorMessage)
			}
			for i, part := range msg.Content {
				switch part.Type {
				case "text":
					pending.complete(strconv.Itoa(i), "text", part.Text, emit)
				case "thinking":
					pending.complete(strconv.Itoa(i), "thinking", part.Thinking, emit)
				}
			}
		case "tool_execution_start":
			emit(toolCall(f.ToolName, f.Args))
		case "tool_execution_end":
			var output strings.Builder
			for _, part := range f.Result.Content {
				output.WriteString(part.Text + "\n")
			}
			emit(toolResult(output.String(), f.IsError))
		case "agent_settled":
			if err := w.Encode(object{"id": "settled", "type": "get_state"}); err != nil {
				return err
			}
		}
	}
}

func piModels(ctx context.Context, dir string) ([]string, error) {
	var models []string
	err := runCLI(ctx, dir, "pi", []string{"--mode", "rpc", "--no-session"}, func(w wire) error {
		if err := w.Encode(object{"id": "models", "type": "get_available_models"}); err != nil {
			return err
		}
		for {
			f, err := w.nextPi()
			if err != nil {
				return err
			}
			if f.ID != "models" {
				continue
			}
			for _, entry := range f.Data.Models {
				models = append(models, entry.Provider+"/"+entry.ID)
			}
			return nil
		}
	})
	return models, err
}

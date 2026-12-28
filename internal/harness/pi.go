package harness

import (
	"moshpit/internal/session"

	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"strconv"
	"strings"
)

type piFrame struct {
	Type, ID, Command, Method, ToolName, ToolCallID, Title string
	Status                                                 string
	Error                                                  json.RawMessage
	Options                                                []string
	OptionDetails                                          []struct{ Description string }
	Placeholder, Prefill, TargetID, HTML                   string
	Questions                                              []toolQuestion
	Timeout                                                int64
	Secret                                                 bool
	Commands                                               []session.SlashCommand
	Success, IsError, Approval                             bool
	Data                                                   struct {
		AgentInvoked                        *bool
		SessionFile, SessionID, Disposition string
		IsStreaming, IsCompacting           bool
		Model                               struct{ Provider, ID string }
		Models                              []struct{ Provider, ID string }
		Commands                            []session.SlashCommand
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
			return f, fmt.Errorf("%s: %s", f.Command, f.errorText())
		}
		if f.Type != "extension_ui_request" {
			return f, nil
		}
		switch f.Method {
		case "cancel":
			w.withdraw(f.TargetID)
		case "confirm", "select", "input", "editor", "form", "ask":
			response := object{"type": "extension_ui_response", "id": f.ID}
			if f.Method == "confirm" && w.approve != nil {
				var message string
				if json.Unmarshal(f.Message, &message) != nil {
					message = string(f.Message)
				}
				response["confirmed"] = w.approve(session.Approval{Title: f.Title, Text: message})
			} else if f.Method == "select" && f.Approval && w.live != nil && w.live.Agent == session.OMP {
				response = w.ompApproval(f)
			} else {
				if err := w.piQuestion(f); err != nil {
					return f, err
				}
				continue
			}
			if err := w.Encode(response); err != nil {
				return f, err
			}
		}
	}
}

func runPi(ctx context.Context, req Request, emit func(Event)) error {
	args := []string{"--mode", "rpc"}
	if req.MCP != nil {
		path, err := req.MCP.file(true)
		if err != nil {
			return err
		}
		defer os.Remove(path)
		args = append(args, "--extension", path)
	}
	if req.SessionID != "" {
		// Pi can create an empty file at a missing path. Never silently lose context.
		if _, err := os.Stat(req.SessionID); err != nil {
			return fmt.Errorf("resume Pi session: %w", err)
		}
		args = append(args, "--session", req.SessionID)
	}
	if req.Model != "" {
		args = append(args, "--model", req.Model)
	}
	if req.Thinking != "" {
		args = append(args, "--thinking", req.Thinking)
	}
	return runCLI(ctx, req.Directory, "pi", args, func(w wire) error {
		w.approve = req.Approve
		w.live = &req
		return w.piPrompt(req.textPrompt(), emit, req.Images...)
	})
}

func (w wire) piPrompt(prompt string, emit func(Event), images ...session.Image) error {
	if err := w.piInput("prompt", prompt, images); err != nil {
		return err
	}
	return w.piTurn(emit)
}

func (w wire) piInput(kind, prompt string, images []session.Image) error {
	cmd := object{"id": kind, "type": kind, "message": prompt}
	if len(images) > 0 {
		var parts []object
		for _, img := range images {
			parts = append(parts, object{"type": "image", "mimeType": img.MimeType, "data": img.Data})
		}
		cmd["images"] = parts
	}
	return w.Encode(cmd)
}

func (w wire) piTurn(emit func(Event)) error {
	pending := partials{}
	var failure error
	var session string
	for {
		f, err := w.nextPi()
		if f.Type == "response" && f.ID == "steer" {
			if err != nil {
				emit(Event{Kind: "steer_error", Text: err.Error()})
			} else {
				emit(Event{Kind: "steered"})
			}
			continue
		}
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
				if f.ID == "accepted" {
					// Default can resolve to a provider loaded by a project extension.
					// The title process starts elsewhere and must not guess it.
					emit(Event{Kind: "provider", Text: f.Data.Model.Provider})
				}
				// Pi advertises a path before it writes the first assistant
				// message. A cancelled first turn must not pin a nonexistent file.
				file := f.Data.SessionFile
				_, statErr := os.Stat(file)
				if file != "" && file != session && statErr == nil {
					session = file
					emit(Event{Kind: "session", SessionID: file})
				}
				if !f.Data.IsStreaming && !f.Data.IsCompacting {
					return failure
				}
				if w.steer == nil {
					w.listen(emit, func(req Request) error {
						return w.piInput("steer", req.textPrompt(), req.Images)
					})
				}
			}
		case "agent_settled":
			if err := w.Encode(object{"id": "settled", "type": "get_state"}); err != nil {
				return err
			}
		default:
			failure = f.output(pending, failure, emit)
		}
	}
}

// Pi and Omp stream the same message and tool events, but have different
// startup handshakes and completion signals.
func (f piFrame) output(pending partials, failure error, emit func(Event)) error {
	switch f.Type {
	case "message_start":
		clear(pending)
	case "message_update":
		u := f.AssistantMessageEvent
		switch u.Type {
		case "thinking_start":
			emit(Event{Kind: "thinking"})
		case "text_delta", "thinking_delta":
			pending.delta(strconv.Itoa(u.ContentIndex), strings.TrimSuffix(u.Type, "_delta"), u.Delta, emit)
		}
	case "message_end":
		var msg struct {
			Role, StopReason, ErrorMessage string
			Usage                          json.RawMessage
			Content                        []struct{ Type, Text, Thinking string }
		}
		if json.Unmarshal(f.Message, &msg) != nil || msg.Role != "assistant" {
			return failure
		}
		piUsage(msg.Usage).send(emit)
		failure = nil
		if msg.StopReason == "error" || msg.StopReason == "aborted" {
			if msg.ErrorMessage == "" {
				msg.ErrorMessage = "Agent run " + msg.StopReason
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
		emit(toolCall(f.ToolCallID, f.ToolName, f.Args))
	case "tool_execution_end":
		var output strings.Builder
		for _, part := range f.Result.Content {
			output.WriteString(part.Text + "\n")
		}
		emit(toolResult(f.ToolCallID, output.String(), f.IsError))
	}
	return failure
}

func (f piFrame) errorText() string {
	var msg string
	if json.Unmarshal(f.Error, &msg) != nil {
		var obj struct{ Message string }
		_ = json.Unmarshal(f.Error, &obj)
		msg = obj.Message
	}
	if msg == "" {
		return "request failed"
	}
	return msg
}

func (w wire) piCall(command object) (piFrame, error) {
	command["id"] = command["type"]
	if err := w.Encode(command); err != nil {
		return piFrame{}, err
	}
	for {
		f, err := w.nextPi()
		if err != nil || f.ID == command["id"] {
			return f, err
		}
	}
}

func piModels(ctx context.Context, dir, name string) ([]string, error) {
	var models []string
	err := runCLI(ctx, dir, name, []string{"--mode", "rpc", "--no-session"}, func(w wire) error {
		if name == "omp" {
			if err := w.ompReady(); err != nil {
				return err
			}
		}
		f, err := w.piCall(object{"type": "get_available_models"})
		if err != nil {
			return err
		}
		for _, entry := range f.Data.Models {
			if entry.Provider != "" && entry.ID != "" {
				models = append(models, entry.Provider+"/"+entry.ID)
			}
		}
		if len(models) > 1 {
			if state, err := w.piCall(object{"type": "get_state"}); err == nil {
				active := state.Data.Model
				preferModel(models, active.Provider+"/"+active.ID)
			}
		}
		return nil
	})
	return models, err
}

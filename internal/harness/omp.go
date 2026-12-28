package harness

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"moshpit/internal/session"
)

// Load a private, per-run plugin alongside the user's own MCP servers.
func (m *MCP) ompPlugin() (string, error) {
	cfg, err := m.config()
	if err != nil {
		return "", err
	}
	data, err := json.Marshal(object{"mcpServers": object{"moshpit": cfg}})
	if err != nil {
		return "", err
	}
	dir, err := os.MkdirTemp("", "moshpit-omp-*")
	if err != nil {
		return "", err
	}
	manifest := filepath.Join(dir, ".omp-plugin")
	if err = os.Mkdir(manifest, 0700); err == nil {
		err = os.WriteFile(filepath.Join(manifest, "plugin.json"), []byte(`{"name":"moshpit","version":"1.0.0","mcpServers":"./.mcp.json"}`), 0600)
	}
	if err == nil {
		err = os.WriteFile(filepath.Join(dir, ".mcp.json"), data, 0600)
	}
	if err != nil {
		os.RemoveAll(dir)
		return "", err
	}
	return dir, nil
}

func runOMP(ctx context.Context, req Request, emit func(Event)) error {
	args := []string{"--mode", "rpc"}
	if req.AskQuestions != nil {
		args[1] = "rpc-ui"
	}
	if req.Model != "" {
		args = append(args, "--model", req.Model)
	}
	if req.Thinking != "" {
		args = append(args, "--thinking", req.Thinking)
	}
	if req.SessionID != "" {
		if _, err := os.Stat(req.SessionID); err != nil {
			return fmt.Errorf("resume Omp session: %w", err)
		}
		args = append(args, "--session", req.SessionID)
	}
	if req.MCP != nil {
		dir, err := req.MCP.ompPlugin()
		if err != nil {
			return err
		}
		defer os.RemoveAll(dir)
		args = append(args, "--plugin-dir", dir)
	}
	if req.ApprovalMode == session.NoApprovals {
		args = append(args, "--auto-approve")
	}
	return runCLI(ctx, req.Directory, "omp", args, func(w wire) error {
		w.approve, w.live = req.Approve, &req
		if err := w.ompReady(); err != nil {
			return err
		}
		if req.AskQuestions != nil {
			// Extensions can send a whole questionnaire instead of reopening
			// select for every checkbox. Older versions still use select.
			if _, err := w.piCall(object{"type": "set_ask_dialog", "enabled": true}); err != nil && !strings.Contains(err.Error(), "Unknown command") {
				return err
			}
		}
		state, err := w.piCall(object{"type": "get_state"})
		if err != nil {
			return err
		}
		file := state.Data.SessionFile
		if file == "" {
			return errors.New("Omp did not report a session file")
		}
		if err := w.piInput("prompt", req.textPrompt(), req.Images); err != nil {
			return err
		}
		return w.ompTurn(file, emit)
	})
}

func (w wire) ompReady() error {
	for {
		f, err := w.nextPi()
		if err != nil {
			return err
		}
		switch f.Type {
		case "ready":
			return nil
		case "notice":
			if len(f.Message) > 0 {
				return fmt.Errorf("Omp startup: %s", f.Message)
			}
		}
	}
}

func (w wire) ompApproval(f piFrame) object {
	response := object{"type": "extension_ui_response", "id": f.ID, "cancelled": true}
	for _, option := range f.Options {
		switch strings.ToLower(strings.TrimSpace(option)) {
		case "approve", "allow once", "yes, allow once", "approve once":
			var msg string
			_ = json.Unmarshal(f.Message, &msg)
			title, details, _ := strings.Cut(f.Title, "\n")
			if w.approve != nil && w.approve(session.Approval{Title: title, Text: strings.TrimSpace(details + "\n" + msg)}) {
				delete(response, "cancelled")
				response["value"] = option
			}
			return response
		}
	}
	return response
}

func (w wire) ompTurn(file string, emit func(Event)) error {
	pending := partials{}
	var failure error
	var answered, saved bool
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
		if !saved {
			if _, err := os.Stat(file); err == nil {
				emit(Event{Kind: "session", SessionID: file})
				saved = true
			}
		}
		switch f.Type {
		case "response":
			if f.ID != "prompt" {
				continue
			}
			if f.Data.AgentInvoked != nil && !*f.Data.AgentInvoked {
				return nil
			}
			w.listen(emit, func(r Request) error { return w.piInput("steer", r.textPrompt(), r.Images) })
		case "prompt_result":
			if f.ID != "prompt" {
				continue
			}
			switch f.Status {
			case "completed":
				answered = true
			case "aborted":
				return context.Canceled
			case "error":
				return errors.New(f.errorText())
			default:
				return fmt.Errorf("unknown Omp prompt status %q", f.Status)
			}
		case "session_settled":
			// A completed prompt may still have background jobs that wake the agent.
			if answered {
				return failure
			}
		default:
			failure = f.output(pending, failure, emit)
		}
	}
}

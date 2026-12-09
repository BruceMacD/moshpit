package main

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os/exec"
	"path/filepath"
	"strings"
)

type harnessEvent struct {
	kind      string
	text      string
	sessionID string
}

type harness interface {
	run(context.Context, harnessRequest, func(harnessEvent)) error
	cancel(int)
}

type harnessRequest struct {
	runID     int
	prompt    string
	model     string
	directory string
	sessionID string
}

type claudeHarness struct {
	runs *runProcesses
}

func newClaudeHarness() *claudeHarness {
	return &claudeHarness{runs: newRunProcesses()}
}

func (h *claudeHarness) run(ctx context.Context, request harnessRequest, emit func(harnessEvent)) error {
	args := []string{
		"--print", "--output-format", "stream-json", "--verbose",
		"--include-partial-messages", "--permission-prompts", "none",
		"--model", claudeModel(request.model),
	}
	if request.sessionID != "" {
		args = append(args, "--resume", request.sessionID)
	}
	args = append(args, request.prompt)
	command := exec.CommandContext(ctx, "claude", args...)
	command.Dir = request.directory
	stdout, err := command.StdoutPipe()
	if err != nil {
		return err
	}
	var stderr bytes.Buffer
	command.Stderr = &stderr
	if err := command.Start(); err != nil {
		return fmt.Errorf("start Claude Code: %w", err)
	}
	h.runs.add(request.runID, command)
	defer h.runs.remove(request.runID)
	streamErr := readClaudeStream(stdout, emit)
	waitErr := command.Wait()
	if streamErr != nil {
		return streamErr
	}
	if waitErr != nil {
		detail := strings.TrimSpace(stderr.String())
		if detail == "" {
			detail = waitErr.Error()
		}
		return errors.New(detail)
	}
	return nil
}

func (h *claudeHarness) cancel(runID int) { h.runs.cancel(runID) }

func claudeModel(model string) string {
	switch {
	case strings.HasPrefix(model, "Sonnet"):
		return "sonnet"
	case strings.HasPrefix(model, "Opus"):
		return "opus"
	case strings.HasPrefix(model, "Haiku"):
		return "haiku"
	default:
		return model
	}
}

func readClaudeStream(reader io.Reader, emit func(harnessEvent)) error {
	scanner := bufio.NewScanner(reader)
	scanner.Buffer(make([]byte, 64*1024), 8*1024*1024)
	for scanner.Scan() {
		var frame struct {
			Type      string   `json:"type"`
			Subtype   string   `json:"subtype"`
			SessionID string   `json:"session_id"`
			IsError   bool     `json:"is_error"`
			Result    string   `json:"result"`
			Errors    []string `json:"errors"`
			Message   struct {
				ID      string `json:"id"`
				Content []struct {
					Type     string          `json:"type"`
					Text     string          `json:"text"`
					Thinking string          `json:"thinking"`
					Name     string          `json:"name"`
					Input    json.RawMessage `json:"input"`
				} `json:"content"`
			} `json:"message"`
			Event struct {
				Type  string `json:"type"`
				Delta struct {
					Type     string `json:"type"`
					Text     string `json:"text"`
					Thinking string `json:"thinking"`
				} `json:"delta"`
			} `json:"event"`
		}
		if err := json.Unmarshal(scanner.Bytes(), &frame); err != nil {
			return fmt.Errorf("decode Claude stream: %w", err)
		}
		if frame.SessionID != "" {
			emit(harnessEvent{kind: "session", sessionID: frame.SessionID})
		}
		switch frame.Type {
		case "stream_event":
			if frame.Event.Type != "content_block_delta" {
				continue
			}
			switch frame.Event.Delta.Type {
			case "text_delta":
				emit(harnessEvent{kind: "text", text: frame.Event.Delta.Text})
			case "thinking_delta":
				emit(harnessEvent{kind: "thinking", text: frame.Event.Delta.Thinking})
			}
		case "assistant":
			for _, block := range frame.Message.Content {
				if block.Type != "tool_use" {
					continue
				}
				detail := ""
				var input struct {
					Description string `json:"description"`
					FilePath    string `json:"file_path"`
					Command     string `json:"command"`
				}
				if json.Unmarshal(block.Input, &input) == nil {
					detail = input.Description
					if detail == "" {
						detail = input.FilePath
					}
					if detail == "" {
						detail = input.Command
					}
				}
				emit(harnessEvent{kind: "tool", text: strings.TrimSpace(block.Name + " " + detail)})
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
		}
	}
	if err := scanner.Err(); err != nil {
		return fmt.Errorf("read Claude stream: %w", err)
	}
	return nil
}

type runProcesses struct {
	commands map[int]*exec.Cmd
}

func newRunProcesses() *runProcesses {
	return &runProcesses{commands: make(map[int]*exec.Cmd)}
}

func (r *runProcesses) add(runID int, command *exec.Cmd) {
	if command.Process != nil {
		r.commands[runID] = command
	}
}

func (r *runProcesses) remove(runID int) { delete(r.commands, runID) }

func (r *runProcesses) cancel(runID int) {
	if command := r.commands[runID]; command != nil && command.Process != nil {
		_ = command.Process.Kill()
	}
}

func claudeWorkingDirectory(chat chat) string {
	if chat.worktree != "Current directory" && filepath.IsAbs(chat.worktree) {
		return chat.worktree
	}
	return chat.projectPath
}

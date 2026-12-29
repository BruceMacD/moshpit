package server

import (
	"context"
	"encoding/json"
	"os"

	"moshpit/internal/session"
	"moshpit/internal/uiconfig"
)

// The server authenticates the current turn. File I/O and validation stay
// outside the state loop. Only a terminal can commit a proposal.
func (a *agentTools) uiPath(ctx context.Context) (string, error) {
	if err := a.onLoop(ctx, func(*session.Chat) error { return nil }); err != nil {
		return "", err
	}
	return uiconfig.Path()
}

func (a *agentTools) getUI(ctx context.Context, _ noArgs) (result, error) {
	path, err := a.uiPath(ctx)
	if err != nil {
		return nil, err
	}
	data, err := uiconfig.Saved(path)
	if err != nil {
		return nil, err
	}
	_, err = os.Stat(uiconfig.PreviewPath(path))
	return result{
		"layout":          json.RawMessage(data),
		"preview_pending": err == nil,
		"guide":           uiconfig.Guide,
		"example":         json.RawMessage(uiconfig.Example),
	}, nil
}

type previewUIArgs struct {
	Layout map[string]any `json:"layout" jsonschema:"Complete layout object based on get_ui. Preserve unrelated overrides. An empty object previews the defaults."`
}

func (a *agentTools) previewUI(ctx context.Context, in previewUIArgs) (result, error) {
	path, err := a.uiPath(ctx)
	if err != nil {
		return nil, err
	}
	data, err := json.MarshalIndent(in.Layout, "", "  ")
	if err != nil {
		return nil, err
	}
	if err := uiconfig.Preview(path, append(data, '\n')); err != nil {
		return nil, err
	}
	return result{"preview_pending": true, "message": "The user can choose Keep (Ctrl+G) or Revert (Ctrl+R) in Moshpit."}, nil
}

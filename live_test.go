package main

import (
	"context"
	"os"
	"strings"
	"testing"
	"time"
)

// Opt-in: two short model calls per installed CLI, in an empty project.
func TestLiveHarness(t *testing.T) {
	if os.Getenv("ORCHESTRA_LIVE") != "1" {
		t.Skip("set ORCHESTRA_LIVE=1 to exercise authenticated CLIs")
	}
	for agent, info := range agents {
		t.Run(info.name, func(t *testing.T) {
			t.Parallel()
			ctx, cancel := context.WithTimeout(t.Context(), 90*time.Second)
			defer cancel()
			req := harnessRequest{directory: t.TempDir(), agent: agent, model: defaultModel}
			for _, prompt := range []string{"Do not use any tools. Reply with only the word ORCHID.", "Do not use tools. Repeat the word from your preceding reply, and nothing else."} {
				req.prompt = prompt
				var response strings.Builder
				start := time.Now()
				prev := req.sessionID
				err := (localHarness{}).run(ctx, req, func(e harnessEvent) {
					if e.kind == "session" {
						req.sessionID = e.sessionID
					}
					if e.kind == "text" {
						response.WriteString(e.text)
					}
				})
				t.Logf("%s, text=%q", time.Since(start), response.String())
				if err != nil {
					t.Fatal(err)
				}
				if req.sessionID == "" || (prev != "" && req.sessionID != prev) || strings.TrimSpace(response.String()) != "ORCHID" {
					t.Fatal("unexpected answer or session identity")
				}
			}
		})
	}
}

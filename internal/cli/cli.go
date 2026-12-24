// Package cli implements the moshpit command and its pit alias.
package cli

import (
	"context"
	"fmt"
	"os"
	"os/signal"
	"path/filepath"
	"syscall"

	"moshpit/internal/harness"
	"moshpit/internal/ipc"
	"moshpit/internal/server"
	"moshpit/internal/store"
	"moshpit/internal/tui"
)

func Main() {
	name := filepath.Base(os.Args[0])
	if err := run(name, os.Args[1:]); err != nil {
		fmt.Fprintf(os.Stderr, "%s: %v\n", name, err)
		os.Exit(1)
	}
}

func run(name string, args []string) error {
	restart := len(args) > 0 && args[0] == "--restart-server"
	if restart {
		args = args[1:]
	}
	usage := name + " [--restart-server] [serve] | " + name + " mcp"
	if !restart && len(args) == 1 && args[0] == "mcp" {
		return server.Bridge(os.Stdin, os.Stdout)
	}
	if len(args) == 1 && (args[0] == "-h" || args[0] == "--help") {
		fmt.Printf(`Moshpit · a terminal workspace for Claude Code, Codex, and Pi

Usage: %s

Run moshpit or its short alias pit to attach or start the local server.
Use pit serve to run it in the foreground.
Use pit mcp for the stdio session tools. Moshpit connects each agent automatically.
Use /exit to detach this UI. /quit-all stops all agents and clients.
--restart-server stops all agents and clients before starting the new server.
`, usage)
		return nil
	}
	if len(args) > 1 || len(args) == 1 && args[0] != "serve" {
		return fmt.Errorf("usage: %s", usage)
	}
	dir, err := ipc.DataDir()
	if err != nil {
		return err
	}
	if restart {
		if err := ipc.Stop(dir); err != nil {
			return fmt.Errorf("stop previous Moshpit server: %w", err)
		}
	}
	if len(args) == 1 {
		ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
		defer stop()
		ln, err := ipc.Listen(dir)
		if err != nil {
			return err
		}
		db, err := store.Open(ctx, filepath.Join(dir, "pit.db"))
		if err != nil {
			ln.Close()
			return err
		}
		defer db.Close()
		return server.Serve(ctx, ln, db, harness.Local{})
	}
	path, err := os.Getwd()
	if err != nil {
		return err
	}
	conn, err := ipc.Connect(dir)
	if err != nil {
		return err
	}
	defer conn.Close()
	return tui.Run(conn, path)
}

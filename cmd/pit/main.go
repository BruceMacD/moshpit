package main

import (
	"context"
	"fmt"
	"os"
	"os/signal"
	"path/filepath"
	"syscall"

	"pit/internal/harness"
	"pit/internal/ipc"
	"pit/internal/server"
	"pit/internal/store"
	"pit/internal/tui"
)

func main() {
	if err := run(os.Args[1:]); err != nil {
		fmt.Fprintln(os.Stderr, "pit:", err)
		os.Exit(1)
	}
}

func run(args []string) error {
	restart := len(args) > 0 && args[0] == "--restart-server"
	if restart {
		args = args[1:]
	}
	const usage = "pit [--restart-server] [serve]"
	if len(args) == 1 && (args[0] == "-h" || args[0] == "--help") {
		fmt.Printf(`Usage: %s

Run pit to attach or start the local server. Use pit serve to run it in the foreground.
Quit the UI to detach. /quit-all stops all agents and clients.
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
			return fmt.Errorf("stop previous Pit server: %w", err)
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

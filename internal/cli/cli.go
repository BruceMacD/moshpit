// Package cli implements the moshpit command and its pit alias.
package cli

import (
	"context"
	"fmt"
	"os"
	"os/signal"
	"path/filepath"
	"runtime/debug"
	"strconv"
	"strings"
	"syscall"

	"moshpit/internal/harness"
	"moshpit/internal/ipc"
	"moshpit/internal/server"
	"moshpit/internal/store"
	"moshpit/internal/tui"
	"moshpit/scripts"

	"golang.org/x/mod/module"
)

func Main() {
	name := filepath.Base(os.Args[0])
	if err := run(name, os.Args[1:]); err != nil {
		fmt.Fprintf(os.Stderr, "%s: %v\n", name, err)
		os.Exit(1)
	}
}

func run(name string, args []string) error {
	if len(args) > 0 && args[0] == "--restart-if-running" {
		if len(args) == 1 {
			return ipc.RestartIfRunning(0)
		}
		pid, err := strconv.Atoi(args[1])
		if err != nil || pid <= 0 || len(args) != 2 {
			return fmt.Errorf("invalid server PID")
		}
		return ipc.RestartIfRunning(pid)
	}
	if len(args) > 0 && args[0] == "ui" {
		return runUI(args[1:], os.Stdin, os.Stdout)
	}
	if len(args) > 0 && (args[0] == "tools" || args[0] == "tool") {
		return runTools(context.Background(), name, args[1:], os.Stdin, os.Stdout)
	}
	restart := len(args) > 0 && args[0] == "--restart-server"
	if restart {
		args = args[1:]
	}
	usage := name + " [--default-ui | open | close | serve | version | update | ui | tools | mcp]"
	if len(args) > 1 || restart && len(args) == 1 && args[0] != "serve" {
		return fmt.Errorf("usage: %s", usage)
	}
	var command string
	if len(args) == 1 {
		command = args[0]
		switch command {
		case "open", "close", "serve", "--default-ui":
		case "version", "--version", "-v":
			info, _ := debug.ReadBuildInfo()
			fmt.Println("Moshpit", buildVersion(info))
			return nil
		case "update":
			return scripts.Update()
		case "mcp":
			return server.Bridge(os.Stdin, os.Stdout)
		case "-h", "--help":
			fmt.Printf(`Moshpit · a terminal workspace for local agent CLIs

Usage: %s

Run moshpit or its short alias pit to open the terminal UI.
Use pit ui for live customization. Use pit --default-ui to bypass custom layouts and colors.
Use pit open to start or reuse the server and print its status.
Use pit close to stop the server, cancel active agents and close all connected UIs.
Use pit serve to run it in the foreground.
Use pit version to print the installed version.
Use pit update to get the latest release if you installed Moshpit with the shell script.
Use pit tools to list session tools. See pit tools --help for schema and call examples.
Use pit mcp for the stdio session tools. Moshpit connects each agent automatically.
Use /exit to detach this UI. /quit-all stops all agents and clients.
`, usage)
			return nil
		default:
			return fmt.Errorf("usage: %s", usage)
		}
	}
	dir, err := ipc.DataDir()
	if err != nil {
		return err
	}
	if restart || command == "close" {
		if err := ipc.Stop(dir); err != nil {
			return fmt.Errorf("stop Moshpit server: %w", err)
		}
		if command == "close" {
			fmt.Println("Moshpit server is stopped.")
			return nil
		}
	}
	switch command {
	case "open":
		info, err := ipc.Open(dir)
		if err != nil {
			return fmt.Errorf("open Moshpit server: %w", err)
		}
		if info.PID == 0 {
			fmt.Println("Moshpit server running. This version does not report agent counts.")
			return nil
		}
		agents := "agents"
		if info.ActiveAgents == 1 {
			agents = "agent"
		}
		fmt.Printf("Moshpit server running (PID %d) · %d active %s\n", info.PID, info.ActiveAgents, agents)
		return nil
	case "serve":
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
	return tui.Run(conn, path, command == "--default-ui")
}

// Read the version of this executable, even when an older server is running.
func buildVersion(info *debug.BuildInfo) string {
	if info == nil || info.Main.Version == "" || info.Main.Version == "(devel)" {
		return "dev"
	}
	v := info.Main.Version
	if rev, err := module.PseudoVersionRev(v); err == nil {
		if strings.HasSuffix(v, "+dirty") {
			rev += ", modified"
		}
		return "dev (" + rev + ")"
	}
	return v
}

package harness

import (
	"context"
	"slices"
	"strings"
	"unicode"

	"moshpit/internal/session"
)

// SlashCommands uses only metadata requests. Terminal-only actions (including
// the Codex TUI's slash commands) aren't available through a prompt.
func SlashCommands(ctx context.Context, agent int, dir string) ([]session.SlashCommand, error) {
	var commands []session.SlashCommand
	switch agent {
	case session.Claude:
		info, err := claudeInitialize(ctx, dir, `{"disableAllHooks":true}`)
		if err != nil {
			return nil, err
		}
		var aliases []session.SlashCommand
		for _, cmd := range info.Commands {
			// Claude includes server-only and retired built-ins in initialize.
			if cmd.Builtin && (strings.HasPrefix(cmd.Name, "__") || strings.HasPrefix(cmd.Description, "(removed)")) {
				continue
			}
			commands = append(commands, cmd.SlashCommand)
			for _, alias := range cmd.Aliases {
				aliases = append(aliases, session.SlashCommand{Name: alias, Description: cmd.Description})
			}
		}
		commands = append(commands, aliases...) // Prefer real names on a collision.
	case session.OMP:
		err := runCLI(ctx, dir, "omp", []string{"--mode", "rpc", "--no-session"}, func(w wire) error {
			if err := w.ompReady(); err != nil {
				return err
			}
			if err := w.Encode(object{"id": "catalog", "type": "get_state"}); err != nil {
				return err
			}
			for {
				f, err := w.nextPi()
				if err != nil || f.ID == "catalog" {
					return err
				}
				if f.Type == "available_commands_update" {
					commands = f.Commands
				}
			}
		})
		if err != nil {
			return nil, err
		}
	case session.Pi:
		err := runCLI(ctx, dir, "pi", []string{"--mode", "rpc", "--no-session"}, func(w wire) error {
			f, err := w.piCall(object{"type": "get_commands"})
			commands = f.Data.Commands
			return err
		})
		if err != nil {
			return nil, err
		}
	}

	// Extensions and project files can supply these strings. Only insert a
	// single token, and keep descriptions on one terminal row.
	seen := make(map[string]bool)
	list := commands[:0]
	for _, cmd := range commands {
		if cmd.Name == "" || seen[cmd.Name] || strings.Contains(cmd.Name, "/") ||
			strings.IndexFunc(cmd.Name, unicode.IsSpace) >= 0 || strings.IndexFunc(cmd.Name, unicode.IsControl) >= 0 {
			continue
		}
		seen[cmd.Name] = true
		cmd.Description = strings.Join(strings.Fields(cmd.Description), " ")
		if strings.IndexFunc(cmd.Description, unicode.IsControl) >= 0 {
			cmd.Description = ""
		}
		list = append(list, cmd)
	}
	slices.SortFunc(list, func(a, b session.SlashCommand) int { return strings.Compare(a.Name, b.Name) })
	return list, nil
}

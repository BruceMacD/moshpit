package main

import (
	"context"
	"fmt"
	"os"

	tea "charm.land/bubbletea/v2"
)

func main() {
	if err := run(); err != nil {
		fmt.Fprintln(os.Stderr, "orchestra:", err)
		os.Exit(1)
	}
}

func run() error {
	projectPath, err := os.Getwd()
	if err != nil {
		return err
	}
	store, err := openStore(context.Background())
	if err != nil {
		return err
	}
	defer store.close()
	model, err := newPersistentModel(context.Background(), projectPath, store)
	if err != nil {
		return err
	}
	defer model.CloseAgents()
	program := tea.NewProgram(&model)
	finalModel, err := program.Run()
	if err != nil {
		model.CloseAgents()
		return err
	}
	if persistent, ok := finalModel.(persistentModel); ok {
		persistent.CloseAgents()
		return persistent.Close()
	}
	model.CloseAgents()
	return model.Close()
}

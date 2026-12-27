package tui

import (
	"context"
	"errors"

	tea "charm.land/bubbletea/v2"
)

// Run shows the terminal until ctx ends. The app ends ctx once its shutdown is complete, so the terminal stays to show
// how the shutdown goes. Operating-system signals are the app's to handle: it starts the same shutdown for them.
func Run(ctx context.Context, app App) error {
	p := tea.NewProgram(newModel(app), tea.WithContext(ctx), tea.WithoutSignalHandler())
	go func() {
		for {
			select {
			case <-ctx.Done():
				return
			case <-app.Changed():
				p.Send(changedMsg{})
			}
		}
	}()
	_, err := p.Run()
	if errors.Is(err, tea.ErrProgramKilled) && ctx.Err() != nil {
		return nil // the app has stopped: this is how the terminal is meant to close
	}
	return err
}

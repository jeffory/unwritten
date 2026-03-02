package tui_test

import (
	"testing"

	tea "github.com/charmbracelet/bubbletea"
	"unwritten/internal/tui"
)

func TestAppMenuNavigation(t *testing.T) {
	app, err := tui.NewAppForTest(80, 24)
	if err != nil {
		t.Fatalf("failed to create app: %v", err)
	}

	// Test 1: Go to New Story and back
	// Press 1 -> New Story
	key1 := tea.Key{Type: tea.KeyRunes, Runes: []rune("1")}
	updated, _ := app.Update(tea.KeyMsg(key1))
	m := updated.(*tui.Model)
	if m.GetState() != 1 {
		t.Errorf("Expected StateNewStory (1), got: %d", m.GetState())
	}

	// Press Escape -> Menu
	escapeKey := tea.Key{Type: tea.KeyRunes, Runes: []rune("escape")}
	updated, _ = m.Update(tea.KeyMsg(escapeKey))
	m = updated.(*tui.Model)
	if m.GetState() != 0 {
		t.Errorf("Expected StateMenu (0), got: %d", m.GetState())
	}

	// Test 2: Quit
	// Press 4 -> Quit
	fourKey := tea.Key{Type: tea.KeyRunes, Runes: []rune("4")}
	updated, cmd := m.Update(tea.KeyMsg(fourKey))
	if cmd == nil {
		t.Error("Expected quit command")
	}
	_ = updated
}

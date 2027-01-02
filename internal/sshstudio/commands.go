package sshstudio

import (
	"crypto/rand"
	"encoding/json/v2"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"unicode"
)

const maxCommand = 16 << 10

// Command is a saved text for the terminals. It is kept as plain text.
type Command struct {
	ID   string `json:"id"`
	Name string `json:"name"`
	Text string `json:"text"`
}

func (m *Manager) commandsFile() string { return filepath.Join(m.dir, "commands.json") }

// Commands are the saved ones, by name.
func (m *Manager) Commands() ([]Command, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.commandsLocked()
}

func (m *Manager) commandsLocked() ([]Command, error) {
	commands := []Command{}
	data, err := os.ReadFile(m.commandsFile())
	if errors.Is(err, os.ErrNotExist) {
		return commands, nil
	}
	if err != nil {
		return nil, err
	}
	return commands, json.Unmarshal(data, &commands)
}

// SaveCommand adds a command, or replaces the one with the same id.
func (m *Manager) SaveCommand(c Command) ([]Command, error) {
	c.Name, c.Text = strings.TrimSpace(c.Name), strings.TrimSpace(strings.ReplaceAll(c.Text, "\r\n", "\n"))
	if c.Name == "" || c.Text == "" {
		return nil, errors.New("enter a name and a command")
	}
	if len(c.Text) > maxCommand || strings.ContainsFunc(c.Text, func(r rune) bool { return unicode.IsControl(r) && r != '\n' && r != '\t' }) {
		return nil, errors.New("a command is text up to 16 KB, without control characters")
	}
	return m.changeCommands(func(commands []Command) []Command {
		if i := slices.IndexFunc(commands, func(x Command) bool { return x.ID == c.ID }); i >= 0 {
			commands[i] = c
			return commands
		}
		c.ID = rand.Text()
		return append(commands, c)
	})
}

// DeleteCommand forgets one.
func (m *Manager) DeleteCommand(id string) ([]Command, error) {
	return m.changeCommands(func(commands []Command) []Command {
		return slices.DeleteFunc(commands, func(x Command) bool { return x.ID == id })
	})
}

func (m *Manager) changeCommands(change func([]Command) []Command) ([]Command, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	commands, err := m.commandsLocked()
	if err != nil {
		return nil, err
	}
	commands = change(commands)
	slices.SortFunc(commands, func(a, b Command) int { return strings.Compare(strings.ToLower(a.Name), strings.ToLower(b.Name)) })
	return commands, newFile(m.commandsFile(), commands)
}

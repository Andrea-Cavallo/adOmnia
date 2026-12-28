package panelwindow

import (
	"errors"
	"net/url"
	"strings"
	"time"

	"github.com/wailsapp/wails/v3/pkg/application"
)

// AgentView is what the own window of an Agent Workspace agent shows.
type AgentView string

const (
	AgentTerminal AgentView = "terminal"
	AgentActivity AgentView = "activity"
)

// AgentWindow is an open window of an agent, with its place on the desktop.
type AgentWindow struct {
	AgentID string    `json:"agentId"`
	View    AgentView `json:"view"`
	X       int       `json:"x"`
	Y       int       `json:"y"`
	Width   int       `json:"width"`
	Height  int       `json:"height"`
}

const (
	agentKeyPrefix  = "agent-"
	screenCheckTime = 3 * time.Second
)

// AgentWindowKey validates the ids before they reach a window URL.
func AgentWindowKey(agentID string, view AgentView) (string, error) {
	if !toolSessionPattern.MatchString(agentID) {
		return "", errors.New("invalid agent")
	}
	if view != AgentTerminal && view != AgentActivity {
		return "", errors.New("invalid agent view")
	}
	return agentKeyPrefix + string(view) + "-" + agentID, nil
}

// OpenAgent opens, or focuses, the window of an agent. A saved place on a monitor that is gone is ignored.
func (m *Manager) OpenAgent(sessionID, title string, place AgentWindow) error {
	key, err := AgentWindowKey(place.AgentID, place.View)
	if err != nil {
		return err
	}
	if !toolSessionPattern.MatchString(sessionID) {
		return errors.New("invalid session")
	}
	if err := m.open(key, title, url.Values{"window": {"agent"}, "session": {sessionID}, "agent": {place.AgentID}, "view": {string(place.View)}, "panel": {key}}); err != nil {
		return err
	}
	bounds := application.Rect{X: place.X, Y: place.Y, Width: place.Width, Height: place.Height}
	if place.Width > 0 && place.Height > 0 && onScreen(bounds, m.app.Screen.GetAll()) {
		m.mu.Lock()
		current := m.windows[key]
		m.mu.Unlock()
		if current != nil {
			current.window.SetBounds(bounds)
		}
	}
	m.watchScreens()
	return nil
}

// AgentWindows lists the open windows of the given agents.
func (m *Manager) AgentWindows(agents []string) []AgentWindow {
	list := []AgentWindow{}
	for _, agentID := range agents {
		for _, view := range []AgentView{AgentTerminal, AgentActivity} {
			key, err := AgentWindowKey(agentID, view)
			if err != nil {
				continue
			}
			m.mu.Lock()
			current := m.windows[key]
			m.mu.Unlock()
			if current != nil {
				bounds := current.window.Bounds()
				list = append(list, AgentWindow{AgentID: agentID, View: view, X: bounds.X, Y: bounds.Y, Width: bounds.Width, Height: bounds.Height})
			}
		}
	}
	return list
}

// onScreen reports whether the title bar of a window can be reached on one of the screens.
func onScreen(bounds application.Rect, screens []*application.Screen) bool {
	const grip = 80
	for _, screen := range screens {
		area := screen.WorkArea
		if bounds.X+bounds.Width-grip >= area.X && bounds.X+grip <= area.X+area.Width && bounds.Y >= area.Y-grip/2 && bounds.Y+grip/2 <= area.Y+area.Height {
			return true
		}
	}
	return false
}

// watchScreens brings back the windows left on a disconnected monitor, while agent windows are open.
// ponytail: a poll, because Wails has no cross-platform event for a monitor change.
func (m *Manager) watchScreens() {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.watching {
		return
	}
	m.watching = true
	go func() {
		ticker := time.NewTicker(screenCheckTime)
		defer ticker.Stop()
		for range ticker.C {
			if !m.bringBackLost() {
				return
			}
		}
	}()
}

func (m *Manager) bringBackLost() bool {
	m.mu.Lock()
	var windows []*application.WebviewWindow
	for key, current := range m.windows {
		if strings.HasPrefix(key, agentKeyPrefix) {
			windows = append(windows, current.window)
		}
	}
	m.watching = len(windows) > 0
	m.mu.Unlock()
	screens := m.app.Screen.GetAll()
	for _, window := range windows {
		// A minimised window sits at a fake place far from every screen.
		if len(screens) > 0 && !window.IsMinimised() && !window.IsFullscreen() && !onScreen(window.Bounds(), screens) {
			window.Center()
		}
	}
	return len(windows) > 0
}

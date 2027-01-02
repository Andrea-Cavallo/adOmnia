package main

import (
	"errors"
	"log/slog"
	"path/filepath"
	"slices"

	"github.com/Andrea-Cavallo/adOmnia/internal/codestudio"
	"github.com/Andrea-Cavallo/adOmnia/internal/remotessh/client"
	"github.com/Andrea-Cavallo/adOmnia/internal/sshcore"
	"github.com/Andrea-Cavallo/adOmnia/internal/sshstudio"
	"github.com/wailsapp/wails/v3/pkg/application"
)

// SSHStudio is the thin Wails facade of SSH Studio (logic in internal/sshstudio). Hosts and sign-in questions
// are the ones of Remote SSH.
type SSHStudio struct {
	manager *sshstudio.Manager
	remote  *RemoteSSH
	ide     *codestudio.Service
	desktop *application.App
}

func NewSSHStudio(remote *RemoteSSH, ide *codestudio.Service) *SSHStudio {
	manager, err := sshstudio.NewManager(filepath.Join(dataDir(), "remote-ssh"))
	if err != nil {
		slog.Warn("saved SSH tunnels not loaded", "error", err)
	}
	s := &SSHStudio{manager: manager, remote: remote, ide: ide}
	manager.Ask = remote.manager.Ask
	manager.Attach = ide.AttachTerminal
	manager.Emit = func(name string, payload any) {
		if s.desktop != nil {
			s.desktop.Event.Emit(name, payload)
		}
	}
	return s
}

func (s *SSHStudio) attachDesktop(app *application.App) { s.desktop = app }

func (s *SSHStudio) State() sshstudio.State { return s.manager.State() }

// Connect signs in to a saved host; questions arrive as "remote-ssh:prompt".
func (s *SSHStudio) Connect(profileID string) error {
	p, err := s.profile(profileID)
	if err != nil {
		return err
	}
	password, err := s.remote.manager.Store.Password(p)
	if err != nil {
		slog.Warn("saved SSH password not available, it will be asked", "error", err)
	}
	return s.manager.Connect(p.ID, p.Name, sshcore.Target{
		Host: p.Destination(), Port: p.Port, User: p.User, IdentityFile: p.IdentityFile, Password: password,
	}, p.TerminalOnly)
}

func (s *SSHStudio) profile(id string) (client.Profile, error) {
	profiles, err := s.remote.manager.Store.Profiles()
	if err != nil {
		return client.Profile{}, err
	}
	i := slices.IndexFunc(profiles, func(p client.Profile) bool { return p.ID == id })
	if i < 0 {
		return client.Profile{}, errors.New("this saved host no longer exists")
	}
	return profiles[i], nil
}

// SetPassword keeps the password of a saved host encrypted on this computer; "" forgets it.
func (s *SSHStudio) SetPassword(profileID, password string) error {
	p, err := s.profile(profileID)
	if err != nil {
		return err
	}
	return s.remote.manager.Store.SetPassword(p, password)
}

// HasPassword reports whether a password is saved for the current address and user. The password itself never
// goes back to the window.
func (s *SSHStudio) HasPassword(profileID string) (bool, error) {
	p, err := s.profile(profileID)
	if err != nil {
		return false, err
	}
	return s.remote.manager.Store.HasPassword(p)
}

// FindImports lists the SSH sessions of PuTTY and MobaXterm on this computer, or of an exported file.
func (s *SSHStudio) FindImports(file string) ([]client.Profile, error) {
	return s.remote.manager.Store.FindImports(file)
}

// Import saves the chosen ones.
func (s *SSHStudio) Import(profiles []client.Profile) error {
	for _, p := range profiles {
		if _, err := s.remote.manager.Store.SaveProfile(p); err != nil {
			return err
		}
	}
	return nil
}

func (s *SSHStudio) Commands() ([]sshstudio.Command, error) { return s.manager.Commands() }

// SaveCommand adds a command, or replaces the one with the same id, and returns them all.
func (s *SSHStudio) SaveCommand(command sshstudio.Command) ([]sshstudio.Command, error) {
	return s.manager.SaveCommand(command)
}

func (s *SSHStudio) DeleteCommand(id string) ([]sshstudio.Command, error) {
	return s.manager.DeleteCommand(id)
}

// TerminalFolder is the folder where the shell of a terminal is now (Linux servers).
func (s *SSHStudio) TerminalFolder(id, terminalID string) (string, error) {
	return s.manager.TerminalFolder(id, terminalID)
}

func (s *SSHStudio) Disconnect(id string) { s.manager.Disconnect(id) }

// OpenTerminal returns a terminal driven like the ones of Code Studio (WriteTerminal, ResizeTerminal, CloseTerminal).
func (s *SSHStudio) OpenTerminal(id, name string) (codestudio.TerminalSession, error) {
	return s.manager.OpenTerminal(id, name)
}

func (s *SSHStudio) ListFiles(id, folder string) (sshstudio.Listing, error) {
	return s.manager.List(id, folder)
}

func (s *SSHStudio) MakeFolder(id, folder string) error { return s.manager.MakeFolder(id, folder) }

func (s *SSHStudio) Rename(id, from, to string) error { return s.manager.Rename(id, from, to) }

func (s *SSHStudio) Remove(id string, paths []string) error { return s.manager.Remove(id, paths) }

func (s *SSHStudio) SetMode(id, path string, mode uint32) error {
	return s.manager.SetMode(id, path, mode)
}

func (s *SSHStudio) ReadText(id, path string) (sshstudio.TextFile, error) {
	return s.manager.ReadText(id, path)
}

func (s *SSHStudio) WriteText(id string, file sshstudio.TextFile, force bool) (sshstudio.TextFile, error) {
	return s.manager.WriteText(id, file, force)
}

func (s *SSHStudio) Upload(id string, locals []string, folder string) error {
	return s.manager.Upload(id, locals, folder)
}

func (s *SSHStudio) Download(id string, remotes []string, folder string) error {
	return s.manager.Download(id, remotes, folder)
}

func (s *SSHStudio) StopTransfer(id string) { s.manager.StopTransfer(id) }

func (s *SSHStudio) ResumeTransfer(id string) error { return s.manager.ResumeTransfer(id) }

func (s *SSHStudio) DismissTransfer(id string) { s.manager.DismissTransfer(id) }

func (s *SSHStudio) SaveTunnel(tunnel sshstudio.Tunnel) error { return s.manager.SaveTunnel(tunnel) }

func (s *SSHStudio) DeleteTunnel(id string) error { return s.manager.DeleteTunnel(id) }

func (s *SSHStudio) StartTunnel(id string) error { return s.manager.StartTunnel(id) }

func (s *SSHStudio) StopTunnel(id string) { s.manager.StopTunnel(id) }

// Stats is one reading of the load of a Linux server.
func (s *SSHStudio) Stats(id string) (sshstudio.Stats, error) { return s.manager.Stats(id) }

// RouteRequests makes API requests, load tests, brokers and network tools start from a connected server.
// Changes arrive as "remote-ssh:route"; RemoteSSH.RouteRequests("") goes back to this computer.
func (s *SSHStudio) RouteRequests(id string) error {
	route, err := s.manager.RouteRequests(id)
	if err == nil && s.desktop != nil {
		s.desktop.Event.Emit("remote-ssh:route", client.RouteEvent{ConnectionID: route})
	}
	return err
}

// SelectUploads asks for the local files to send.
func (s *SSHStudio) SelectUploads() ([]string, error) {
	if s.desktop == nil {
		return nil, errors.New("the desktop is not ready")
	}
	return s.desktop.Dialog.OpenFile().SetTitle("Upload to the server").CanChooseFiles(true).PromptForMultipleSelection()
}

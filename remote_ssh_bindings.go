package main

import (
	"context"
	"path/filepath"
	"time"

	"github.com/Andrea-Cavallo/adOmnia/internal/codestudio"
	"github.com/Andrea-Cavallo/adOmnia/internal/ide/remote"
	"github.com/Andrea-Cavallo/adOmnia/internal/remotessh"
	"github.com/Andrea-Cavallo/adOmnia/internal/remotessh/client"
	"github.com/Andrea-Cavallo/adOmnia/internal/remotessh/helperbin"
	"github.com/wailsapp/wails/v3/pkg/application"
)

// RemoteSSH is the thin Wails facade of the Remote SSH workspace (logic in internal/remotessh/client).
type RemoteSSH struct {
	manager *client.Manager
	desktop *application.App
	// listeners follow the remote sessions like GoIDE.onServiceEvent does the local ones; registered before the app starts.
	listeners []func(codestudio.EventEnvelope)
	tunnels   func()
}

// RemoteSSHHosts is what the connect dialog offers: ~/.ssh/config aliases and saved profiles.
type RemoteSSHHosts struct {
	Aliases  []string         `json:"aliases"`
	Profiles []client.Profile `json:"profiles"`
}

func NewRemoteSSH() *RemoteSSH {
	r := &RemoteSSH{}
	// Release builds resolve the helpers embedded in the executable; dev falls back to disk.
	r.manager = client.NewManager(client.NewStore(filepath.Join(dataDir(), "remote-ssh")), helperbin.Source{Fallback: client.DefaultHelpers()}, func(name string, payload any) {
		r.notify(name, payload)
		if r.desktop != nil {
			r.desktop.Event.Emit(name, payload)
		}
	})
	return r
}

func (r *RemoteSSH) notify(name string, payload any) {
	switch name {
	case "code-studio:event":
		if event, ok := client.ServiceEvent(payload); ok {
			for _, listener := range r.listeners {
				listener(event)
			}
		}
	case "remote-ssh:tunnels":
		if r.tunnels != nil {
			r.tunnels()
		}
	}
}

// follow makes the live sessions and the project context work for the projects on servers.
func (r *RemoteSSH) follow(live *DevSession, project *DevContext) {
	live.remote, project.remote = r.manager, r.manager
	r.listeners = append(r.listeners, live.handleGoIDEEvent, project.handleRemoteEvent)
	r.tunnels = live.manager.TunnelsChanged
}

func (r *RemoteSSH) attachDesktop(app *application.App) { r.desktop = app }

func (r *RemoteSSH) DetectOpenSSH(ctx context.Context) (client.OpenSSH, error) {
	return r.manager.OpenSSH(ctx)
}

func (r *RemoteSSH) ListHosts() (RemoteSSHHosts, error) {
	profiles, err := r.manager.Store.Profiles()
	return RemoteSSHHosts{Aliases: remote.SSHHosts(), Profiles: profiles}, err
}

func (r *RemoteSSH) SaveProfile(profile client.Profile) (client.Profile, error) {
	return r.manager.Store.SaveProfile(profile)
}

func (r *RemoteSSH) DeleteProfile(id string) error { return r.manager.Store.DeleteProfile(id) }

func (r *RemoteSSH) ListRecents() ([]client.Recent, error) { return r.manager.Store.Recents() }

// Connect blocks until ready, a host key prompt, or an error; Cancel(connectionId) stops it.
func (r *RemoteSSH) Connect(profile client.Profile) (client.ConnectResult, error) {
	return r.manager.Connect(context.Background(), profile)
}

func (r *RemoteSSH) AcceptHostKey(token string) (client.ConnectResult, error) {
	return r.manager.AcceptHostKey(context.Background(), token)
}

// Prompts lists the open questions of ssh, for a window that missed their events.
func (r *RemoteSSH) Prompts() []client.Prompt { return r.manager.Prompts() }

// AnswerPrompt answers a "remote-ssh:prompt" event; ok false refuses it and stops the sign-in.
func (r *RemoteSSH) AnswerPrompt(id, answer string, ok bool) error {
	return r.manager.AnswerPrompt(id, answer, ok)
}

func (r *RemoteSSH) Cancel(connectionID string) { r.manager.Cancel(connectionID) }

func (r *RemoteSSH) Disconnect(connectionID string) { r.manager.Disconnect(connectionID) }

func (r *RemoteSSH) Reconnect(connectionID string) (client.ConnectResult, error) {
	return r.manager.Reconnect(context.Background(), connectionID)
}

func (r *RemoteSSH) Statuses() []client.Status { return r.manager.Statuses() }

func (r *RemoteSSH) Logs(connectionID string) string { return r.manager.Logs(connectionID) }

// LogReport is the scrubbed log of a connection, ready to be saved to a file.
func (r *RemoteSSH) LogReport(connectionID string) string { return r.manager.LogReport(connectionID) }

// RemoveInactiveHelpers deletes old helper versions on the server of a connection, keeping the
// ones in use and the current bundle. It returns the removed directory names.
func (r *RemoteSSH) RemoveInactiveHelpers(ctx context.Context, connectionID string) ([]string, error) {
	ctx, cancel := context.WithTimeout(ctx, 5*time.Minute) // it signs in again, and may ask
	defer cancel()
	return r.manager.RemoveInactiveHelpers(ctx, connectionID)
}

func (r *RemoteSSH) Browse(ctx context.Context, connectionID, path string, offset, limit int) (remotessh.Listing, error) {
	ctx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	return r.manager.Browse(ctx, connectionID, path, offset, limit)
}

// OpenFolder returns a Code Studio session whose id starts with "ssh~".
func (r *RemoteSSH) OpenFolder(ctx context.Context, connectionID, path string) (map[string]any, error) {
	ctx, cancel := context.WithTimeout(ctx, 2*time.Minute)
	defer cancel()
	return r.manager.OpenFolder(ctx, connectionID, path)
}

// Invoke runs one allowlisted GoIDE method of a remote session (called by the generated proxy).
func (r *RemoteSSH) Invoke(ctx context.Context, method string, args []any) (any, error) {
	limited, cancel := context.WithTimeout(ctx, client.InvokeTimeout(method))
	defer cancel()
	value, err := r.manager.Invoke(limited, method, args)
	return settleCancelled(ctx, value, err)
}

// ServerTools detects go, git, gopls and dlv on the server of a trusted remote session.
func (r *RemoteSSH) ServerTools(ctx context.Context, sessionID string) (remotessh.ServerTools, error) {
	ctx, cancel := context.WithTimeout(ctx, time.Minute)
	defer cancel()
	return r.manager.ServerTools(ctx, sessionID)
}

// SetServerTool chooses the path of a tool on that server ("" = automatic search).
func (r *RemoteSSH) SetServerTool(ctx context.Context, sessionID, tool, path string) (remotessh.ServerTools, error) {
	ctx, cancel := context.WithTimeout(ctx, time.Minute)
	defer cancel()
	return r.manager.SetServerTool(ctx, sessionID, tool, path)
}

// OpenTunnel makes a port of the server reachable on 127.0.0.1 of this computer. localPort 0 asks for the
// same number; when it is taken the result has no tunnel but a free port to propose.
func (r *RemoteSSH) OpenTunnel(ctx context.Context, sessionID string, remotePort, localPort int) (client.TunnelResult, error) {
	ctx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	return r.manager.OpenTunnel(ctx, sessionID, remotePort, localPort)
}

func (r *RemoteSSH) CloseTunnel(sessionID string, localPort int) error {
	return r.manager.CloseTunnel(sessionID, localPort)
}

// Tunnels lists the open tunnels of a connection; changes arrive as "remote-ssh:tunnels".
func (r *RemoteSSH) Tunnels(connectionID string) []client.Tunnel {
	return r.manager.Tunnels(connectionID)
}

// SessionMethods lets the frontend disable what remote sessions cannot do, with a reason.
func (r *RemoteSSH) SessionMethods() []string { return remotessh.SessionMethods }

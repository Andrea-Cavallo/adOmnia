package main

import (
	"context"
	"errors"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/Andrea-Cavallo/adOmnia/internal/codestudio"
	"github.com/Andrea-Cavallo/adOmnia/internal/devsession"
	"github.com/Andrea-Cavallo/adOmnia/internal/remotessh/client"

	"github.com/wailsapp/wails/v3/pkg/application"
)

const maxReadyWait = 2 * time.Minute

// DevSession exposes the Live Development Sessions to the frontend: the Go
// services started from gO, the requests sent to them and what they caused.
type DevSession struct {
	manager *devsession.Manager
	goIDE   *GoIDE
	desktop *application.App
	names   *devsession.ServiceNames
	tools   *devsession.CaptureTools
	remote  *client.Manager // the projects on servers; set by RemoteSSH.follow
}

func NewDevSession(goIDE *GoIDE) *DevSession {
	d := &DevSession{goIDE: goIDE, names: devsession.LoadServiceNames()}
	d.manager = devsession.NewManager(devsession.Hooks{
		Stack:   d.stack,
		Threads: d.threads,
		Step: func(debugID, action string, threadID int) error {
			if onServer(debugID) {
				_, err := client.Call[any](d.remote, "DebugStep", debugID, action, threadID)
				return err
			}
			return goIDE.service.DebugStep(debugID, action, threadID)
		},
		StopDebug: d.stopWith("StopDebug", goIDE.service.StopDebug),
		StopRun:   d.stopWith("StopRun", goIDE.service.StopRun),
		Tunnel: func(goSessionID string, port int) (int, bool) {
			if !onServer(goSessionID) {
				return 0, false
			}
			return d.remote.LocalPort(goSessionID, port), true
		},
		RunPort:   d.runPort,
		ListPorts: devsession.ListLocalPorts,
		Project:   d.project,
	}, func(event devsession.Event) {
		if d.desktop != nil {
			d.desktop.Event.Emit("devsession:event", event)
		}
	})
	d.tools = devsession.NewCaptureTools(d.manager)
	devsession.AttachTrafficSources(d.manager)
	goIDE.onServiceEvent(d.handleGoIDEEvent)
	return d
}

// onServer tells a session, run or debug id of a Remote SSH project.
func onServer(id string) bool { return strings.HasPrefix(id, client.SessionPrefix) }

func (d *DevSession) stopWith(method string, local func(string) error) func(string) error {
	return func(id string) error {
		if !onServer(id) {
			return local(id)
		}
		_, err := client.Call[any](d.remote, method, id)
		return err
	}
}

// serviceRoot is the folder of a project and the key of its declared service name.
func (d *DevSession) serviceRoot(goSessionID string) (root, key string, err error) {
	if !onServer(goSessionID) {
		root, err = d.goIDE.sessionRoot(goSessionID)
		return root, root, err
	}
	if root = d.remote.SessionRoot(goSessionID); root == "" {
		return "", "", errors.New("the remote session is closed")
	}
	connection, _ := client.ConnectionOf(goSessionID)
	return root, client.SessionPrefix + connection + ":" + root, nil
}

func (d *DevSession) attachDesktop(desktop *application.App) { d.desktop = desktop }

func (d *DevSession) handleGoIDEEvent(event codestudio.EventEnvelope) {
	goSession := string(event.SessionID)
	switch event.Type {
	case "run.started":
		if execution, ok := event.Payload.(codestudio.Execution); ok {
			d.manager.RunStartedIn(goSession, string(execution.ID), execution.Kind, execution.Command, execution.WorkingDirectory, execution.PID)
		}
	case "run.output":
		if output, ok := event.Payload.(codestudio.ProcessOutput); ok {
			d.manager.Output("run", string(output.RunID), output.Stream, output.Text)
		}
	case "run.finished":
		if execution, ok := event.Payload.(codestudio.Execution); ok {
			d.manager.RunFinished(string(execution.ID), execution.Error)
			d.tools.StopAll("run:" + string(execution.ID))
		}
	case "debug.state":
		if info, ok := event.Payload.(codestudio.DebugSessionInfo); ok {
			d.manager.DebugState(goSession, string(info.ID), info.State, info.Title, info.StopReason, info.ThreadID, info.Error)
			d.manager.DebugProcess(string(info.ID), info.PID)
			if info.State == codestudio.DebugTerminated {
				d.tools.StopAll("debug:" + string(info.ID))
			}
		}
	case "debug.output":
		if output, ok := event.Payload.(codestudio.DebugOutput); ok {
			d.manager.DebugOutput(string(output.DebugID), output.Category, output.Text)
		}
	case "session.closed":
		for _, id := range d.manager.GoSessionClosed(goSession) {
			d.tools.StopAll(id)
		}
	}
}

func (d *DevSession) stack(debugID string, threadID int) ([]devsession.Frame, error) {
	frames, err := []codestudio.DebugFrame(nil), error(nil)
	if onServer(debugID) {
		frames, err = client.Call[[]codestudio.DebugFrame](d.remote, "DebugStackTrace", debugID, threadID)
	} else {
		frames, err = d.goIDE.service.DebugStackTrace(debugID, threadID)
	}
	if err != nil {
		return nil, err
	}
	out := make([]devsession.Frame, 0, len(frames))
	for _, frame := range frames {
		out = append(out, devsession.Frame{Function: frame.Name, File: frame.Path, RelativePath: frame.RelativePath, Line: frame.Line})
	}
	return out, nil
}

func (d *DevSession) runPort(runID string) int {
	request, ok := d.goIDE.service.RunRequestFor(runID)
	if !ok {
		return 0
	}
	port, _ := strconv.Atoi(strings.TrimSpace(request.Environment["PORT"]))
	return port
}

// project names a gO session: the declared service name or the folder name.
func (d *DevSession) project(goSessionID string) (string, string) {
	root, key, err := d.serviceRoot(goSessionID)
	if err != nil {
		return "service", ""
	}
	name := d.names.Get(key)
	if name == "" {
		name = filepath.Base(root)
	}
	return name, root
}

// ListLocalPorts returns the machine's listening sockets with their owning process.
func (d *DevSession) ListLocalPorts() ([]devsession.Port, error) { return devsession.ListLocalPorts() }

// GetSnapshot returns the live sessions and recent request runs.
func (d *DevSession) GetSnapshot() devsession.Snapshot { return d.manager.Snapshot() }

// RuntimeEnrichment overlays the live telemetry of a gO project on its static
// picture: components actually used, call frequency, latency, errors, dynamic
// edges and runtime-only integrations. When a module directory is given, the
// static dependency graph marks the modules that never ran.
func (d *DevSession) RuntimeEnrichment(goSessionID, moduleDirectory string) devsession.RuntimeEnrichment {
	enrichment := d.manager.RuntimeEnrichment(goSessionID)
	if strings.TrimSpace(moduleDirectory) != "" {
		if graph, err := d.goIDE.service.DependencyGraph(goSessionID, moduleDirectory); err == nil {
			modules := make([]string, 0, len(graph.Nodes))
			for _, node := range graph.Nodes {
				if !node.Main {
					modules = append(modules, node.Path)
				}
			}
			devsession.MarkUnusedModules(&enrichment, modules)
		}
	}
	return enrichment
}

// BeginRequest registers a request about to be sent; an empty id means the
// URL does not point at a live session.
func (d *DevSession) BeginRequest(request devsession.BeginRequest) (devsession.RequestRun, error) {
	return d.manager.Begin(request)
}

// EndRequest records the HTTP outcome of a request run.
func (d *DevSession) EndRequest(runID string, status int, durationMs int64, errText string) (devsession.RequestRun, error) {
	return d.manager.End(runID, status, durationMs, errText)
}

// MatchURL returns the live session serving a local URL, or "".
func (d *DevSession) MatchURL(url string) string { return d.manager.MatchURL(url) }

// Step runs continue / next / stepIn / stepOut / pause on a debugged service.
func (d *DevSession) Step(sessionID, action string) error { return d.manager.Step(sessionID, action) }

// Stop stops a live service (debugger or process).
func (d *DevSession) Stop(sessionID string) error { return d.manager.Stop(sessionID) }

// SetPort fixes the port of a live session by hand.
func (d *DevSession) SetPort(sessionID string, port int) error {
	return d.manager.SetPort(sessionID, port)
}

// WaitReady waits until the service accepts connections on its port and,
// with a health path, answers it below 500.
func (d *DevSession) WaitReady(sessionID, healthPath string, timeoutMs int) error {
	timeout := time.Duration(timeoutMs) * time.Millisecond
	if timeout <= 0 || timeout > maxReadyWait {
		timeout = 30 * time.Second
	}
	ctx, cancel := context.WithTimeout(context.Background(), timeout)
	defer cancel()
	return d.manager.WaitReadyAt(ctx, sessionID, healthPath)
}

// Logs returns a session's log lines, optionally only a request's.
func (d *DevSession) Logs(sessionID, runID string, limit int) []devsession.LogEntry {
	return d.manager.Logs(sessionID, runID, limit)
}

// Queries returns the SQL statements tied to a request run ("" for all).
func (d *DevSession) Queries(runID string) []devsession.Query { return d.manager.Queries(runID) }

// Messages returns the broker messages tied to a request run ("" for all).
func (d *DevSession) Messages(runID string) []devsession.Message { return d.manager.Messages(runID) }

// SetServiceName declares the service a gO project represents ("users-service").
func (d *DevSession) SetServiceName(goSessionID, name string) error {
	_, key, err := d.serviceRoot(goSessionID)
	if err != nil {
		return err
	}
	if err := d.names.Set(key, name); err != nil {
		return err
	}
	service, _ := d.project(goSessionID)
	d.manager.RenameService(goSessionID, service)
	return nil
}

// ProjectServiceName returns the service name of a gO project.
func (d *DevSession) ProjectServiceName(goSessionID string) string {
	service, _ := d.project(goSessionID)
	return service
}

func (d *DevSession) threads(debugID string) ([]devsession.Thread, error) {
	threads, err := []codestudio.DebugThread(nil), error(nil)
	if onServer(debugID) {
		threads, err = client.Call[[]codestudio.DebugThread](d.remote, "DebugThreads", debugID)
	} else {
		threads, err = d.goIDE.service.DebugThreads(debugID)
	}
	out := make([]devsession.Thread, 0, len(threads))
	for _, thread := range threads {
		out = append(out, devsession.Thread{ID: thread.ID, Name: thread.Name})
	}
	return out, err
}
func (d *DevSession) CaptureGoroutines(runID, sessionID string) (devsession.RequestRun, error) {
	return d.manager.CaptureGoroutines(runID, sessionID)
}
func (d *DevSession) EndRPC(runID, status string, durationMs int64, errText string) (devsession.RequestRun, error) {
	return d.manager.EndRPC(runID, status, durationMs, errText)
}

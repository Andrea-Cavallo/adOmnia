package remotessh

import (
	"context"
	"errors"
	"fmt"
	"log"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"

	"github.com/Andrea-Cavallo/adOmnia/internal/codestudio"
	"github.com/Andrea-Cavallo/adOmnia/internal/ide/sdk"
	"github.com/Andrea-Cavallo/adOmnia/internal/languages/golang"
)

// ToolNames are the server tools the desktop shows and lets the user override, in display order.
var ToolNames = []string{"go", "git", "gopls", "dlv"}

// ServerTool is one tool as the helper finds it on the server. The desktop's own copy never counts.
type ServerTool struct {
	Name      string `json:"name"`
	Available bool   `json:"available"`
	Binary    string `json:"binary,omitempty"`
	Version   string `json:"version,omitempty"`
	Source    string `json:"source,omitempty"`
	Override  string `json:"override,omitempty"` // path chosen by the user for this host
	Error     string `json:"error,omitempty"`
	// Searched lists where a missing tool was looked for, in order.
	Searched []string `json:"searched"`
}

// ServerTools is the result of one detection.
type ServerTools struct {
	Tools []ServerTool `json:"tools"`
}

// toolbox detects and overrides the server tools. PATH is process-wide, and so is the host it describes.
type toolbox struct {
	service   *codestudio.Service
	mu        sync.Mutex
	login     bool
	basePath  string
	overrides map[string]string
}

// SetToolAuthorization is Service.SetToolAuthorization, with the login environment ready before any tool runs.
func (t *toolbox) SetToolAuthorization(ctx context.Context, sessionID string, allowed bool) (codestudio.Session, error) {
	if allowed {
		t.mu.Lock()
		if !t.login {
			t.login = true
			if err := adoptLoginEnvironment(ctx, os.Getenv("SHELL")); err != nil {
				log.Print(err) // shown in the remote logs; the PATH from sshd still works
			}
			t.basePath = os.Getenv("PATH")
		}
		t.mu.Unlock()
	}
	return t.service.SetToolAuthorization(sessionID, allowed)
}

func (t *toolbox) requireTrust(sessionID string) error {
	sessions, err := t.service.ListSessions()
	if err != nil {
		return err
	}
	for _, session := range sessions {
		if string(session.ID) == sessionID {
			if session.Project.Authorization != codestudio.AuthorizationPermitted {
				return errors.New("trust this remote folder to use the tools of the server")
			}
			return nil
		}
	}
	return errors.New("unknown session")
}

// ConfigureServerTools replaces the overrides of this host and applies them to the session. A path that
// does not work is kept and reported by DetectServerTools: a chosen tool is never swapped for another.
func (t *toolbox) ConfigureServerTools(sessionID string, overrides map[string]string) error {
	if err := t.requireTrust(sessionID); err != nil {
		return err
	}
	for name, binary := range overrides {
		if !slices.Contains(ToolNames, name) {
			return fmt.Errorf("unknown tool %q", name)
		}
		if !filepath.IsAbs(binary) {
			return fmt.Errorf("enter the full path of %s on the server", name)
		}
	}
	// git is started by name in many places: its folder goes first on PATH, so the file must be named git.
	git := overrides["git"]
	if git != "" && filepath.Base(git) != sdk.ExecutableName("git") {
		return errors.New("the git path must end with /git")
	}
	t.mu.Lock()
	defer t.mu.Unlock()
	path := t.basePath
	if git != "" {
		path = filepath.Dir(git) + string(os.PathListSeparator) + path
	}
	if err := os.Setenv("PATH", path); err != nil {
		return err
	}
	t.overrides = overrides
	return t.service.RestoreToolBinaries(sessionID, overrides["go"], overrides["gopls"], overrides["dlv"])
}

// DetectServerTools looks for every tool with the same search the IDE uses to run it.
func (t *toolbox) DetectServerTools(ctx context.Context, sessionID string) (ServerTools, error) {
	if err := t.requireTrust(sessionID); err != nil {
		return ServerTools{}, err
	}
	t.mu.Lock()
	overrides := t.overrides
	t.mu.Unlock()
	toolchain, err := t.service.DetectToolchain(sessionID)
	if err != nil {
		return ServerTools{}, err
	}
	gopls, err := t.service.DetectGopls(sessionID)
	if err != nil {
		return ServerTools{}, err
	}
	delve, err := t.service.DetectDelve(sessionID)
	if err != nil {
		return ServerTools{}, err
	}
	path := filepath.SplitList(os.Getenv("PATH"))
	var goDirs []string // where gopls and dlv may also be, before PATH
	if filepath.IsAbs(gopls.ManagedDir) {
		goDirs = append(goDirs, gopls.ManagedDir)
	}
	if toolchain.Available {
		for _, dir := range golang.BinDirectories(toolchain.GOPATH) {
			goDirs = append(goDirs, dir.Path)
		}
	}
	goSource := sdk.SourcePath
	if overrides["go"] != "" {
		goSource = sdk.SourceCustom
	}
	tools := []ServerTool{
		{Name: "go", Available: toolchain.Available, Binary: toolchain.GoBinary, Version: toolchain.SDKVersion, Source: goSource, Error: toolchain.Error, Searched: path},
		detectGit(ctx, overrides["git"], path),
		{Name: "gopls", Available: gopls.Available, Binary: gopls.Binary, Version: gopls.Version, Source: gopls.Source, Error: gopls.Error, Searched: slices.Concat(goDirs, path)},
		{Name: "dlv", Available: delve.Available, Binary: delve.Binary, Version: delve.Version, Source: delve.Source, Error: delve.Error, Searched: slices.Concat(goDirs, path)},
	}
	for i := range tools {
		tools[i] = describe(tools[i], overrides[tools[i].Name])
	}
	return ServerTools{Tools: tools}, nil
}

// describe words a missing tool for the user: which one, where it was searched, never the desktop's copy.
func describe(tool ServerTool, override string) ServerTool {
	tool.Override = override
	if tool.Available {
		tool.Error, tool.Searched = "", []string{}
		return tool
	}
	if override != "" {
		tool.Searched = []string{override}
		if info, err := os.Stat(override); err != nil || info.IsDir() {
			tool.Error = fmt.Sprintf("%s does not exist on the server.", override)
		} else {
			tool.Error = fmt.Sprintf("%s is not a working %s executable.", override, tool.Name)
		}
		return tool
	}
	if tool.Binary != "" {
		tool.Error = fmt.Sprintf("%s was found on the server but does not run: %s", tool.Binary, tool.Error)
		return tool
	}
	searched := make([]string, 0, len(tool.Searched))
	for _, dir := range tool.Searched {
		if dir != "" && !slices.Contains(searched, dir) {
			searched = append(searched, dir)
		}
	}
	tool.Searched, tool.Source = searched, ""
	tool.Error = tool.Name + " is not installed on the server."
	return tool
}

func detectGit(ctx context.Context, custom string, path []string) ServerTool {
	version := func(candidate sdk.ToolCandidate) (string, error) {
		ctx, cancel := context.WithTimeout(ctx, sdk.VersionTimeout)
		defer cancel()
		output, err := sdk.Query(ctx, "git", candidate.Binary, os.TempDir(), nil, "--version")
		return strings.TrimPrefix(strings.TrimSpace(output), "git version "), err
	}
	located, _ := sdk.Locate(sdk.ToolSearch{Names: []string{"git"}, Custom: custom}.Candidates(), "missing", version)
	return ServerTool{Name: "git", Available: located.Available, Binary: located.Binary, Version: located.Version, Source: located.Source, Error: located.Error, Searched: path}
}

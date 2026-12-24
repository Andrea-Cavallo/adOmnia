package remotessh

import (
	"context"
	"encoding/json/jsontext"
	"errors"
	"maps"
	"reflect"
	"slices"
	"strings"

	"github.com/Andrea-Cavallo/adOmnia/internal/codestudio"
	"github.com/Andrea-Cavallo/adOmnia/internal/git"
	"github.com/Andrea-Cavallo/adOmnia/internal/jsonutil"
	"github.com/Andrea-Cavallo/adOmnia/internal/remotessh/protocol"
)

// repoGitFunctions are the GitSync operations of the Code Studio Git panel, by binding name; the first
// argument is the repository. Those taking a token of the desktop (Host*, GitHub*) are left out on purpose:
// the server uses its own credentials.
var repoGitFunctions = map[string]reflect.Value{
	"Overview":                reflect.ValueOf(git.GetOverview),
	"ListWorktrees":           reflect.ValueOf(git.ListWorktrees),
	"RemoteWebURL":            reflect.ValueOf(git.RemoteWebURL),
	"Log":                     reflect.ValueOf(git.Log),
	"LocalReplaces":           reflect.ValueOf(git.LocalReplacesAtHead),
	"FileDiff":                reflect.ValueOf(git.FileDiff),
	"ApplyHunk":               reflect.ValueOf(git.ApplyHunkToIndex),
	"StageFile":               reflect.ValueOf(git.StageFile),
	"UnstageFile":             reflect.ValueOf(git.UnstageFile),
	"CheckoutBranch":          reflect.ValueOf(git.CheckoutBranch),
	"CheckoutRemoteBranch":    reflect.ValueOf(git.CheckoutRemoteBranch),
	"CreateAndCheckoutBranch": reflect.ValueOf(git.CreateAndCheckoutBranch),
	"DeleteLocalBranch":       reflect.ValueOf(git.DeleteLocalBranch),
	"MergeBranch":             reflect.ValueOf(git.MergeBranch),
	"Fetch":                   reflect.ValueOf(git.Fetch),
	"Stash":                   reflect.ValueOf(git.Stash),
	"StashPop":                reflect.ValueOf(git.StashPop),
	"GetRepoState":            reflect.ValueOf(git.InspectState),
	"GetConflictFileVersions": reflect.ValueOf(git.GetConflictFileVersions),
	"SaveConflictResolution":  reflect.ValueOf(git.SaveConflictResolution),
	"CheckoutConflictSide":    reflect.ValueOf(git.CheckoutConflictSide),
	"AbortIntegration":        reflect.ValueOf(git.AbortIntegration),
	"ContinueOperation":       reflect.ValueOf(git.ContinueOperation),
	"SkipOperation":           reflect.ValueOf(git.SkipOperation),
	"AbortOperation":          reflect.ValueOf(git.AbortOperation),
}

// RepoGitMethods lists what RepoGit accepts, so the desktop refuses the rest before the wire.
var RepoGitMethods = slices.Sorted(maps.Keys(repoGitFunctions))

const gitNeedsTrust = "Trust this remote folder to use Git on the server."

// VCSStatus is Service.VCSStatus for a trusted folder. Git runs programs named by the repository (hooks,
// filters, fsmonitor), so an untrusted one is not even read.
func (t *toolbox) VCSStatus(sessionID string) (codestudio.VCSStatus, error) {
	if t.requireTrust(sessionID) != nil {
		return codestudio.VCSStatus{Reason: gitNeedsTrust}, nil
	}
	return t.service.VCSStatus(sessionID)
}

// trustedGit guards the other session-scoped Git methods.
func (t *toolbox) trustedGit(method string, args []jsontext.Value) error {
	if !strings.HasPrefix(method, "VCS") || method == "VCSStatus" || len(args) == 0 {
		return nil
	}
	var sessionID string
	if err := unmarshalArg(args[0], &sessionID); err != nil {
		return err
	}
	if t.requireTrust(sessionID) != nil {
		return errors.New(gitNeedsTrust)
	}
	return nil
}

// RepoGit runs one operation of repoGitFunctions on a repository of the session, never on another folder.
func (t *toolbox) RepoGit(ctx context.Context, sessionID, repoRoot, method string, args []jsontext.Value) (any, error) {
	fn, ok := repoGitFunctions[method]
	if !ok {
		return nil, &protocol.Failure{Code: "unsupported", Message: method + " is not available in remote sessions"}
	}
	if t.requireTrust(sessionID) != nil {
		return nil, errors.New(gitNeedsTrust)
	}
	roots, err := t.service.VCSRepositories(sessionID)
	if err != nil {
		return nil, err
	}
	if !slices.Contains(roots, repoRoot) {
		return nil, errors.New("this repository is not part of the project")
	}
	root, err := jsonutil.Marshal(repoRoot)
	if err != nil {
		return nil, err
	}
	result, err := callMethod(ctx, fn, append([]jsontext.Value{root}, args...))
	if err != nil || result == nil {
		return nil, err
	}
	// The GitSync binding returns text as it is and everything else, LocalReplaces apart, as JSON text.
	if _, text := result.(string); text || method == "LocalReplaces" {
		return result, nil
	}
	raw, err := jsonutil.Marshal(result, jsontext.AllowInvalidUTF8(true))
	return string(raw), err
}

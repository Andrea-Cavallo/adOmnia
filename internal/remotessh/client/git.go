package client

import (
	"errors"
	"strings"
	"time"
)

// InvokeTimeout bounds one call. Git outlasts its own 10-minute network limit, so the answer is git's.
func InvokeTimeout(method string) time.Duration {
	if method == "RepoGit" || strings.HasPrefix(method, "VCS") {
		return 11 * time.Minute
	}
	return 2 * time.Minute
}

// repoGitOperation is the GitSync operation carried by RepoGit(session, repository, operation, args).
func repoGitOperation(method string, args []any) string {
	if method != "RepoGit" {
		return ""
	}
	if len(args) > 2 {
		if operation, _ := args[2].(string); operation != "" {
			return operation
		}
	}
	return "This Git operation"
}

// gitReads are the operations that change nothing: losing their answer needs no check.
var gitReads = map[string]bool{
	"VCSStatus": true, "VCSSelectRepository": true, "VCSFileAtRevision": true, "VCSWorkingDiff": true, "VCSFileHistory": true,
	"VCSLineHistory": true, "VCSBlame": true, "VCSChangedSymbols": true, "VCSPatchLines": true,
	"Overview": true, "ListWorktrees": true, "RemoteWebURL": true, "Log": true, "LocalReplaces": true, "FileDiff": true,
	"GetRepoState": true, "GetConflictFileVersions": true,
}

// gitOutcome says what a cut during a Git change means. The helper lets the running git finish, and nothing
// here sends it again: the user checks the branch first.
func gitOutcome(method string, args []any, err error) error {
	operation := repoGitOperation(method, args)
	if operation == "" && strings.HasPrefix(method, "VCS") {
		operation = method
	}
	if operation == "" || gitReads[operation] || !errors.Is(err, errLost) {
		return err
	}
	return &Error{Code: CodeDisconnected, Message: "The connection was lost while Git was working on the server. It may have finished: reconnect and check the branch before you try again. Nothing is sent again by itself."}
}

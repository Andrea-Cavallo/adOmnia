package main

import (
	"errors"
	"github.com/Andrea-Cavallo/adOmnia/internal/git"
	"os"
	"path/filepath"
	"strings"
)

// The monitor only operates under local trusted Code Studio projects or folders picked for agents.
func (a *AgentSpace) liveRoot(root string) (string, error) {
	if !filepath.IsAbs(root) {
		return "", errors.New("local project required")
	}
	real, err := filepath.EvalSymlinks(root)
	if err != nil {
		return "", err
	}
	if a.gitTrusted(real) {
		return real, nil
	}
	projects, err := a.Overview()
	if err != nil {
		return "", err
	}
	for _, view := range projects {
		if view.Project.Folder == real {
			return real, nil
		}
		for _, s := range view.Sessions {
			for _, agent := range s.Agents {
				if agent.Folder == real {
					return real, nil
				}
			}
		}
	}
	return "", errors.New("Git activity requires a trusted local project")
}
func (a *AgentSpace) LiveRepositories(root string) ([]string, error) {
	real, err := a.liveRoot(root)
	if err != nil {
		return nil, err
	}
	return git.LiveRepos(real), nil
}
func (a *AgentSpace) liveRepo(root, repo string) (string, error) {
	real, err := a.liveRoot(root)
	if err != nil {
		return "", err
	}
	path, err := filepath.EvalSymlinks(repo)
	if err != nil {
		return "", err
	}
	rel, err := filepath.Rel(real, path)
	if err != nil || !filepath.IsLocal(rel) || strings.Count(rel, string(filepath.Separator)) > 3 {
		return "", errors.New("repository outside project")
	}
	if fi, e := os.Lstat(filepath.Join(path, ".git")); e != nil || fi.Mode()&os.ModeSymlink != 0 {
		return "", errors.New("repository unavailable")
	}
	return path, nil
}
func (a *AgentSpace) LivePoll(root, repo string, refs map[string]string) (git.LiveResult, error) {
	path, e := a.liveRepo(root, repo)
	if e != nil {
		return git.LiveResult{}, e
	}
	return git.LivePoll(path, refs)
}
func (a *AgentSpace) LiveActors(root, repo, host, token string) ([]git.LiveActor, error) {
	path, e := a.liveRepo(root, repo)
	if e != nil {
		return nil, e
	}
	return git.LiveActors(path, host, token), nil
}
func (a *AgentSpace) LiveDetails(root, repo, base, head string) (string, error) {
	path, e := a.liveRepo(root, repo)
	if e != nil {
		return "", e
	}
	return git.LiveDetails(path, base, head)
}
func (a *AgentSpace) LivePull(root, repo, branch, head string) error {
	path, e := a.liveRepo(root, repo)
	if e != nil {
		return e
	}
	return git.LivePull(path, branch, head)
}

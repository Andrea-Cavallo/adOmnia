// Package agentspace keeps the projects and named sessions of the Agent Workspace, and runs the agents of
// the open sessions. A record never holds a credential: connections are references, state is redacted.
package agentspace

import (
	"crypto/rand"
	"encoding/json/v2"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/Andrea-Cavallo/adOmnia/internal/airedact"
	"github.com/Andrea-Cavallo/adOmnia/internal/hubagent"
	"github.com/Andrea-Cavallo/adOmnia/internal/storage"
)

const (
	bucket        = "agentspace"
	projectPrefix = "project:"
	sessionPrefix = "session:"
	contentPrefix = "content:"
	foldersKey    = "folders"

	maxNameRunes       = 80
	maxStateBytes      = 4 << 20
	maxTranscriptBytes = 256 << 10
)

// Ref points at a collection, environment or connection kept by its own module.
type Ref struct {
	ID   string `json:"id"`
	Name string `json:"name"`
}

// Refs are what a project works with; a missing one is offered for relinking.
type Refs struct {
	Collections  []Ref `json:"collections"`
	Environments []Ref `json:"environments"`
	Brokers      []Ref `json:"brokers"`
	Databases    []Ref `json:"databases"`
}

type Project struct {
	ID        string    `json:"id"`
	Name      string    `json:"name"`
	Folder    string    `json:"folder"`
	Refs      Refs      `json:"refs"`
	UpdatedAt time.Time `json:"updatedAt"`
}

// Agent is one agent of a session. An empty Folder follows the project folder.
type Agent struct {
	ID       string           `json:"id"`
	Name     string           `json:"name"`
	CLI      string           `json:"cli"`
	Model    string           `json:"model"`
	LocalURL string           `json:"localUrl"`
	Folder   string           `json:"folder"`
	Profile  hubagent.Profile `json:"profile"`
	Deny     []string         `json:"deny"`
	// Conversation is set by the first start of a CLI that can resume it.
	Conversation string `json:"conversation"`
}

type Session struct {
	ID        string    `json:"id"`
	ProjectID string    `json:"projectId"`
	Name      string    `json:"name"`
	Agents    []Agent   `json:"agents"`
	Layout    string    `json:"layout"`
	UpdatedAt time.Time `json:"updatedAt"`
}

// Content is the heavy part of a session, read only when it opens. State is JSON owned by the frontend.
type Content struct {
	State       string            `json:"state"`
	Transcripts map[string]string `json:"transcripts"`
}

// ProjectView is a project of the recents list.
type ProjectView struct {
	Project       Project   `json:"project"`
	FolderMissing bool      `json:"folderMissing"`
	Sessions      []Session `json:"sessions"`
}

func newID() string {
	var b [16]byte
	_, _ = rand.Read(b[:]) // crypto/rand never fails: it aborts the program instead
	b[6], b[8] = b[6]&0x0f|0x40, b[8]&0x3f|0x80
	return fmt.Sprintf("%x-%x-%x-%x-%x", b[:4], b[4:6], b[6:8], b[8:10], b[10:])
}

func cleanName(name string) (string, error) {
	name = strings.Join(strings.Fields(name), " ")
	if name == "" || utf8.RuneCountInString(name) > maxNameRunes {
		return "", fmt.Errorf("the name must be 1 to %d characters", maxNameRunes)
	}
	return name, nil
}

func load[T any](key string) (T, error) {
	var value T
	data, err := storage.Get(bucket, key)
	if err != nil {
		return value, err
	}
	if len(data) == 0 {
		return value, errNotFound
	}
	return value, json.Unmarshal(data, &value)
}

var errNotFound = errors.New("this project or session no longer exists")

func save(key string, value any) error {
	data, err := json.Marshal(value, json.Deterministic(true))
	if err != nil {
		return err
	}
	return storage.Put(bucket, key, data)
}

func loadAll[T any](prefix string) ([]T, error) {
	keys, err := storage.List(bucket, prefix)
	if err != nil {
		return nil, err
	}
	values := make([]T, 0, len(keys))
	for _, key := range keys {
		value, err := load[T](key)
		if err != nil {
			return nil, fmt.Errorf("%s: %w", key, err)
		}
		values = append(values, value)
	}
	return values, nil
}

func loadContent(sessionID string) (Content, error) {
	content, err := load[Content](contentPrefix + sessionID)
	if errors.Is(err, errNotFound) {
		err = nil
	}
	if content.Transcripts == nil {
		content.Transcripts = map[string]string{}
	}
	return content, err
}

// merge applies what a window saved. An empty state keeps the stored one: a detached window has no request
// tabs of its own. Everything is redacted here, whatever the caller already masked.
func (c Content) merge(state string, transcripts map[string]string, agents []Agent) (Content, error) {
	if len(state) > maxStateBytes {
		return Content{}, errors.New("the session state is too large to save")
	}
	next := Content{State: c.State, Transcripts: map[string]string{}}
	if state != "" {
		next.State = storage.RedactValueForExport([]byte(state))
	}
	for _, agent := range agents {
		text, fresh := transcripts[agent.ID]
		if !fresh {
			text = c.Transcripts[agent.ID]
		} else {
			text = redactText(tail(text, maxTranscriptBytes))
		}
		if text != "" {
			next.Transcripts[agent.ID] = text
		}
	}
	return next, nil
}

// Terminal output is prose, not source: unlike airedact these also match headers and unquoted values.
var (
	secretHeader     = regexp.MustCompile(`(?i)\b((?:proxy-)?authorization|(?:set-)?cookie|x-api-key)(["']?\s*[:=]\s*)[^\r\n]+`)
	secretScheme     = regexp.MustCompile(`(?i)\b(bearer|basic)\s+[A-Za-z0-9._~+/=-]{8,}`)
	secretAssignment = regexp.MustCompile(`(?i)\b([a-z0-9_-]*(?:password|passwd|secret|token|api_?key|access_?key))(["']?\s*[:=]\s*["']?)[^\s"',;]{4,}`)
)

func redactText(text string) string {
	text = secretHeader.ReplaceAllString(airedact.Redact(text), "$1$2***")
	text = secretScheme.ReplaceAllString(text, "$1 ***")
	return secretAssignment.ReplaceAllString(text, "$1$2***")
}

// tail keeps the last whole lines within limit bytes.
func tail(text string, limit int) string {
	if len(text) <= limit {
		return text
	}
	text = text[len(text)-limit:]
	if _, rest, found := strings.Cut(text, "\n"); found {
		return rest
	}
	return strings.ToValidUTF8(text, "")
}

// canonicalFolder resolves links, so an approved folder cannot be swapped for another one.
func canonicalFolder(folder string) (string, error) {
	if strings.TrimSpace(folder) == "" {
		return "", errors.New("choose a folder")
	}
	absolute, err := filepath.Abs(folder)
	if err != nil {
		return "", err
	}
	resolved, err := filepath.EvalSymlinks(absolute)
	if err != nil {
		return "", fmt.Errorf("the folder %s is not available", folder)
	}
	info, err := os.Stat(resolved)
	if err != nil || !info.IsDir() {
		return "", fmt.Errorf("%s is not a folder", folder)
	}
	return resolved, nil
}

// ApproveFolder records a folder the user picked in the native dialog. Agents start nowhere else.
func ApproveFolder(folder string) (string, error) {
	folder, err := canonicalFolder(folder)
	if err != nil {
		return "", err
	}
	folders, err := load[[]string](foldersKey)
	if err != nil && !errors.Is(err, errNotFound) {
		return "", err
	}
	if slices.Contains(folders, folder) {
		return folder, nil
	}
	return folder, save(foldersKey, append(folders, folder))
}

func approvedFolder(folder string) (string, error) {
	folder, err := canonicalFolder(folder)
	if err != nil {
		return "", err
	}
	folders, err := load[[]string](foldersKey)
	if err != nil && !errors.Is(err, errNotFound) {
		return "", err
	}
	if !slices.Contains(folders, folder) {
		return "", fmt.Errorf("choose %s again with Change folder to authorize it", folder)
	}
	return folder, nil
}

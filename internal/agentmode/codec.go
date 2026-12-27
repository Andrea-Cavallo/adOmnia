package agentmode

import (
	"encoding/json/v2"
	"errors"
	"fmt"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"
)

const (
	maxIdentifierBytes       = 128
	maxScopeBytes            = 4096
	maxThreadTitleRunes      = 120
	maxStoredToolResultBytes = 64 * 1024
	toolResultBlock          = "tool_result"
)

func prepareThread(thread Thread, now time.Time) (Thread, error) {
	id, err := normalizeThreadID(thread.ID)
	if err != nil {
		return Thread{}, err
	}
	scope, err := prepareScope(ThreadScope{Workspace: thread.Workspace, WorkspaceID: thread.WorkspaceID})
	if err != nil {
		return Thread{}, err
	}
	title, err := prepareTitle(thread.Title, false)
	if err != nil {
		return Thread{}, err
	}
	if !validUTF8(thread.Driver, thread.Collection, thread.Environment, thread.ConnectionID, thread.Model) {
		return Thread{}, errors.New("thread metadata must be valid UTF-8")
	}
	thread.ID = id
	thread.Workspace = scope.Workspace
	thread.WorkspaceID = scope.WorkspaceID
	thread.Title = title
	thread.Driver = strings.TrimSpace(thread.Driver)
	thread.Collection = strings.TrimSpace(thread.Collection)
	thread.Environment = strings.TrimSpace(thread.Environment)
	thread.ConnectionID = strings.TrimSpace(thread.ConnectionID)
	thread.Model = strings.TrimSpace(thread.Model)
	thread.Mode = normalizeMode(thread.Mode)
	thread.AllowedHosts = normalizeHostAllowlist(thread.AllowedHosts)
	thread.AllowedTools = nonNilStrings(thread.AllowedTools)
	thread.BudgetTokens, thread.BudgetRequests = normalizeBudget(thread.BudgetTokens, thread.BudgetRequests)
	thread.CreatedAt = now.UnixMilli()
	thread.UpdatedAt = thread.CreatedAt
	thread.ArchivedAt = 0
	thread.Usage = TokenUsage{}
	thread.RequestsSent = 0
	return thread, nil
}

func prepareRef(ref ThreadRef) (ThreadRef, error) {
	id, err := normalizeThreadID(ref.ThreadID)
	if err != nil {
		return ThreadRef{}, err
	}
	scope, err := prepareScope(ThreadScope{Workspace: ref.Workspace, WorkspaceID: ref.WorkspaceID})
	if err != nil {
		return ThreadRef{}, err
	}
	ref.ThreadID = id
	ref.Workspace = scope.Workspace
	ref.WorkspaceID = scope.WorkspaceID
	return ref, nil
}

func prepareScope(scope ThreadScope) (ThreadScope, error) {
	workspace, err := cleanScopeValue(scope.Workspace)
	if err != nil {
		return ThreadScope{}, fmt.Errorf("invalid workspace: %w", err)
	}
	workspaceID, err := cleanScopeValue(scope.WorkspaceID)
	if err != nil {
		return ThreadScope{}, fmt.Errorf("invalid workspace id: %w", err)
	}
	if workspace == "" && workspaceID == "" {
		return ThreadScope{}, errors.New("thread scope is required")
	}
	scope.Workspace = workspace
	scope.WorkspaceID = workspaceID
	return scope, nil
}

func cleanScopeValue(raw string) (string, error) {
	if !utf8.ValidString(raw) {
		return "", errors.New("must be valid UTF-8")
	}
	value := strings.TrimSpace(raw)
	if len(value) > maxScopeBytes {
		return "", errors.New("is too long")
	}
	for _, r := range value {
		if unicode.IsControl(r) {
			return "", errors.New("must not contain control characters")
		}
	}
	return value, nil
}

func normalizeThreadID(raw string) (string, error) {
	id, err := normalizeIdentifier(raw, "thread id")
	if err != nil {
		return "", err
	}
	// Keep the former index.json identifier reserved when exchanging existing wire data.
	if id == "index" {
		return "", errors.New("invalid thread id")
	}
	return id, nil
}

func normalizeTurnID(raw string) (string, error) {
	return normalizeIdentifier(raw, "turn id")
}

func normalizeIdentifier(raw, kind string) (string, error) {
	id := strings.TrimSpace(raw)
	if id == "" || len(id) > maxIdentifierBytes {
		return "", fmt.Errorf("invalid %s", kind)
	}
	for index := 0; index < len(id); index++ {
		char := id[index]
		switch {
		case char >= 'a' && char <= 'z', char >= 'A' && char <= 'Z', char >= '0' && char <= '9', char == '-', char == '_':
		default:
			return "", fmt.Errorf("invalid %s", kind)
		}
	}
	return id, nil
}

func prepareTitle(raw string, required bool) (string, error) {
	if !utf8.ValidString(raw) {
		return "", errors.New("thread title must be valid UTF-8")
	}
	title := strings.Join(strings.Fields(raw), " ")
	if required && title == "" {
		return "", errors.New("thread title is required")
	}
	if utf8.RuneCountInString(title) > maxThreadTitleRunes {
		title = string([]rune(title)[:maxThreadTitleRunes])
	}
	return title, nil
}

func prepareTurn(threadID string, turn Turn, now time.Time) (Turn, error) {
	id, err := normalizeTurnID(turn.ID)
	if err != nil {
		return Turn{}, err
	}
	turn.ID = id
	turn.ThreadID = threadID
	turn.CreatedAt = now.UnixMilli()
	if !validTurnUTF8(turn) {
		return Turn{}, errors.New("turn content must be valid UTF-8")
	}
	turn.Messages = boundToolResults(turn.Messages)
	turn.Warnings = nonNilStrings(turn.Warnings)
	if err := validateTurn(turn); err != nil {
		return Turn{}, err
	}
	return turn, nil
}

func validateTurn(turn Turn) error {
	if _, err := normalizeTurnID(turn.ID); err != nil {
		return err
	}
	if _, err := normalizeThreadID(turn.ThreadID); err != nil {
		return err
	}
	if turn.CreatedAt < 0 {
		return errors.New("turn creation time must not be negative")
	}
	if turn.RequestsSent < 0 {
		return errors.New("turn sent-request count must not be negative")
	}
	if err := validateUsage(turn.Usage); err != nil {
		return err
	}
	if !validTurnUTF8(turn) {
		return errors.New("turn content must be valid UTF-8")
	}
	for _, message := range turn.Messages {
		if strings.TrimSpace(message.Role) == "" {
			return errors.New("turn message role is required")
		}
		for _, block := range message.Blocks {
			if strings.TrimSpace(block.Type) == "" {
				return errors.New("turn content block type is required")
			}
		}
	}
	return nil
}

func validTurnUTF8(turn Turn) bool {
	if !validUTF8(turn.Text, turn.Error) {
		return false
	}
	for _, warning := range turn.Warnings {
		if !validUTF8(warning) {
			return false
		}
	}
	for _, message := range turn.Messages {
		if !validUTF8(message.Role) {
			return false
		}
		for _, block := range message.Blocks {
			if !validUTF8(block.Type, block.Text, block.ID, block.Name, block.Input, block.Signature) {
				return false
			}
		}
	}
	return true
}

func validUTF8(values ...string) bool {
	for _, value := range values {
		if !utf8.ValidString(value) {
			return false
		}
	}
	return true
}

func boundToolResults(messages []Message) []Message {
	bounded := make([]Message, len(messages))
	for index, message := range messages {
		bounded[index].Role = message.Role
		bounded[index].Blocks = make([]ContentBlock, len(message.Blocks))
		for blockIndex, block := range message.Blocks {
			if block.Type == toolResultBlock {
				block.Text = boundToolResultText(block.Text)
			}
			bounded[index].Blocks[blockIndex] = block
		}
	}
	return bounded
}

func boundToolResultText(text string) string {
	if len(text) <= maxStoredToolResultBytes {
		return text
	}
	cut := maxStoredToolResultBytes
	for cut > 0 && !utf8.RuneStart(text[cut]) {
		cut--
	}
	return text[:cut] + fmt.Sprintf("\n[cut: %d more bytes were not kept in the chat]", len(text)-cut)
}

func decodeThread(encoded []byte, expectedID string) (Thread, error) {
	var thread Thread
	if err := json.Unmarshal(encoded, &thread); err != nil {
		return Thread{}, fmt.Errorf("decode thread: %w", err)
	}
	id, err := normalizeThreadID(thread.ID)
	if err != nil || id != expectedID {
		return Thread{}, errors.New("stored thread id does not match its key")
	}
	scope, err := prepareScope(ThreadScope{Workspace: thread.Workspace, WorkspaceID: thread.WorkspaceID})
	if err != nil {
		return Thread{}, err
	}
	title, err := prepareTitle(thread.Title, false)
	if err != nil {
		return Thread{}, err
	}
	if thread.CreatedAt < 0 || thread.UpdatedAt < 0 || thread.ArchivedAt < 0 || thread.RequestsSent < 0 {
		return Thread{}, errors.New("stored thread counts and timestamps must not be negative")
	}
	if thread.Mode != "" && normalizeMode(thread.Mode) != thread.Mode {
		return Thread{}, errors.New("stored thread mode is invalid")
	}
	hosts := normalizeHostAllowlist(thread.AllowedHosts)
	if !equalStrings(hosts, thread.AllowedHosts) {
		return Thread{}, errors.New("stored thread host allowlist is invalid")
	}
	tokens, requests := normalizeBudget(thread.BudgetTokens, thread.BudgetRequests)
	if tokens != thread.BudgetTokens || requests != thread.BudgetRequests {
		return Thread{}, errors.New("stored thread budget is invalid")
	}
	if err := validateUsage(thread.Usage); err != nil {
		return Thread{}, err
	}
	thread.ID = id
	thread.Workspace = scope.Workspace
	thread.WorkspaceID = scope.WorkspaceID
	thread.Title = title
	thread.AllowedHosts = hosts
	thread.AllowedTools = nonNilStrings(thread.AllowedTools)
	return thread, nil
}

func decodeTurn(encoded []byte, threadID, turnID string) (Turn, error) {
	var turn Turn
	if err := json.Unmarshal(encoded, &turn); err != nil {
		return Turn{}, fmt.Errorf("decode turn: %w", err)
	}
	id, err := normalizeTurnID(turn.ID)
	if err != nil || id != turnID {
		return Turn{}, errors.New("stored turn id does not match its key")
	}
	if turn.ThreadID != threadID {
		return Turn{}, errors.New("stored turn thread id does not match its key")
	}
	turn.ID = id
	if turn.Messages == nil {
		turn.Messages = []Message{}
	}
	for index := range turn.Messages {
		if turn.Messages[index].Blocks == nil {
			turn.Messages[index].Blocks = []ContentBlock{}
		}
	}
	turn.Warnings = nonNilStrings(turn.Warnings)
	if err := validateTurn(turn); err != nil {
		return Turn{}, err
	}
	return turn, nil
}

func nonNilStrings(values []string) []string {
	out := make([]string, len(values))
	copy(out, values)
	return out
}

func equalStrings(left, right []string) bool {
	if len(left) != len(right) {
		return false
	}
	for index := range left {
		if left[index] != right[index] {
			return false
		}
	}
	return true
}

func threadMetaKey(id string) []byte {
	return []byte(threadMetaPrefix + id)
}

func turnPrefix(threadID string) string {
	return turnKeyPrefix + threadID + ":"
}

func turnKey(threadID, turnID string) []byte {
	return []byte(turnPrefix(threadID) + turnID)
}

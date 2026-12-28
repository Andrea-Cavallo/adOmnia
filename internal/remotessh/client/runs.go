package client

import (
	"context"
	"encoding/json/v2"
	"slices"
	"strings"
)

// runConfigurationChanges are the calls after which the desktop saves the run configurations again.
var runConfigurationChanges = map[string]bool{
	"SaveRunConfiguration": true, "DuplicateRunConfiguration": true, "RenameRunConfiguration": true,
	"ReorderRunConfigurations": true, "DeleteRunConfiguration": true,
}

// noteRun gives a run or test run its desktop id, <session>~<helper run id>, so the calls that carry only
// that id reach the right server. An event and the answer to the call that started it can come in any order.
func (s *remoteSession) noteRun(desktopID, remoteID string) {
	if remoteID != "" {
		s.runs[desktopID+"~"+remoteID] = remoteID
	}
}

// noteStarted reads the run id in the answer of the calls that start a process.
func (s *remoteSession) noteStarted(desktopID, method string, result any) {
	key := ""
	switch method {
	case "StartRun", "StartConfiguredRun", "StartConfiguredBuild", "RestartRun", "InstallGopls", "InstallDelve", "StartDebug",
		"StartJavaDebug", "StartPythonDebug", "StartRustDebug", "StartWebDebug", "StartJavaMain",
		"InstallProvidedLanguageServer", "InstallDebugger", "InstallTestRunner", "InstallRustDebugger", "InstallWebDebugger",
		"InstallJavaDecompiler", "CreatePythonEnvironment", "InstallPythonDependencies", "InstallPythonTool",
		"InstallWebDependencies", "InstallSystemTool", "InstallRust", "InstallRustToolchain", "InstallRustComponent":
		key = "id"
	case "StartTests":
		key = "runId"
	}
	answer, _ := result.(map[string]any)
	remoteID, _ := answer[key].(string)
	s.noteRun(desktopID, remoteID)
}

// deadResource answers a call about a terminal or run that ended with its connection.
func deadResource(method string) error {
	switch method {
	case "CloseTerminal", "ForgetRun", "StopRun", "StopDebug":
		return nil // already gone: only the tab is left to close
	case "RestartRun", "WriteRunInput", "GetTestRun", "GetTestOutput":
		return &Error{Code: CodeDisconnected, Message: "This run ended with its connection. Start it again."}
	}
	if strings.HasPrefix(method, "Debug") {
		return &Error{Code: CodeDisconnected, Message: "This debug session ended with its connection. Start it again."}
	}
	return &Error{Code: CodeDisconnected, Message: "This terminal ended with its connection. Open a new one."}
}

// saveRunConfigurations keeps a copy on the desktop: the helper forgets them when it stops.
func (m *Manager) saveRunConfigurations(ctx context.Context, id string, session *remoteSession) error {
	if m.Store == nil {
		return nil
	}
	raw, err := m.call(ctx, id, "ListRunConfigurations", session.remoteID)
	if err != nil {
		return err
	}
	var configs []map[string]any
	if err := json.Unmarshal(raw, &configs); err != nil {
		return err
	}
	// The shared ones live in the project, in .adomnia/run-configurations.json.
	configs = slices.DeleteFunc(configs, func(config map[string]any) bool { return config["shared"] == true })
	for _, config := range configs {
		redactSecrets(config["environment"])
		if docker, ok := config["docker"].(map[string]any); ok {
			redactSecrets(docker["buildArgs"])
		}
	}
	return m.Store.SetRunConfigurations(id, session.root, configs)
}

func redactSecrets(entries any) {
	list, _ := entries.([]any)
	for _, item := range list {
		if entry, ok := item.(map[string]any); ok && entry["secret"] == true {
			entry["value"] = ""
		}
	}
}

// restoreRunConfigurations gives a new helper session the configurations saved for that folder.
func (m *Manager) restoreRunConfigurations(ctx context.Context, id, root, remoteID string) error {
	if m.Store == nil {
		return nil
	}
	configs, err := m.Store.RunConfigurations(id, root)
	if err != nil {
		return err
	}
	// Also with none saved: the helper loads the ones shared in the project, which keep their ids.
	if configs == nil {
		configs = []map[string]any{}
	}
	_, err = m.call(ctx, id, "RestoreRunConfigurations", remoteID, configs)
	return err
}

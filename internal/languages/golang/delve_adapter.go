package golang

import (
	"encoding/json/v2"
	"fmt"
	"path/filepath"
	"regexp"
	"runtime"
	"strings"

	"github.com/Andrea-Cavallo/adOmnia/internal/ide/dap"
)

const (
	debugModeAttach = "attach"
	debugModeRemote = "remote"
)

type DebugRequest struct {
	SessionID dap.SessionID `json:"sessionId"`
	// Mode è "debug" (programma), "test", "attach" (processo locale) o "remote" (dlv --headless già avviato).
	Mode string `json:"mode"`
	// ProcessID è il processo a cui agganciarsi in modalità attach.
	ProcessID int `json:"processId,omitzero"`
	// Address è host:porta del server Delve in modalità remote.
	Address string `json:"address,omitempty"`
	// Source roots for a container/remote checkout; DAP maps local -> remote.
	RemoteSourceRoot string `json:"remoteSourceRoot,omitempty"`
	LocalSourceRoot  string `json:"localSourceRoot,omitempty"`
	// WorkingDirectory è la cartella del modulo relativa al progetto.
	WorkingDirectory string `json:"workingDirectory"`
	// Target è il package relativo al modulo, es. "." o "./cmd/api".
	Target           string            `json:"target"`
	TestName         string            `json:"testName,omitempty"`
	ProgramArguments []string          `json:"programArguments,omitempty"`
	BuildTags        []string          `json:"buildTags,omitempty"`
	Environment      map[string]string `json:"environment,omitempty"`
	// EnvFile e BuildFlags arrivano dalla configurazione Run attiva.
	EnvFile    string   `json:"envFile,omitempty"`
	BuildFlags []string `json:"buildFlags,omitempty"`
}

func delveLaunchArguments(buildDir string, request DebugRequest, program, moduleDir string) (string, map[string]any) {
	switch request.Mode {
	case debugModeAttach:
		return "attach", map[string]any{"request": "attach", "mode": "local", "processId": request.ProcessID}
	case debugModeRemote:
		args := map[string]any{"request": "attach", "mode": "remote"}
		if request.RemoteSourceRoot != "" && request.LocalSourceRoot != "" {
			args["substitutePath"] = []map[string]string{{"from": request.LocalSourceRoot, "to": request.RemoteSourceRoot}}
		}
		return "attach", args
	}
	arguments := map[string]any{
		"request": "launch", "mode": request.Mode, "program": program, "cwd": moduleDir, "stopOnEntry": false,
		"output": filepath.Join(buildDir, debugBinaryName()),
		// Variabili di package nel pannello Variables e solo le goroutine dell'utente.
		"showGlobalVariables": true, "hideSystemGoroutines": true,
	}
	args := append([]string(nil), request.ProgramArguments...)
	if request.Mode == "test" && request.TestName != "" {
		args = append([]string{"-test.run", request.TestName}, args...)
	}
	if len(args) > 0 {
		arguments["args"] = args
	}
	buildFlags := append([]string(nil), request.BuildFlags...)
	if len(request.BuildTags) > 0 {
		buildFlags = append(buildFlags, "-tags="+strings.Join(request.BuildTags, ","))
	}
	if len(buildFlags) > 0 {
		arguments["buildFlags"] = strings.Join(buildFlags, " ")
	}
	return "launch", arguments
}
func debugTitle(request DebugRequest) string {
	switch request.Mode {
	case debugModeAttach:
		return fmt.Sprintf("attach %d", request.ProcessID)
	case debugModeRemote:
		return "remote " + request.Address
	}
	if request.Mode == "test" {
		name := request.TestName
		if name == "^$" {
			for index, argument := range request.ProgramArguments {
				if argument == "-test.bench" && index+1 < len(request.ProgramArguments) {
					name = request.ProgramArguments[index+1]
				}
			}
		}
		if name = strings.NewReplacer("^", "", "$", "").Replace(name); name != "" {
			return name
		}
		return "tests " + request.Target
	}
	target := strings.TrimPrefix(strings.TrimSpace(request.Target), "./")
	if target == "" || target == "." {
		return "main"
	}
	return target
}
func debugBinaryName() string {
	if runtime.GOOS == "windows" {
		return "__debug_bin.exe"
	}
	return "__debug_bin"
}
func explainLaunchError(err error) error {
	if strings.Contains(err.Error(), "too old for this version of Delve") {
		return fmt.Errorf("the project Go SDK is older than this Delve supports: select a newer SDK (Go → Go SDKs & Toolchains…) or point to a compatible dlv (Go → Tool Paths…). Details: %w", err)
	}
	// Yama, a container without SYS_PTRACE or a seccomp profile: a policy of the machine, not ours to change.
	if message := err.Error(); strings.Contains(message, "ptrace") || strings.Contains(message, "operation not permitted") {
		return fmt.Errorf("the system does not let Delve control the program (ptrace is not permitted): the administrator of this machine or container decides it, adOmnia does not change it. Running without the debugger still works. Details: %w", err)
	}
	return fmt.Errorf("starting the program under debug failed: %w", err)
}

const (
	evaluateErrorPrefix = "Unable to evaluate expression: "
	evaluateNeedsCall   = "function calls not allowed without using 'call'"
)

var missingSymbol = regexp.MustCompile(`could not find symbol (?:value for )?(\S+)`)

// explainEvaluateError traduce gli errori di Delve in messaggi brevi e azionabili.
func explainEvaluateError(err error, context string) error {
	message := strings.TrimPrefix(err.Error(), evaluateErrorPrefix)
	if match := missingSymbol.FindStringSubmatch(message); match != nil {
		return fmt.Errorf("%s is not visible in the selected frame", match[1])
	}
	if strings.Contains(message, evaluateNeedsCall) && context != "repl" {
		return fmt.Errorf("function calls run only from the Debug console")
	}
	return fmt.Errorf("%s", message)
}

// buildTagPattern accetta solo tag di build Go validi ([A-Za-z0-9._-]+, senza spazi o virgole).
var buildTagPattern = regexp.MustCompile(`^[A-Za-z0-9._-]+$`)

// validate controlla i campi provenienti dalla configurazione prima di passare al debugger:
// tag e flag di build non devono iniettare opzioni, l'indirizzo remote non deve contenere
// caratteri di controllo.
func (r DebugRequest) validate() error {
	for _, tag := range r.BuildTags {
		if tag == "" || !buildTagPattern.MatchString(tag) {
			return fmt.Errorf("invalid build tag %q: use letters, digits, '.', '_' or '-'", tag)
		}
	}
	for _, flag := range r.BuildFlags {
		if strings.ContainsAny(flag, "\r\n\x00") {
			return fmt.Errorf("invalid build flag: must not contain control characters")
		}
	}
	if r.Mode == debugModeRemote {
		if strings.TrimSpace(r.Address) == "" || strings.ContainsAny(r.Address, "\r\n\x00 \t") {
			return fmt.Errorf("enter the Delve server address as host:port")
		}
	}
	return nil
}

func (*Language) DebugAdapter(request dap.LaunchRequest) (dap.AdapterSpec, error) {
	var options DebugRequest
	if err := json.Unmarshal(request.LanguageOptions, &options); err != nil {
		return dap.AdapterSpec{}, err
	}
	if err := options.validate(); err != nil {
		return dap.AdapterSpec{}, err
	}
	spec := dap.AdapterSpec{AdapterID: ID, Executable: request.Executable, Arguments: []string{"dap", "--listen=127.0.0.1:0"}, Environment: request.Environment, WorkingDirectory: request.WorkingDirectory, Transport: dap.TCPListen, ReadyPattern: `^DAP server listening at: (.*)$`, Title: debugTitle(options), Detach: options.Mode == debugModeAttach || options.Mode == debugModeRemote, PanicFunction: "runtime.gopanic", ExplainError: explainLaunchError, ExplainEvaluateError: explainEvaluateError}
	if options.Mode == debugModeRemote {
		spec.Address = options.Address
	}
	spec.Launch = func(buildDir string) (string, map[string]any) {
		return delveLaunchArguments(buildDir, options, request.Program, request.WorkingDirectory)
	}
	spec.RetryEvaluate = func(expression, context string, err error) (string, bool) {
		if context == "repl" && strings.Contains(err.Error(), evaluateNeedsCall) {
			return "call " + expression, true
		}
		return "", false
	}
	return spec, nil
}
func DebugTitle(request DebugRequest) string { return debugTitle(request) }
func DebugBinaryName() string                { return debugBinaryName() }

package codestudio

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/Andrea-Cavallo/adOmnia/internal/ide/language"
	"github.com/Andrea-Cavallo/adOmnia/internal/ide/run"
	"github.com/Andrea-Cavallo/adOmnia/internal/jsonutil"
	"github.com/Andrea-Cavallo/adOmnia/internal/languages/golang"
	"github.com/Andrea-Cavallo/adOmnia/internal/languages/java"
)

// ListDependencies legge i requirement del go.mod scelto senza modificarlo.
func (s *Service) ListDependencies(sessionID, moduleDirectory string) (DependencyState, error) {
	session, err := s.session(sessionID)
	if err != nil {
		return DependencyState{}, err
	}
	return readDependencyState(session.Project, moduleDirectory)
}

// StartDependencyAction esegue go get soltanto dopo anteprima e conferma esplicita.
func (s *Service) StartDependencyAction(request DependencyActionRequest) (Execution, error) {
	if !request.Confirmed {
		return Execution{}, fmt.Errorf("explicit confirmation required before changing dependencies")
	}
	session, err := s.session(string(request.SessionID))
	if err != nil {
		return Execution{}, err
	}
	if session.Project.Authorization != AuthorizationPermitted {
		return Execution{}, fmt.Errorf("explicitly authorize the tools for this project")
	}
	state, err := readDependencyState(session.Project, request.ModuleDirectory)
	if err != nil {
		return Execution{}, err
	}
	arguments, err := dependencyArguments(request, state.ModuleDirectory)
	if err != nil {
		return Execution{}, err
	}
	target := s.runTarget(session, nil)
	binary, err := s.toolchain.GoBinary(session.ID)
	if err != nil && target != nil {
		binary, err = "go", nil // nella distro conta il go del suo PATH
	}
	if err != nil {
		return Execution{}, errors.New("go unavailable: detect or configure the toolchain before changing dependencies")
	}
	environment, err := s.toolchain.Environment(session.ID, nil)
	if err != nil {
		return Execution{}, err
	}
	spec, err := applyRemote(session, RunRequest{Remote: target}, CommandSpec{
		SessionID: session.ID, Kind: "dependency", Executable: binary, Arguments: arguments,
		WorkingDirectory: state.ModuleDirectory, Environment: environment, DisplayCommand: displayCommand("go", arguments),
	})
	if err != nil {
		return Execution{}, err
	}
	return s.processes.Start(spec)
}

func (s *Service) executionEnvironment(id SessionID, languageID string, overrides map[string]string) ([]string, error) {
	var environment []string
	var err error
	if languageID == golang.ID || languageID == "" {
		environment, err = s.toolchain.Environment(id, overrides)
	} else {
		environment, err = run.Environment(overrides)
	}
	if err != nil {
		return nil, err
	}
	// Il JDK scelto per il progetto vale per **ogni** sua esecuzione: Run, Debug, Test e anche i
	// comandi liberi (il `./mvnw test` di una run configuration *Command*). Con il solo JDK di
	// sistema un progetto Java 25 muore con "release version 25 not supported".
	return append(environment, java.JavaEnvironment(s.projectJavaHome(id))...), nil
}

// Language kinds are declared by adapters.
func (s *Service) runAdapter(id, kind string) (language.Runner, error) {
	if id == "" {
		id = golang.ID
	}
	adapter, ok := s.workspace.languages.Get(id)
	if !ok {
		return nil, fmt.Errorf("language not registered: %s", id)
	}
	runner, ok := adapter.(language.Runner)
	if !ok || !slices.Contains(runner.RunKinds(), kind) {
		return nil, fmt.Errorf("unsupported run type: %s", kind)
	}
	return runner, nil
}

// runCommandSpec traduce il tipo richiesto nell'eseguibile e negli argomenti strutturati, mai in una riga di shell.
func (s *Service) runCommandSpec(sessionID SessionID, kind, workingDirectory, target string, request RunRequest) (CommandSpec, error) {
	if kind == "binary" {
		executable, err := resolveProjectBinary(workingDirectory, target)
		if err != nil {
			return CommandSpec{}, err
		}
		display := displayCommand(target, nil)
		if len(request.ProgramArguments) > 0 {
			display += fmt.Sprintf(" <%d program args>", len(request.ProgramArguments))
		}
		return CommandSpec{Executable: executable, Arguments: append([]string(nil), request.ProgramArguments...), DisplayCommand: display}, nil
	}
	runner, err := s.runAdapter(request.Language, kind)
	if err != nil {
		return CommandSpec{}, err
	}
	var binary string
	if request.Language == "" || request.Language == golang.ID {
		binary, err = s.toolchain.GoBinary(sessionID)
		if err != nil && request.Remote != nil {
			binary, err = "go", nil // nell'ambiente remoto conta il go del suo PATH, non quello locale
		}
		if err != nil {
			return CommandSpec{}, errors.New("go unavailable: detect or configure the toolchain before running")
		}
	}
	options := request.LanguageOptions
	if len(options) == 0 {
		options, err = jsonutil.Marshal(golang.RunOptions{GoArguments: request.GoArguments, BuildTags: request.BuildTags, ExtraTargets: request.ExtraTargets})
		if err != nil {
			return CommandSpec{}, err
		}
	}
	session, err := s.session(string(sessionID))
	if err != nil {
		return CommandSpec{}, err
	}
	environment, err := s.executionEnvironment(sessionID, request.Language, request.Environment)
	if err != nil {
		return CommandSpec{}, err
	}
	if request.Language == java.ID && kind == java.KindMain {
		if spec, ok := s.javaDirectLaunch(session, workingDirectory, request, environment); ok {
			return spec, nil
		}
	}
	return s.runConfigs.core.CommandSpec(runner, run.Request{Environment: environment, Kind: kind, Root: session.Project.RealPath, WorkingDirectory: workingDirectory, Target: target, Executable: binary, ProgramArguments: request.ProgramArguments, LanguageOptions: options})
}

// resolveProjectBinary risolve un binario già compilato, confinato al progetto e non una cartella.
func resolveProjectBinary(workingDirectory, target string) (string, error) {
	path := filepath.Clean(filepath.Join(workingDirectory, filepath.FromSlash(target)))
	info, err := os.Stat(path)
	if err != nil {
		return "", fmt.Errorf("binary not found: build the project first (%s)", target)
	}
	if info.IsDir() {
		return "", fmt.Errorf("%s is a folder, not a binary", target)
	}
	return path, nil
}

// StartRun avvia build, run, test, vet, generate, install, tidy o un binario compilato con argomenti strutturati.
func (s *Service) StartRun(request RunRequest) (Execution, error) {
	session, err := s.session(string(request.SessionID))
	if err != nil {
		return Execution{}, err
	}
	if session.Project.Authorization != AuthorizationPermitted {
		return Execution{}, fmt.Errorf("explicitly authorize the tools for this project")
	}
	if request.Remote != nil && s.refuseRunTargets.Load() {
		return Execution{}, fmt.Errorf("this configuration runs on %s: in a Remote SSH session choose \"This server\" in its Run target", request.Remote.Label())
	}
	request.Remote = s.runTarget(session, request.Remote)
	request.Environment = s.withSharedEnvironment(request.Environment)
	kind := strings.ToLower(strings.TrimSpace(request.Kind))
	switch kind {
	case osgiBuildKind:
		return s.StartJavaOsgiBuild(string(request.SessionID))
	case osgiRunKind:
		result, err := s.StartJavaOsgiRun(string(request.SessionID))
		return result.Execution, err
	}
	if !isToolRunKind(kind) && kind != string(RunKindCommand) && kind != "binary" {
		if _, err := s.runAdapter(request.Language, kind); err != nil {
			return Execution{}, err
		}
	}
	workingDirectory, err := s.documents.resolveDirectory(session.Project, request.WorkingDirectory)
	if err != nil {
		return Execution{}, err
	}
	if isToolRunKind(kind) {
		return s.startToolRun(session, kind, workingDirectory, request)
	}
	if kind == string(RunKindCommand) || kind == string(RunKindGoTool) {
		return s.startCommandRun(session, kind, workingDirectory, request)
	}
	target := strings.TrimSpace(request.Target)
	if target == "" {
		target = "."
	}
	if (kind == "run" || kind == "build") && len(request.ExtraTargets) == 0 {
		workingDirectory, target, err = s.resolveLanguageRunTarget(session, request.Language, kind, workingDirectory, target)
		if err != nil {
			return Execution{}, err
		}
	}
	if err := validateRunTarget(session.Project.RealPath, workingDirectory, target); err != nil {
		return Execution{}, err
	}
	for _, extra := range request.ExtraTargets {
		if err := validateRunTarget(session.Project.RealPath, workingDirectory, extra); err != nil {
			return Execution{}, err
		}
	}
	if err := validateGoArguments(session.Project.RealPath, workingDirectory, request.GoArguments); err != nil {
		return Execution{}, err
	}
	languageID := request.Language
	if kind == "binary" {
		languageID = "generic"
	}
	environment, err := s.executionEnvironment(session.ID, languageID, request.Environment)
	if err != nil {
		return Execution{}, err
	}
	spec, err := s.runCommandSpec(session.ID, kind, workingDirectory, target, request)
	if err != nil {
		return Execution{}, err
	}
	spec.SessionID, spec.Kind, spec.WorkingDirectory = session.ID, kind, workingDirectory
	if spec.Environment == nil {
		spec.Environment = environment
	}
	if spec, err = applyRemote(session, request, spec); err != nil {
		return Execution{}, err
	}
	execution, err := s.processes.Start(spec)
	if err != nil {
		return Execution{}, err
	}
	request.SessionID = session.ID
	request.WorkingDirectory = workingDirectory
	s.rememberRunRequest(execution.ID, request)
	return execution, nil
}

// rememberRunRequest conserva la richiesta strutturata per Rerun.
func (s *Service) rememberRunRequest(runID RunID, request RunRequest) {
	s.runMu.Lock()
	s.runRequests[runID] = request
	s.pruneRunRequestsLocked()
	s.runMu.Unlock()
}

var validateRunTarget = run.ValidateTarget

var validateGoArguments = golang.ValidateGoArguments

// StopRun arresta in modo idempotente l'esecuzione indicata.
func (s *Service) StopRun(runID string) error {
	return s.processes.Stop(RunID(runID))
}

// ForgetRun chiude dalla lista un'esecuzione terminata; una ancora attiva va prima fermata.
func (s *Service) ForgetRun(runID string) error {
	id := RunID(runID)
	if !s.processes.Forget(id) {
		return errors.New("stop the run before closing it")
	}
	s.runMu.Lock()
	delete(s.runRequests, id)
	s.runMu.Unlock()
	return nil
}

// RestartRun arresta l'esecuzione e riapplica la configurazione strutturata originale.
func (s *Service) RestartRun(runID string) (Execution, error) {
	id := RunID(runID)
	s.runMu.RLock()
	request, ok := s.runRequests[id]
	s.runMu.RUnlock()
	if !ok {
		return Execution{}, fmt.Errorf("run configuration not found")
	}
	if err := s.processes.Stop(id); err != nil {
		return Execution{}, err
	}
	if !s.processes.WaitStopped(id, 3*time.Second) {
		return Execution{}, errors.New("the previous run did not stop in time: retry")
	}
	return s.StartRun(request)
}

// WriteRunInput invia input alla console interattiva indicata.
func (s *Service) WriteRunInput(runID, text string) error {
	return s.processes.WriteStdin(RunID(runID), text)
}

// ListRuns restituisce le esecuzioni della sessione senza valori di environment.
func (s *Service) ListRuns(sessionID string) ([]Execution, error) {
	if _, err := s.session(sessionID); err != nil {
		return nil, err
	}
	return s.processes.List(SessionID(sessionID)), nil
}

// HasActiveRuns permette al frontend di chiedere conferma prima di chiudere una sessione.
func (s *Service) HasActiveRuns(sessionID string) bool {
	return s.processes.HasActiveSession(SessionID(sessionID))
}

// HasAnyActiveRuns indica se una sessione IDE possiede ancora processi attivi.
func (s *Service) HasAnyActiveRuns() bool {
	return s.processes.HasActive()
}

// pruneRunRequestsLocked scarta le richieste delle esecuzioni già uscite dallo
// storico del ProcessManager, così la mappa non cresce senza limite.
func (s *Service) pruneRunRequestsLocked() {
	if len(s.runRequests) <= maxExecutionHistory {
		return
	}
	known := make(map[RunID]struct{}, maxExecutionHistory)
	for _, execution := range s.processes.List("") {
		known[execution.ID] = struct{}{}
	}
	for runID := range s.runRequests {
		if _, ok := known[runID]; !ok {
			delete(s.runRequests, runID)
		}
	}
}

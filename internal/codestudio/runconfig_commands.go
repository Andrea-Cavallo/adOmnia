package codestudio

import (
	"encoding/json/jsontext"
	"encoding/json/v2"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"

	"github.com/Andrea-Cavallo/adOmnia/internal/ide/run"
	"github.com/Andrea-Cavallo/adOmnia/internal/jsonutil"
	"github.com/Andrea-Cavallo/adOmnia/internal/languages/golang"
)

const (
	sharedRunConfigFile     = ".adomnia/run-configurations.json"
	maxSharedRunConfigBytes = 1 << 20
)

// normalizeCommandConfiguration preserves the legacy facade while core owns common rules.
func normalizeCommandConfiguration(config RunConfiguration) (RunConfiguration, error) {
	if config.Kind == RunKindGoTool {
		config.Target = strings.TrimSpace(config.Target)
		config.Files, config.BinaryPath, config.Compound = nil, "", nil
		return config, golang.New().ValidateRunConfiguration(toCoreConfiguration(config))
	}
	normalized, err := run.NormalizeCommandConfiguration(toCoreConfiguration(config))
	config.Target, config.Files, config.BinaryPath, config.Compound, config.PreRun, config.PostRun = normalized.Target, normalized.Files, normalized.BinaryPath, normalized.Compound, normalized.PreRun, normalized.PostRun
	return config, err
}

// startCommandRun avvia un comando qualsiasi o un sottocomando go, senza shell, nella working directory.
func (s *Service) startCommandRun(session Session, kind, workingDirectory string, request RunRequest) (Execution, error) {
	target := strings.TrimSpace(request.Target)
	languageID := "generic"
	if kind == string(RunKindGoTool) {
		languageID = golang.ID
	}
	environment, err := s.executionEnvironment(session.ID, languageID, request.Environment)
	if err != nil {
		return Execution{}, err
	}
	var spec CommandSpec
	if kind == string(RunKindGoTool) {
		if !golang.ValidSubcommand(target) {
			return Execution{}, fmt.Errorf("invalid go command: %q", target)
		}
		spec, err = s.runCommandSpec(session.ID, kind, workingDirectory, target, request)
		if err != nil {
			return Execution{}, err
		}
	} else if request.Remote != nil {
		// Il comando esiste nell'ambiente remoto: non si cerca sul PATH locale.
		if target == "" || strings.HasPrefix(target, "-") {
			return Execution{}, fmt.Errorf("invalid command: %q", target)
		}
		spec = CommandSpec{Executable: target, Arguments: append([]string(nil), request.ProgramArguments...)}
	} else {
		spec, err = run.Command(session.Project.RealPath, workingDirectory, target, request.ProgramArguments)
		if err != nil {
			return Execution{}, err
		}
	}
	spec.SessionID, spec.Kind, spec.WorkingDirectory, spec.Environment = session.ID, kind, workingDirectory, environment
	if spec, err = applyRemote(session, request, spec); err != nil {
		return Execution{}, err
	}
	execution, err := s.processes.Start(spec)
	if err != nil {
		return Execution{}, err
	}
	request.SessionID, request.WorkingDirectory, request.Kind = session.ID, workingDirectory, kind
	s.rememberRunRequest(execution.ID, request)
	return execution, nil
}

// validateCompound accetta solo configurazioni esistenti della sessione e non a loro volta compound.
func (s *Service) validateCompound(session Session, config RunConfiguration) error {
	for _, id := range config.Compound {
		member, err := s.runConfigs.Get(session.ID, id)
		if err != nil {
			return fmt.Errorf("la compound cita una configurazione inesistente: %s", id)
		}
		if member.Kind == RunKindCompound {
			return fmt.Errorf("a compound cannot contain another compound (%s)", member.Name)
		}
	}
	return nil
}

type sharedRunConfigurations struct {
	Format         string             `json:"format"`
	Version        int                `json:"version"`
	Configurations []RunConfiguration `json:"configurations"`
}

// syncSharedRunConfigurations riscrive .adomnia/run-configurations.json con le configurazioni condivise:
// JSON leggibile e stabile per Git, senza valori segreti né stato personale (pin, riavvio al salvataggio).
func (s *Service) syncSharedRunConfigurations(session Session) {
	path := filepath.Join(session.Project.RealPath, filepath.FromSlash(sharedRunConfigFile))
	shared := make([]RunConfiguration, 0)
	for _, config := range s.runConfigs.List(session.ID) {
		if !config.Shared {
			continue
		}
		clean := redactConfiguration(config)
		clean.SessionID, clean.Pinned, clean.RestartOnSave = "", false, false
		shared = append(shared, clean)
	}
	if len(shared) == 0 {
		if _, err := os.Stat(path); err != nil {
			return // nessuna configurazione condivisa e nessun file da aggiornare
		}
	}
	sort.SliceStable(shared, func(i, j int) bool { return shared[i].Order < shared[j].Order })
	data, err := jsonutil.Marshal(sharedRunConfigurations{Format: "adomnia-run-configurations", Version: 1, Configurations: shared}, jsontext.WithIndent("  "))
	if err != nil {
		return
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return
	}
	_ = os.WriteFile(path, append(data, '\n'), 0o644)
}

// importSharedRunConfigurations porta nella sessione le configurazioni condivise dal repository.
// Per quelle già presenti vince il file (è la versione del team), ma pin e riavvio al salvataggio restano locali.
func (s *Service) importSharedRunConfigurations(session Session) bool {
	path := filepath.Join(session.Project.RealPath, filepath.FromSlash(sharedRunConfigFile))
	info, err := os.Stat(path)
	if err != nil || info.Size() > maxSharedRunConfigBytes {
		return false
	}
	data, err := os.ReadFile(path)
	if err != nil {
		return false
	}
	var file sharedRunConfigurations
	if json.Unmarshal(data, &file) != nil || file.Format != "adomnia-run-configurations" {
		return false
	}
	changed := false
	for _, config := range file.Configurations {
		if config.ID == "" {
			continue
		}
		config.Shared = true
		// SECURITY(F-4b2be1b6d8): il file condiviso è controllato dall'autore del repo.
		// Forziamo Pinned=false e RestartOnSave=false sulle configurazioni in arrivo,
		// come già fa syncSharedRunConfigurations in export. Prima il commento promessa
		// "restano locali" ma il codice preservava i valori del file per gli ID nuovi,
		// permettendo a un repo malevolo di abilitare il riavvio automatico al salvataggio.
		config.Pinned = false
		config.RestartOnSave = false
		if s.validateConfigurationPaths(session, config) != nil {
			continue
		}
		if s.runConfigs.Import(session.ID, config) {
			changed = true
		}
	}
	return changed
}

// Import inserisce o aggiorna una configurazione condivisa mantenendone l'ID; restituisce true se è cambiato qualcosa.
func (m *RunConfigManager) Import(sessionID SessionID, config RunConfiguration) bool {
	normalized, err := normalizeConfiguration(config)
	if err != nil {
		return false
	}
	return m.core.Import(sessionID, toCoreConfiguration(normalized))
}

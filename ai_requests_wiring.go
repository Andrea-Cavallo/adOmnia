package main

import (
	"context"
	"encoding/json/v2"
	"errors"
	"strings"

	"github.com/Andrea-Cavallo/adOmnia/internal/ai/requests"
	"github.com/Andrea-Cavallo/adOmnia/internal/storage"
	"github.com/Andrea-Cavallo/adOmnia/internal/vault"
)

// desktopEnvVariable mirrors one variable of the frontend environments store
// persisted in bbolt under environments/all (frontend/src/stores/environments.ts).
type desktopEnvVariable struct {
	Key     string `json:"key"`
	Value   string `json:"value"`
	Enabled bool   `json:"enabled"`
	Type    string `json:"type"`
}

// desktopEnvironment mirrors the frontend Environment record.
type desktopEnvironment struct {
	ID        string               `json:"id"`
	Name      string               `json:"name"`
	Private   bool                 `json:"private"`
	Variables []desktopEnvVariable `json:"variables"`
}

// desktopEnvironmentsFile is the persisted environments/all payload.
type desktopEnvironmentsFile struct {
	Environments []desktopEnvironment `json:"environments"`
	ActiveEnvID  string               `json:"activeEnvId"`
}

// loadDesktopEnvironments reads the shared environment state from bbolt. The
// frontend owns this store; Go only reads it to resolve AI request templates
// server-side, the same values the send path resolves in the renderer.
func loadDesktopEnvironments() (desktopEnvironmentsFile, error) {
	var file desktopEnvironmentsFile
	raw, err := storage.Get("environments", "all")
	if err != nil {
		return file, err
	}
	if len(raw) == 0 {
		return file, nil
	}
	if err := json.Unmarshal(raw, &file); err != nil {
		return file, errors.New("could not read the saved environments")
	}
	return file, nil
}

// selectDesktopEnvironment picks the requested environment, falling back to
// the active one. An empty selection is not an error: requests without
// variables still run.
func selectDesktopEnvironment(file desktopEnvironmentsFile, id string) (*desktopEnvironment, error) {
	wanted := strings.TrimSpace(id)
	if wanted == "" {
		wanted = strings.TrimSpace(file.ActiveEnvID)
	}
	if wanted == "" {
		return nil, nil
	}
	for i := range file.Environments {
		if file.Environments[i].ID == wanted {
			return &file.Environments[i], nil
		}
	}
	return nil, errors.New("the selected environment no longer exists")
}

// isSecretEnvValue reports whether a variable value must be resolved as a
// secret instead of travelling as a plain template value: vault references,
// external secret-manager markers and variables the user marked as secret.
func isSecretEnvValue(variable desktopEnvVariable) bool {
	value := strings.TrimSpace(variable.Value)
	if strings.HasPrefix(value, "vault:") {
		return true
	}
	if strings.Contains(value, "{{adomniaRef:") {
		return true
	}
	return variable.Type == "secret"
}

// resolveDesktopEnvSecrets resolves one secret-bearing variable value. Vault
// references decrypt inside Go through the unlocked vault; adomniaRef markers
// resolve through the external secret-manager providers.
func resolveDesktopEnvSecrets(ctx context.Context, secrets *SecretsService, workspaceID string, variable desktopEnvVariable) (string, error) {
	value := strings.TrimSpace(variable.Value)
	if after, ok := strings.CutPrefix(value, "vault:"); ok {
		plaintext, err := vault.DecryptForServer(strings.TrimSpace(after))
		if err != nil {
			return "", err
		}
		return plaintext, nil
	}
	if strings.Contains(value, "{{adomniaRef:") {
		if secrets == nil {
			return "", errors.New("no secret provider is configured")
		}
		resolved, err := secrets.ResolveSecretMarkers(workspaceID, value)
		if err != nil {
			return "", errors.New("a secret reference could not be resolved")
		}
		return resolved, nil
	}
	// A variable marked secret with a literal value: used as-is, redacted everywhere.
	return variable.Value, nil
}

// newWiredAIRequests constructs the saved AI requests facade and wires the
// server-side resolvers the execution path requires. Environment values and
// secrets stay in Go: the renderer only ever supplies workspace and
// environment identifiers.
func newWiredAIRequests(secrets *SecretsService) *AIRequests {
	svc := NewAIRequests()
	svc.resolveEnvironment = func(ctx context.Context, target requests.ResolutionTarget) (map[string]string, error) {
		file, err := loadDesktopEnvironments()
		if err != nil {
			return nil, err
		}
		env, err := selectDesktopEnvironment(file, target.EnvironmentID)
		if err != nil || env == nil {
			return map[string]string{}, err
		}
		values := map[string]string{}
		for _, variable := range env.Variables {
			if !variable.Enabled || strings.TrimSpace(variable.Key) == "" || isSecretEnvValue(variable) {
				continue
			}
			values[strings.TrimSpace(variable.Key)] = variable.Value
		}
		return values, nil
	}
	svc.resolveSecrets = func(ctx context.Context, target requests.ResolutionTarget) (map[string]string, error) {
		file, err := loadDesktopEnvironments()
		if err != nil {
			return nil, err
		}
		env, err := selectDesktopEnvironment(file, target.EnvironmentID)
		if err != nil || env == nil {
			return map[string]string{}, err
		}
		resolved := map[string]string{}
		for _, variable := range env.Variables {
			if !variable.Enabled || strings.TrimSpace(variable.Key) == "" || !isSecretEnvValue(variable) {
				continue
			}
			value, err := resolveDesktopEnvSecrets(ctx, secrets, target.WorkspaceID, variable)
			if err != nil {
				return nil, err
			}
			resolved[strings.TrimSpace(variable.Key)] = value
		}
		return resolved, nil
	}
	return svc
}

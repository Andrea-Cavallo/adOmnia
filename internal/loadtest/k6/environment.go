package k6

import (
	"errors"
	"fmt"
	"strings"
)

const (
	maxProcessEnvironmentEntries = 128
	maxProcessEnvironmentValue   = 32 * 1024
)

func validateProcessEnvironment(entries []string) ([]string, error) {
	if len(entries) > maxProcessEnvironmentEntries {
		return nil, fmt.Errorf("k6 environment exceeds %d entries", maxProcessEnvironmentEntries)
	}
	clean := make([]string, 0, len(entries))
	seen := make(map[string]bool, len(entries))
	for _, entry := range entries {
		if strings.ContainsRune(entry, '\x00') {
			return nil, errors.New("k6 environment contains a NUL byte")
		}
		name, value, found := strings.Cut(entry, "=")
		if !found || !variableName.MatchString(name) {
			return nil, fmt.Errorf("invalid k6 environment variable name %q", name)
		}
		canonical := strings.ToUpper(name)
		if seen[canonical] {
			return nil, fmt.Errorf("duplicate k6 environment variable %q", name)
		}
		seen[canonical] = true
		if len(value) > maxProcessEnvironmentValue {
			return nil, fmt.Errorf("k6 environment value for %s exceeds 32 KiB", name)
		}
		if canonical == "K6_NO_USAGE_REPORT" && value != "true" {
			return nil, errors.New("K6_NO_USAGE_REPORT must remain true")
		}
		if canonical == "K6_WEB_DASHBOARD_EXPORT" && value != reportFileName {
			return nil, errors.New("K6_WEB_DASHBOARD_EXPORT must stay inside the run directory")
		}
		clean = append(clean, entry)
	}
	return clean, nil
}

func validateProcessSecrets(secrets []string) error {
	if len(secrets) > maxProcessEnvironmentEntries {
		return fmt.Errorf("k6 secrets exceed %d entries", maxProcessEnvironmentEntries)
	}
	for index, secret := range secrets {
		if strings.ContainsRune(secret, '\x00') {
			return fmt.Errorf("k6 secret %d contains a NUL byte", index)
		}
		if len(secret) > maxProcessEnvironmentValue {
			return fmt.Errorf("k6 secret %d exceeds 32 KiB", index)
		}
	}
	return nil
}

func hasEnvironmentEntry(entries []string, name string) bool {
	for _, entry := range entries {
		candidate, _, _ := strings.Cut(entry, "=")
		if strings.EqualFold(candidate, name) {
			return true
		}
	}
	return false
}

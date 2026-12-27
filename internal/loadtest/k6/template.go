package k6

import "strings"

const vaultTemplatePrefix = "vault:"

// templateVariableKey normalizes a template key before looking up its plan variable.
// Adapters resolve adOmnia's adomniaRef markers before constructing a Plan; vault-prefixed
// keys retain the load-test contract for linked variables.
func templateVariableKey(raw string) string {
	key := strings.TrimSpace(raw)
	if strings.HasPrefix(key, vaultTemplatePrefix) {
		return strings.TrimSpace(key[len(vaultTemplatePrefix):])
	}
	return key
}

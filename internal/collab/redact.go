package collab

import (
	jsonv1 "encoding/json"
	"encoding/json/v2"
	"strconv"
	"strings"

	"github.com/Andrea-Cavallo/adOmnia/internal/jsonutil"
)

const redactedValue = "***REDACTED***"

// secretKeyTokens elenca i nomi di campo sensibili, confrontati dopo la
// normalizzazione (minuscole e senza separatori), così apiKey / api_key / api-key
// e le forme camelCase (clientSecret, accessToken) corrispondono tutte.
var secretKeyTokens = []string{
	"authorization", "token", "secret", "password", "passwd", "passphrase",
	"apikey", "clientsecret", "privatekey", "accesskey", "signingkey",
	"credential", "cookie", "setcookie",
}

// matchesSecretKey dice se una chiave nomina un segreto. La chiave viene
// normalizzata (minuscole, via separatori) prima del confronto per non perdere
// le forme camelCase o snake_case.
func matchesSecretKey(key string) bool {
	normalized := strings.NewReplacer("_", "", "-", "", " ", "", ".", "").Replace(strings.ToLower(key))
	for _, token := range secretKeyTokens {
		if strings.Contains(normalized, token) {
			return true
		}
	}
	return false
}

// Redact rimuove i segreti da un payload JSON prima che lasci l'host.
// Copre: campi con nome sensibile, righe {key|name, value} con chiave sensibile,
// variabili marcate secret (secret:true o type:"secret") e riferimenti `vault:`.
// Restituisce i path redatti per la preview.
func Redact(data jsonv1.RawMessage) (jsonv1.RawMessage, []string, error) {
	var root any
	if err := json.Unmarshal(data, &root); err != nil {
		return nil, nil, err
	}
	var paths []string
	root = redactValue(root, "", "$", &paths)
	out, err := jsonutil.Marshal(root)
	return out, paths, err
}

func redactValue(value any, key, path string, paths *[]string) any {
	switch v := value.(type) {
	case string:
		if v == "" {
			return v
		}
		if matchesSecretKey(key) || strings.HasPrefix(v, "vault:") {
			*paths = append(*paths, path)
			return redactedValue
		}
		return v
	case []any:
		for i := range v {
			v[i] = redactValue(v[i], key, path+"["+strconv.Itoa(i)+"]", paths)
		}
		return v
	case map[string]any:
		if matchesSecretKey(key) {
			*paths = append(*paths, path)
			return redactedValue
		}
		if isSecretRow(v) {
			if value, ok := v["value"]; ok && value != redactedValue {
				// Redact whatever the value is, not only plain strings: a
				// non-string scalar under a secret key must not pass through.
				v["value"] = redactedValue
				*paths = append(*paths, path+"."+rowName(v))
			}
		}
		for k, child := range v {
			if k == "value" && v["value"] == redactedValue {
				continue
			}
			v[k] = redactValue(child, k, path+"."+k, paths)
		}
		return v
	default:
		if matchesSecretKey(key) {
			// A boolean secret flag marks its row; it is metadata, not the secret value.
			if key == "secret" {
				if _, ok := value.(bool); ok {
					return value
				}
			}
			*paths = append(*paths, path)
			return redactedValue
		}
		return value
	}
}

func isSecretRow(row map[string]any) bool {
	if row["secret"] == true || row["type"] == "secret" {
		return true
	}
	return matchesSecretKey(rowName(row))
}

func rowName(row map[string]any) string {
	for _, k := range []string{"key", "name"} {
		if s, ok := row[k].(string); ok && s != "" {
			return s
		}
	}
	return ""
}

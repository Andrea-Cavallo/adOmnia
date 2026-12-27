package k6

import (
	"crypto/sha256"
	"fmt"
	"strings"
)

type literalAuthSecret struct {
	field string
	value string
}

// literalAuthSecrets returns sensitive values with literal text that would otherwise be
// written directly into JavaScript. Pure template values keep the reference resolution path.
func (r Request) literalAuthSecrets() []literalAuthSecret {
	cfg := r.Auth
	var secrets []literalAuthSecret
	add := func(field, value string) {
		if hasLiteralAuthText(value) {
			secrets = append(secrets, literalAuthSecret{field: field, value: value})
		}
	}
	switch strings.ToLower(strings.TrimSpace(cfg.Type)) {
	case "bearer":
		add("TOKEN", cfg.Token)
	case "basic", "digest":
		add("PASSWORD", cfg.Password)
	case "apikey":
		add("KEY_VALUE", cfg.KeyValue)
	case "oauth2":
		add("TOKEN", cfg.Token)
		add("OAUTH2_SECRET", cfg.OAuth2Secret)
		if strings.EqualFold(strings.TrimSpace(cfg.OAuth2GrantType), "password") {
			add("OAUTH2_PASSWORD", cfg.OAuth2Password)
		}
	}
	return secrets
}

func hasLiteralAuthText(value string) bool {
	for {
		start := strings.Index(value, "{{")
		if start < 0 {
			return value != ""
		}
		if start > 0 {
			return true
		}
		end := strings.Index(value[2:], "}}")
		if end < 0 {
			return true
		}
		value = value[end+4:]
	}
}

func (r Request) authSecretKey(field string) string {
	key := sha256.Sum256([]byte(r.ID + "\x00" + field))
	return fmt.Sprintf("ADOMNIA_AUTH_%X_%s", key[:8], field)
}

// protectLiteralAuthSecrets replaces literal values with references to secret runtime
// variables. The returned variables carry the original values for the runner, not for export.
func (r Request) protectLiteralAuthSecrets() (Request, []Variable) {
	secrets := r.literalAuthSecrets()
	if len(secrets) == 0 {
		return r, nil
	}
	variables := make([]Variable, 0, len(secrets))
	for _, secret := range secrets {
		name := r.authSecretKey(secret.field)
		replacement := "{{" + name + "}}"
		replaced := true
		switch secret.field {
		case "TOKEN":
			r.Auth.Token = replacement
		case "PASSWORD":
			r.Auth.Password = replacement
		case "KEY_VALUE":
			r.Auth.KeyValue = replacement
		case "OAUTH2_SECRET":
			r.Auth.OAuth2Secret = replacement
		case "OAUTH2_PASSWORD":
			r.Auth.OAuth2Password = replacement
		default:
			replaced = false
		}
		if replaced {
			variables = append(variables, Variable{Name: name, Value: secret.value, Secret: true})
		}
	}
	return r, variables
}

package loadtest

import (
	"errors"
	"regexp"
	"strconv"
	"strings"

	k6 "github.com/Andrea-Cavallo/adOmnia/internal/loadtest/k6"
	"github.com/Andrea-Cavallo/adOmnia/internal/secrets"
)

var (
	k6LinkedMarkerPattern  = regexp.MustCompile(`\{\{adomniaRef:[A-Za-z0-9_-]+\}\}`)
	k6TemplatePattern      = regexp.MustCompile(`\{\{[^{}]*\}\}`)
	k6SensitiveBodyPattern = regexp.MustCompile(`(?i)["']?(?:password|passwd|passphrase|token|secret|api[-_]?key|authorization|cookie|access[-_]?key|private[-_]?key)["']?\s*[:=]`)
)

func validateK6Dataset(rows []map[string]string) error {
	for _, row := range rows {
		for key, value := range row {
			if strings.Contains(key, "{{adomniaRef:") || strings.Contains(value, "{{adomniaRef:") || isK6LinkedValue(key) || isK6LinkedValue(value) {
				// k6 data rows are literal JavaScript values. There is no per-cell
				// secret channel in k6.Plan, so silently inlining or sending a marker
				// would both be unsafe.
				return errors.New("dataset contains linked secret references; use a non-secret dataset for k6 export")
			}
		}
	}
	return nil
}

func isK6LinkedValue(value string) bool {
	trimmed := strings.TrimSpace(value)
	return secrets.ContainsMarker(value) || strings.HasPrefix(trimmed, "vault:") || strings.Contains(value, "{{vault:")
}

func k6SensitiveName(name string) bool {
	normalized := strings.NewReplacer("_", "", "-", "", " ", "", ".", "").Replace(strings.ToLower(strings.TrimSpace(name)))
	for _, token := range []string{
		"authorization", "token", "secret", "password", "passwd", "passphrase",
		"apikey", "clientsecret", "privatekey", "accesskey", "signingkey",
		"credential", "cookie", "setcookie",
	} {
		if strings.Contains(normalized, token) {
			return true
		}
	}
	return false
}

func k6SensitiveBody(body string) bool {
	return k6SensitiveBodyPattern.MatchString(body)
}

// protectK6Text keeps templates intact, replaces linked markers with generated
// environment-backed variables, and moves sensitive literal values out of script
// literals. The generated variable retains the value for a future runner; k6's
// generator decides whether ordinary secrets may be inlined, while Linked always wins.
func (b *k6Adapter) protectK6Text(value string, sensitive bool) (string, error) {
	if value == "" {
		return "", nil
	}
	if err := validateK6LinkedMarkers(value); err != nil {
		return "", err
	}
	if sensitive && k6HasLiteralText(value) {
		return b.k6SecretReference(value, isK6LinkedValue(value))
	}
	if isK6LinkedValue(value) && !strings.Contains(value, "{{") {
		return b.k6SecretReference(value, true)
	}
	return b.externalizeK6Markers(value)
}

func k6HasLiteralText(value string) bool {
	remainder := k6TemplatePattern.ReplaceAllString(value, "")
	return strings.TrimSpace(remainder) != "" || strings.Contains(remainder, "{{") || strings.Contains(remainder, "}}")
}

func validateK6LinkedMarkers(value string) error {
	if !strings.Contains(value, "{{adomniaRef:") {
		return nil
	}
	matches := k6LinkedMarkerPattern.FindAllStringIndex(value, -1)
	if len(matches) == 0 {
		return errors.New("invalid linked secret marker")
	}
	last := 0
	for _, match := range matches {
		if strings.Contains(value[last:match[0]], "{{adomniaRef:") {
			return errors.New("invalid linked secret marker")
		}
		if _, err := secrets.DecodeMarker(value[match[0]:match[1]]); err != nil {
			return errors.New("invalid linked secret marker")
		}
		last = match[1]
	}
	if strings.Contains(value[last:], "{{adomniaRef:") {
		return errors.New("invalid linked secret marker")
	}
	return nil
}

func (b *k6Adapter) externalizeK6Markers(value string) (string, error) {
	if !strings.Contains(value, "{{adomniaRef:") {
		return value, nil
	}
	if err := validateK6LinkedMarkers(value); err != nil {
		return "", err
	}
	matches := k6LinkedMarkerPattern.FindAllStringIndex(value, -1)
	if len(matches) == 0 {
		return "", errors.New("invalid linked secret marker")
	}
	var out strings.Builder
	last := 0
	for _, match := range matches {
		marker := value[match[0]:match[1]]
		if _, err := secrets.DecodeMarker(marker); err != nil {
			return "", errors.New("invalid linked secret marker")
		}
		replacement, err := b.k6SecretReference(marker, true)
		if err != nil {
			return "", err
		}
		out.WriteString(value[last:match[0]])
		out.WriteString(replacement)
		last = match[1]
	}
	out.WriteString(value[last:])
	result := out.String()
	if strings.Contains(result, "{{adomniaRef:") {
		return "", errors.New("invalid linked secret marker")
	}
	return result, nil
}

func (b *k6Adapter) k6SecretReference(value string, linked bool) (string, error) {
	if err := validateK6LinkedMarkers(value); err != nil {
		return "", err
	}
	name := b.secretVariableName(value, linked)
	variable := k6.Variable{Name: name, Value: value, Secret: true, Linked: linked}
	if index, ok := b.variables[name]; ok {
		existing := b.plan.Variables[index]
		if existing.Value != value || existing.Secret != variable.Secret || existing.Linked != linked {
			return "", errors.New("conflicting generated k6 secret variable")
		}
	} else {
		b.setVariable(variable)
	}
	return "{{" + name + "}}", nil
}

// secretVariableName gives each distinct secret a sequential name. A name
// derived from the value (a hash prefix) would let anyone who sees the
// generated script test password guesses offline.
func (b *k6Adapter) secretVariableName(value string, linked bool) string {
	key := secretNameKey{value: value, linked: linked}
	if name, ok := b.secretNames[key]; ok {
		return name
	}
	prefix := "ADOMNIA_LITERAL_"
	if linked {
		prefix = "ADOMNIA_LINKED_"
	}
	name := prefix + strconv.Itoa(len(b.secretNames)+1)
	b.secretNames[key] = name
	return name
}

type secretNameKey struct {
	value  string
	linked bool
}

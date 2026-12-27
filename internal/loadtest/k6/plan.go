package k6

import (
	"crypto/sha256"
	"fmt"
	"maps"
	"slices"
	"strings"
)

// Pair is a request key and value, used for path parameters, query parameters and headers.
type Pair struct {
	Key   string
	Value string
}

// FormField is one URL-encoded or multipart form field.
type FormField struct {
	Key    string
	Value  string
	IsFile bool
}

// Request is the request data needed by the k6 generator, independent of adOmnia's storage model.
type Request struct {
	ID         string
	Name       string
	Type       string
	Method     string
	URL        string
	PathParams []Pair
	Query      []Pair
	Headers    []Pair
	BodyType   string
	Body       string
	Form       []FormField
	Auth       AuthConfig
	TimeoutMs  int
	VerifyTLS  bool
	HasScripts bool
	Redirects  *int
	Variables  []Variable
}

// Variable is a template variable available to a load-test plan.
type Variable struct {
	Name   string
	Value  string
	Secret bool
	// Linked marks a secret-manager-backed value that must stay outside generated files,
	// even when Options.InlineSecrets is true.
	Linked bool
}

// Plan is the complete, storage-independent input to k6 script generation.
type Plan struct {
	Test       LoadTest
	Collection string
	Requests   map[string]Request
	Variables  []Variable
	Data       []map[string]string
	DataError  string
}

// Options controls optional k6 export behavior.
type Options struct {
	SeparateData bool
	// InlineSecrets explicitly allows ordinary secret values in generated files.
	// Linked secrets remain external regardless of this setting.
	InlineSecrets bool
}

func protectPlanLiteralAuthSecrets(plan Plan) Plan {
	requests := maps.Clone(plan.Requests)
	variables := slices.Clone(plan.Variables)
	for id, request := range requests {
		protected, secrets := request.protectLiteralAuthSecrets()
		requests[id] = protected
		variables = append(variables, secrets...)
	}
	plan.Requests = requests
	plan.Variables = variables
	return plan
}

func (r Request) secretKey(index int) string {
	key := sha256.Sum256([]byte(r.ID))
	return fmt.Sprintf("ADOMNIA_REQUEST_%X_%d", key[:8], index+1)
}

// RuntimeVariables returns the variables a runner must pass to k6, including request-local
// and literal-auth secrets under generated ADOMNIA_REQUEST and ADOMNIA_AUTH names. Secret
// values must stay out of logs and exported files.
func (p Plan) RuntimeVariables() []Variable {
	vars := slices.Clone(p.Variables)
	if len(p.Test.Scenarios) == 0 {
		return vars
	}
	seen := map[string]bool{}
	for _, step := range p.Test.Scenarios[0].Steps {
		if seen[step.RequestID] {
			continue
		}
		seen[step.RequestID] = true
		request := p.Requests[step.RequestID]
		for index, variable := range request.Variables {
			if variable.Secret {
				vars = append(vars, Variable{Name: request.secretKey(index), Value: variable.Value, Secret: true, Linked: variable.Linked})
			}
		}
		for _, secret := range request.literalAuthSecrets() {
			vars = append(vars, Variable{Name: request.authSecretKey(secret.field), Value: secret.value, Secret: true})
		}
	}
	return vars
}

// RequestTarget resolves templates and path parameters for target validation. The result can
// contain secret values, so callers must not log it or include it in error messages.
func (p Plan) RequestTarget(r Request) string {
	values := map[string]string{}
	for _, variable := range p.Variables {
		values[variable.Name] = variable.Value
	}
	resolve := func(text string) string {
		for range 10 {
			next := templateName.ReplaceAllStringFunc(text, func(token string) string {
				if value, ok := values[templateVariableKey(token[2:len(token)-2])]; ok {
					return value
				}
				return token
			})
			if text == next {
				break
			}
			text = next
		}
		return text
	}
	for _, variable := range r.Variables {
		values[variable.Name] = resolve(variable.Value)
	}
	parts := pathParts(r.URL, r.PathParams, resolve, func(value string) string {
		return escapePathParamValue(resolve(value))
	})
	return strings.Join(parts, "")
}

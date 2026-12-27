package requests

import (
	"fmt"
	"strings"

	"github.com/Andrea-Cavallo/adOmnia/internal/ai/connections"
	"github.com/Andrea-Cavallo/adOmnia/internal/requestcontract"
)

// isConnectionHeader reports whether name is owned by the connection. Keep
// this decision in one switch so validation and execution cannot drift apart.
func isConnectionHeader(name string) bool {
	switch strings.ToLower(strings.TrimSpace(name)) {
	case "authorization", "x-api-key", "http-referer", "x-title":
		return true
	}
	return false
}

// resolutionValues builds the template scope of one completion: the request's
// enabled saved variables, overlaid with environment values, overlaid with
// environment secrets (secrets win and stay on the redaction list).
func resolutionValues(req SavedRequest, env ResolutionScope) map[string]string {
	values := map[string]string{}
	for _, variable := range req.Variables {
		if variable.Enabled && strings.TrimSpace(variable.Key) != "" {
			values[strings.TrimSpace(variable.Key)] = variable.Value
		}
	}
	for key, value := range env.Values {
		if key = strings.TrimSpace(key); key != "" {
			values[key] = value
		}
	}
	for key, value := range env.Secrets {
		if key = strings.TrimSpace(key); key != "" {
			values[key] = value
		}
	}
	return values
}

// secretValues returns the non-empty environment secret values that must be
// redacted from everything the completion produces.
func secretValues(env ResolutionScope) []string {
	var secrets []string
	for _, value := range env.Secrets {
		if strings.TrimSpace(value) != "" {
			secrets = append(secrets, value)
		}
	}
	return secrets
}

// resolveTemplates substitutes the {{variable}} references of a request's
// templated fields (model, system prompt, message text, header names and
// values) against the saved variables overlaid with the execution environment.
// A reference no value resolves to is an error, like the headless request
// runner treats unresolved variables, instead of sending the raw placeholder
// to the provider. Tool arguments are rejected before this stage.
func resolveTemplates(req SavedRequest, env ResolutionScope) (SavedRequest, error) {
	values := resolutionValues(req, env)
	resolved := req
	var err error
	if resolved.Model, err = resolveField("model", req.Model, values); err != nil {
		return SavedRequest{}, err
	}
	if resolved.System, err = resolveField("system prompt", req.System, values); err != nil {
		return SavedRequest{}, err
	}
	if req.Messages != nil {
		resolved.Messages = make([]connections.Message, len(req.Messages))
	}
	for i, message := range req.Messages {
		resolved.Messages[i] = message
		if message.Blocks != nil {
			resolved.Messages[i].Blocks = make([]connections.Block, len(message.Blocks))
		}
		for j, block := range message.Blocks {
			resolved.Messages[i].Blocks[j] = block
			if block.Text == "" {
				continue
			}
			text, err := resolveField(fmt.Sprintf("message %d", i+1), block.Text, values)
			if err != nil {
				return SavedRequest{}, err
			}
			resolved.Messages[i].Blocks[j].Text = text
		}
	}
	if req.Headers != nil {
		resolved.Headers = make([]connections.Header, len(req.Headers))
	}
	for i, header := range req.Headers {
		resolved.Headers[i] = header
		if !header.Enabled {
			continue
		}
		if resolved.Headers[i].Key, err = resolveField("header name", header.Key, values); err != nil {
			return SavedRequest{}, err
		}
		if resolved.Headers[i].Value, err = resolveField(fmt.Sprintf("header %d", i+1), header.Value, values); err != nil {
			return SavedRequest{}, err
		}
	}
	return resolved, nil
}

// resolveField substitutes one templated field and rejects leftover references.
func resolveField(field, raw string, values map[string]string) (string, error) {
	resolved := requestcontract.SubstituteVars(raw, values)
	if strings.Contains(resolved, "{{") {
		return "", fmt.Errorf("unresolved variable in the %s; define it in the request variables or the environment", field)
	}
	return resolved, nil
}

// redactText replaces literal, JSON-escaped and URL-escaped secret occurrences
// in one pass, longest first, without rescanning replacement text.
func redactText(message string, secrets []string) string {
	return connections.RedactKeys(message, secrets)
}

// redactCompletion scrubs every string field of a completion, so a provider
// echoing the connection key or an environment secret back in its answer cannot
// leak it through blocks, text, identifiers or model names.
func redactCompletion(completion Completion, secrets []string) Completion {
	if len(secrets) == 0 {
		return completion
	}
	completion.Text = redactText(completion.Text, secrets)
	completion.Model = redactText(completion.Model, secrets)
	completion.Stop = redactText(completion.Stop, secrets)
	completion.RawStop = redactText(completion.RawStop, secrets)
	completion.ConnectionID = redactText(completion.ConnectionID, secrets)
	if completion.Blocks != nil {
		blocks := completion.Blocks
		completion.Blocks = make([]connections.Block, len(blocks))
		for i, block := range blocks {
			block.MediaType = redactText(block.MediaType, secrets)
			block.Type = redactText(block.Type, secrets)
			block.Text = redactText(block.Text, secrets)
			block.ID = redactText(block.ID, secrets)
			block.Name = redactText(block.Name, secrets)
			block.Input = redactText(block.Input, secrets)
			block.Signature = redactText(block.Signature, secrets)
			block.Data = redactText(block.Data, secrets)
			completion.Blocks[i] = block
		}
	}
	return completion
}

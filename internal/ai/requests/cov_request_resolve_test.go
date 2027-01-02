package requests

import (
	"strings"
	"testing"

	"github.com/Andrea-Cavallo/adOmnia/internal/ai/connections"
)

func TestCovRequestResolveTemplatesReportsEachTemplatedField(t *testing.T) {
	tests := []struct {
		name string
		req  SavedRequest
		want string
	}{
		{
			name: "model",
			req:  SavedRequest{Model: "{{missing}}"},
			want: "unresolved variable in the model",
		},
		{
			name: "system prompt",
			req:  SavedRequest{System: "{{missing}}"},
			want: "unresolved variable in the system prompt",
		},
		{
			name: "message text",
			req: SavedRequest{Messages: []connections.Message{{
				Role:   "user",
				Blocks: []connections.Block{{Type: connections.BlockText, Text: "{{missing}}"}},
			}}},
			want: "unresolved variable in the message 1",
		},
		{
			name: "header name",
			req: SavedRequest{Headers: []connections.Header{{
				Key: "{{missing}}", Value: "value", Enabled: true,
			}}},
			want: "unresolved variable in the header name",
		},
		{
			name: "header value",
			req: SavedRequest{Headers: []connections.Header{{
				Key: "X-Test", Value: "{{missing}}", Enabled: true,
			}}},
			want: "unresolved variable in the header 1",
		},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			if _, err := resolveTemplates(test.req, ResolutionScope{}); err == nil || !strings.Contains(err.Error(), test.want) {
				t.Fatalf("error = %v, want it to contain %q", err, test.want)
			}
		})
	}
}

func TestCovRequestResolveTemplatesOverlaysValuesAndCopiesInput(t *testing.T) {
	req := SavedRequest{
		Model:  "{{model}}",
		System: "{{system}}",
		Messages: []connections.Message{{
			Role: "user",
			Blocks: []connections.Block{
				{Type: connections.BlockImage, Data: "aW1hZ2U="},
				{Type: connections.BlockText, Text: "Hello {{name}}"},
			},
		}},
		Headers: []connections.Header{
			{Key: "{{header}}", Value: "{{value}}/{{name}}", Enabled: true},
			{Key: "{{missing}}", Value: "{{missing}}", Enabled: false},
		},
		Variables: []Variable{
			{Key: " model ", Value: "saved-model", Enabled: true},
			{Key: "name", Value: "saved-name", Enabled: true},
			{Key: "disabled", Value: "not-used", Enabled: false},
			{Key: " ", Value: "not-used", Enabled: true},
		},
	}
	env := ResolutionScope{
		Values: map[string]string{
			"model":  "environment-model",
			"system": "environment-system",
			"name":   "environment-name",
			"header": "X-Environment",
			"value":  "environment-value",
		},
		Secrets: map[string]string{"name": "secret-name"},
	}

	resolved, err := resolveTemplates(req, env)
	if err != nil {
		t.Fatalf("resolveTemplates: %v", err)
	}
	if resolved.Model != "environment-model" || resolved.System != "environment-system" {
		t.Errorf("resolved model/system = %q/%q", resolved.Model, resolved.System)
	}
	if got := resolved.Messages[0].Blocks[1].Text; got != "Hello secret-name" {
		t.Errorf("resolved message = %q, want secret overlay", got)
	}
	if got := resolved.Headers[0]; got.Key != "X-Environment" || got.Value != "environment-value/secret-name" {
		t.Errorf("resolved header = %+v", got)
	}
	if got := resolved.Headers[1]; got.Key != "{{missing}}" || got.Value != "{{missing}}" {
		t.Errorf("disabled header changed: %+v", got)
	}
	if req.Model != "{{model}}" || req.Messages[0].Blocks[1].Text != "Hello {{name}}" || req.Headers[0].Key != "{{header}}" {
		t.Fatal("resolveTemplates mutated its input")
	}
	resolved.Messages[0].Blocks[1].Text = "changed"
	resolved.Headers[0].Value = "changed"
	if req.Messages[0].Blocks[1].Text != "Hello {{name}}" || req.Headers[0].Value != "{{value}}/{{name}}" {
		t.Fatal("resolved slices alias the input slices")
	}
}

func TestCovRequestResolveTemplatesPreservesNilAndEmptySlices(t *testing.T) {
	nilResolved, err := resolveTemplates(SavedRequest{}, ResolutionScope{})
	if err != nil {
		t.Fatal(err)
	}
	if nilResolved.Messages != nil || nilResolved.Headers != nil {
		t.Fatalf("nil slices became non-nil: %+v", nilResolved)
	}

	emptyResolved, err := resolveTemplates(SavedRequest{
		Messages: []connections.Message{},
		Headers:  []connections.Header{},
	}, ResolutionScope{})
	if err != nil {
		t.Fatal(err)
	}
	if emptyResolved.Messages == nil || emptyResolved.Headers == nil || len(emptyResolved.Messages) != 0 || len(emptyResolved.Headers) != 0 {
		t.Fatalf("empty slices were not preserved: %+v", emptyResolved)
	}
}

func TestCovRequestLengthErrorUsesRuneAndBlockBoundaries(t *testing.T) {
	tests := []struct {
		name string
		req  SavedRequest
		want string
	}{
		{
			name: "system cap counts runes",
			req:  SavedRequest{System: strings.Repeat("é", maxSystemChars+1)},
			want: "system prompt is longer than",
		},
		{
			name: "user text cap",
			req: SavedRequest{Messages: []connections.Message{{
				Role:   "user",
				Blocks: []connections.Block{{Type: connections.BlockText, Text: strings.Repeat("x", maxPromptChars+1)}},
			}}},
			want: "a message is longer than",
		},
		{
			name: "assistant text is not a prompt cap",
			req: SavedRequest{Messages: []connections.Message{{
				Role:   "assistant",
				Blocks: []connections.Block{{Type: connections.BlockText, Text: strings.Repeat("x", maxPromptChars+1)}},
			}}},
		},
		{
			name: "non text block is not a prompt cap",
			req: SavedRequest{Messages: []connections.Message{{
				Role:   "user",
				Blocks: []connections.Block{{Type: connections.BlockImage, Text: strings.Repeat("x", maxPromptChars+1)}},
			}}},
		},
		{
			name: "exact rune limits are accepted",
			req: SavedRequest{
				System: strings.Repeat("😀", maxSystemChars),
				Messages: []connections.Message{{
					Role:   "user",
					Blocks: []connections.Block{{Type: connections.BlockText, Text: strings.Repeat("é", maxPromptChars)}},
				}},
			},
		},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			got := lengthError(test.req)
			if test.want == "" && got != "" {
				t.Fatalf("lengthError = %q, want none", got)
			}
			if test.want != "" && !strings.Contains(got, test.want) {
				t.Fatalf("lengthError = %q, want it to contain %q", got, test.want)
			}
		})
	}
}

func TestCovRequestCompleteChecksLengthAfterTemplateExpansion(t *testing.T) {
	req := SavedRequest{
		Messages: []connections.Message{{
			Role:   "user",
			Blocks: []connections.Block{{Type: connections.BlockText, Text: "{{payload}}"}},
		}},
		Variables: []Variable{{
			Key: "payload", Value: strings.Repeat("x", maxPromptChars+1), Enabled: true,
		}},
	}
	runner := &Runner{}
	_, err := runner.Complete(t.Context(), req, ResolutionScope{})
	if err == nil || !strings.Contains(err.Error(), "a message is longer than") {
		t.Fatalf("error = %v, want post-resolution message cap", err)
	}
}

func TestCovRequestSecretValuesIgnoreBlankSecrets(t *testing.T) {
	secrets := secretValues(ResolutionScope{Secrets: map[string]string{
		"blank": " \t",
		"empty": "",
		"value": " secret ",
	}})
	if len(secrets) != 1 || secrets[0] != " secret " {
		t.Fatalf("secretValues = %q, want only the original non-blank value", secrets)
	}
}

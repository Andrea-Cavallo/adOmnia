package connections

import (
	"encoding/json/jsontext"
	"encoding/json/v2"
	"reflect"
	"strings"
	"testing"
)

func TestCovAIConnectionMetadataContract(t *testing.T) {
	want := Metadata{
		Limit: Limit,
		Kinds: []KindMetadata{
			{Kind: KindOpenRouter, Label: "OpenRouter", BaseURL: openRouterAPIBase, Provider: ProviderOpenAI, NeedsKey: true},
			{Kind: KindRouterAI, Label: "RouterAI", BaseURL: routerAIAPIBase, Provider: ProviderOpenAI, NeedsKey: true},
			{Kind: KindAnthropic, Label: "Anthropic", BaseURL: anthropicAPIBase, Provider: ProviderAnthropic, NeedsKey: true},
			{Kind: KindOpenAI, Label: "OpenAI", BaseURL: openAIAPIBase, Provider: ProviderOpenAI, NeedsKey: true},
			{Kind: KindCompatible, Label: "OpenAI-compatible", Provider: ProviderOpenAI, NeedsKey: false},
			{Kind: KindLocal, Label: "Local model", Provider: ProviderOpenAI, NeedsKey: false},
		},
	}
	if got := SupportedMetadata(); !reflect.DeepEqual(got, want) {
		t.Fatalf("SupportedMetadata() = %+v, want %+v", got, want)
	}

	for _, kind := range []string{KindOpenRouter, KindRouterAI, KindAnthropic, KindOpenAI, KindCompatible, KindLocal} {
		if !IsKnownKind(kind) {
			t.Errorf("IsKnownKind(%q) = false", kind)
		}
	}
	for _, kind := range []string{"", "OpenAI", "gemini"} {
		if IsKnownKind(kind) {
			t.Errorf("IsKnownKind(%q) = true", kind)
		}
		if BaseURLFor(kind) != "" {
			t.Errorf("BaseURLFor(%q) = %q, want empty", kind, BaseURLFor(kind))
		}
		if NeedsKey(kind) {
			t.Errorf("NeedsKey(%q) = true", kind)
		}
		if ProviderFor(kind) != ProviderOpenAI {
			t.Errorf("ProviderFor(%q) = %q", kind, ProviderFor(kind))
		}
	}
	if LabelFor("unknown") != "OpenAI-compatible" || BaseURLFor(KindCompatible) != "" || BaseURLFor(KindLocal) != "" {
		t.Fatal("compatible/local metadata defaults changed")
	}
}

func TestCovAIConnectionInputUnmarshalRejectsInvalidWireTypesAndClearsOldKey(t *testing.T) {
	input := ConnectionInput{ID: "old", Kind: KindOpenAI, Label: "old", BaseURL: "https://old.test", Key: "old-secret", Model: "old"}
	if err := json.Unmarshal([]byte(`{"kind":123}`), &input); err == nil {
		t.Fatal("invalid wire types must fail")
	}
	if err := json.Unmarshal([]byte(`{"id":"new","kind":"local","baseUrl":"http://127.0.0.1:1234/v1"}`), &input); err != nil {
		t.Fatal(err)
	}
	want := ConnectionInput{ID: "new", Kind: KindLocal, BaseURL: "http://127.0.0.1:1234/v1"}
	if !reflect.DeepEqual(input, want) {
		t.Fatalf("decoded input = %+v, want %+v", input, want)
	}
	if input.Key != "" {
		t.Fatal("reused input retained a stale credential")
	}
}

func TestCovAINormalizeBaseURLRejectsCredentialsAndMalformedEscapes(t *testing.T) {
	for _, tc := range []struct {
		name    string
		raw     string
		want    string
		wantErr string
	}{
		{name: "user info", raw: "https://user@example.test/v1", wantErr: "must not contain credentials"},
		{name: "user and password", raw: "https://user:pass@example.test/v1", wantErr: "must not contain credentials"},
		{name: "malformed escape", raw: "https://example.test/%zz", wantErr: "not an http or https URL"},
		{name: "chat completions suffix", raw: "https://example.test/v1/chat/completions", want: "https://example.test/v1"},
		{name: "models suffix and trailing slashes", raw: " https://example.test/v1/models/// ", want: "https://example.test/v1"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got, err := NormalizeBaseURL(tc.raw)
			if tc.wantErr != "" {
				if err == nil || !strings.Contains(err.Error(), tc.wantErr) {
					t.Fatalf("error = %v, want text %q", err, tc.wantErr)
				}
				return
			}
			if err != nil || got != tc.want {
				t.Fatalf("NormalizeBaseURL() = %q, %v; want %q", got, err, tc.want)
			}
		})
	}
}

func TestCovAIEndpointSeparatesQueryBeforeAppending(t *testing.T) {
	if got := Endpoint(" https://example.test/v1/?api-version=1 ", "/messages"); got != "https://example.test/v1/messages?api-version=1" {
		t.Fatalf("Endpoint() = %q", got)
	}
	if got := Endpoint("https://example.test/v1/messages?api-version=1", "/messages"); got != "https://example.test/v1/messages?api-version=1" {
		t.Fatalf("Endpoint() duplicated suffix: %q", got)
	}
}

func TestCovAIToolSchemaAcceptsNullAndEmptyObject(t *testing.T) {
	const emptyObjectSchema = `{"type":"object","properties":{}}`
	if got := string(ToolSchema(jsontext.Value(`null`))); got != emptyObjectSchema {
		t.Fatalf("null schema = %s", got)
	}
	if got := string(ToolSchema(jsontext.Value(`{}`))); got != `{"type":"object"}` {
		t.Fatalf("empty object schema = %s", got)
	}
	if got := string(InputObject("  {\"a\":1}\n")); got != `{"a":1}` {
		t.Fatalf("valid input was not trimmed: %q", got)
	}
}

func TestCovAIBlockBuilderDropsEmptyBlocksAndDefaultsToolUse(t *testing.T) {
	var builder blockBuilder
	builder.appendBlock(Block{Text: "missing type"})
	builder.appendBlock(Block{Type: BlockText, Text: "kept"})
	builder.appendBlock(Block{Type: BlockToolUse, Name: "lookup", Input: " \n"})

	blocks := builder.finish()
	if len(blocks) != 2 {
		t.Fatalf("blocks = %+v", blocks)
	}
	if blocks[0].Type != BlockText || blocks[0].Text != "kept" {
		t.Fatalf("first block = %+v", blocks[0])
	}
	if blocks[1].ID != "call_1" || blocks[1].Input != "{}" {
		t.Fatalf("tool defaults = %+v", blocks[1])
	}
}

func TestCovAIErrorMessageFallbackPrecedence(t *testing.T) {
	for _, tc := range []struct {
		name string
		body string
		want string
	}{
		{name: "string code without message", body: `{"error":{"code":"quota_exhausted"}}`, want: "quota_exhausted"},
		{name: "type wins over code", body: `{"error":{"type":"invalid","code":"fallback","message":"bad"}}`, want: "invalid: bad"},
		{name: "null error uses message", body: `{"error":null,"message":"fallback"}`, want: "fallback"},
		{name: "numeric error uses detail", body: `{"error":42,"detail":"detail fallback"}`, want: "detail fallback"},
		{name: "empty error object has no message", body: `{"error":{},"message":42}`, want: ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if got := ErrorMessage([]byte(tc.body)); got != tc.want {
				t.Fatalf("ErrorMessage() = %q, want %q", got, tc.want)
			}
		})
	}
}

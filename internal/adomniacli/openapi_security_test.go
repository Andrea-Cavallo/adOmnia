package adomniacli

import (
	"strings"
	"testing"
)

func TestSplitOpenAPIHeaderKeepsEqualsInValue(t *testing.T) {
	key, value, ok := splitOpenAPIHeader("Authorization: Bearer abc==")
	if !ok || key != "Authorization" || value != " Bearer abc==" {
		t.Fatalf("split = %q, %q, %v", key, value, ok)
	}
}

func TestOpenAPIMalformedFlagsDoNotEchoSecrets(t *testing.T) {
	base := openAPICLISpec("same", false)
	fixture := newOpenAPICLIFixture(t, base, base)
	for _, args := range [][]string{
		{"check", fixture.dir, "--workspace", fixture.root, "--spec", fixture.current, "--header", "malformed-secret"},
		{"check", fixture.dir, "--workspace", fixture.root, "--spec", fixture.current, "--var", "malformed-secret"},
	} {
		code, _, stderr := runOpenAPICLIForTest(args...)
		if code != 2 || strings.Contains(stderr, "malformed-secret") {
			t.Errorf("code = %d, stderr = %q", code, stderr)
		}
	}
}

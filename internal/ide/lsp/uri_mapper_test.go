package lsp

import (
	"strings"
	"testing"
)

func TestURIMapperNestedEditsAndSource(t *testing.T) {
	const frame = `{"id":9007199254740993,"params":{"rootUri":"file:///x","textDocument":{"uri":"file:///x","text":"file:///x"},"changes":{"file:///x":[{"newText":"file:///x"}]},"locations":[{"targetUri":"file:///x"}]}}`
	mapper := func(uri string, toServer bool) string {
		if toServer {
			return strings.Replace(uri, "file://wsl.localhost/D/", "file:///", 1)
		}
		return strings.Replace(uri, "file:///", "file://wsl.localhost/D/", 1)
	}
	got, err := mapFrameURIs([]byte(frame), mapper, false)
	if err != nil || strings.Count(string(got), "file://wsl.localhost/D/x") != 4 || !strings.Contains(string(got), `"text":"file:///x"`) || !strings.Contains(string(got), `"newText":"file:///x"`) || !strings.Contains(string(got), "9007199254740993") {
		t.Fatalf("%s %v", got, err)
	}
	back, err := mapFrameURIs(got, mapper, true)
	if err != nil || strings.Count(string(back), "file:///x") != 6 {
		t.Fatalf("%s %v", back, err)
	}
}

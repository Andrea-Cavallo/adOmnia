package java

import "testing"

func TestXMLAttributeEscapesQuotes(t *testing.T) {
	if got := xmlAttribute(`a"b'<c>&`); got != "a&quot;b&apos;&lt;c&gt;&amp;" {
		t.Fatalf("xmlAttribute = %q", got)
	}
}

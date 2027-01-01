package milk

import (
	"strings"
	"testing"
)

func TestProviderHintTurnsProviderHTTPErrorsIntoActions(t *testing.T) {
	cases := []struct{ message, want string }{
		{`402: {"message":"Insufficient Balance","type":"insufficient_balance_error"}`, "HTTP 402"},
		{`401 Unauthorized: invalid api key`, "HTTP 401"},
		{`403 Forbidden`, "HTTP 403"},
		{`429 Too Many Requests`, "HTTP 429"},
	}
	for _, c := range cases {
		got := (&rpcError{Code: -32603, Message: c.message}).Error()
		if !strings.Contains(got, c.want) || !strings.Contains(got, "model menu") {
			t.Errorf("%q → %q, want a hint with %s and the model menu", c.message, got, c.want)
		}
	}
	if got := (&rpcError{Code: -32000, Message: "session not found"}).Error(); got != "agent error -32000: session not found" {
		t.Errorf("other errors keep their text, got %q", got)
	}
}

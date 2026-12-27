package oassync

import (
	"errors"
	"testing"
)

func TestFindAsyncAPIPayloadRejectsAnUnknownMessage(t *testing.T) {
	root := mustParseNode(t, asyncAPIDoc)
	if _, err := FindAsyncAPIPayload(root, "users.eu", "", "DoesNotExist"); !errors.Is(err, ErrNoAsyncAPIPayload) {
		t.Fatalf("unknown message error = %v, want ErrNoAsyncAPIPayload", err)
	}
}

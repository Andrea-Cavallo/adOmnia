package k6

import (
	"errors"
	"fmt"
	"strings"
	"testing"
)

type outputTestError struct {
	message string
}

func (e *outputTestError) Error() string { return e.message }

func TestRedactRunErrorPreservesErrorChain(t *testing.T) {
	cause := &outputTestError{message: "canary"}
	wrapped := fmt.Errorf("start canary: %w", cause)
	err := redactRunError(wrapped, []string{"canary"})
	if strings.Contains(err.Error(), "canary") || !strings.Contains(err.Error(), "[secret]") {
		t.Fatalf("redacted error = %q", err)
	}
	if !errors.Is(err, cause) {
		t.Fatal("errors.Is does not reach the original cause")
	}
	var target *outputTestError
	if !errors.As(err, &target) || target != cause {
		t.Fatal("errors.As does not reach the original cause")
	}
}

func TestRedactRunErrorLeavesOrdinaryErrorUntouched(t *testing.T) {
	cause := errors.New("ordinary failure")
	if err := redactRunError(cause, []string{"canary"}); !errors.Is(err, cause) {
		t.Fatalf("error changed without a secret: %v", err)
	}
}

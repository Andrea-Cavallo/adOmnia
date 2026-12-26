package nativewindow

import (
	"strings"
	"testing"
)

func TestAvailable_FollowsTheFlag(t *testing.T) {
	t.Setenv(FeatureFlagEnv, "")
	off := Available()
	if off.Enabled || off.Reason == "" {
		t.Fatalf("flag off: %+v", off)
	}

	t.Setenv(FeatureFlagEnv, "1")
	on := Available()
	if !on.Enabled {
		t.Fatalf("flag on: %+v", on)
	}
	if on.Supported != (on.Reason == "") {
		t.Fatalf("a supported platform has no reason, an unsupported one has one: %+v", on)
	}
}

func TestOpenLogViewer_RefusesWithoutRuntimeOrFlag(t *testing.T) {
	if err := (*Opener)(nil).OpenLogViewer("x.log"); err == nil || !strings.Contains(err.Error(), "not initialized") {
		t.Fatalf("nil opener: %v", err)
	}
}

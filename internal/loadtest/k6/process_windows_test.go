//go:build windows

package k6

import "testing"

func TestProcessUsesHiddenTreePolicy(t *testing.T) {
	t.Setenv(helperModeEnv, "run-wait")
	process, err := startHelper(t, ProcessOptions{
		Export: ExportResult{Script: "script", FileName: "script.k6.js"},
	})
	if err != nil {
		t.Fatal(err)
	}
	attributes := process.command.SysProcAttr
	if attributes == nil || !attributes.HideWindow {
		t.Fatal("k6 process does not hide its Windows console")
	}
	const requiredFlags = 0x08000000 | 0x00000200
	if attributes.CreationFlags&requiredFlags != requiredFlags {
		t.Fatalf("creation flags = %#x, want no-window and new-process-group bits", attributes.CreationFlags)
	}
	if err := process.Stop(); err != nil {
		t.Fatal(err)
	}
	if _, err := waitForProcess(t, process); err != nil {
		t.Fatalf("Wait() after Stop: %v", err)
	}
}

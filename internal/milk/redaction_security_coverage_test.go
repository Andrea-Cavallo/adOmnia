package milk

import (
	"fmt"
	"strings"
	"testing"
)

func TestSSHLanguagesCollectStderrRedactsCredentialsAndURLs(t *testing.T) {
	running := &process{stderrDone: make(chan struct{})}
	manager := &Manager{}
	manager.collectStderr(running, strings.NewReader("DEEPSEEK_API_KEY=sk-live-secret\nhttps://user:pass@host/private/token\n"))
	select {
	case <-running.stderrDone:
	default:
		t.Fatal("stderr reader is still open")
	}
	joined := strings.Join(running.stderrSnapshot(), "\n")
	for _, secret := range []string{"sk-live-secret", "user:pass", "/private/token"} {
		if strings.Contains(joined, secret) {
			t.Errorf("secret %q leaked into stderr: %q", secret, joined)
		}
	}
	for _, want := range []string{"DEEPSEEK_API_KEY=<redacted>", "https://host"} {
		if !strings.Contains(joined, want) {
			t.Errorf("stderr does not contain %q: %q", want, joined)
		}
	}
}

func TestSSHLanguagesCollectStderrBoundsRetainedDiagnostics(t *testing.T) {
	var input strings.Builder
	for index := range 60 {
		fmt.Fprintf(&input, "line-%d\n", index)
	}
	running := &process{stderrDone: make(chan struct{})}
	manager := &Manager{}
	manager.collectStderr(running, strings.NewReader(input.String()))
	if len(running.stderr) != 50 {
		t.Fatalf("retained lines = %d", len(running.stderr))
	}
	snapshot := running.stderrSnapshot()
	if len(snapshot) != 20 || snapshot[0] != "line-40" || snapshot[len(snapshot)-1] != "line-59" {
		t.Fatalf("snapshot = %v", snapshot)
	}
}

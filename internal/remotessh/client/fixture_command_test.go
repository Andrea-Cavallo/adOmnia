package client

import (
	"strings"
	"testing"
)

// The helper is also the headless adomnia command of the server, and install-cli puts it in ~/.local/bin.
func TestFixtureServerCommand(t *testing.T) {
	key, helpers := fixture(t)
	dockerExec(t, targetA, "rm -rf ~/.adomnia-server/bin ~/cli-check")
	m := trusted(t, key, helpers, targetA)
	defer m.Disconnect(m.Statuses()[0].ConnectionID)

	if got := dockerExec(t, targetA, "~/.adomnia-server/bin/adomnia version"); !strings.HasPrefix(got, "adOmnia ") {
		t.Fatalf("version = %q", got)
	}
	dockerExec(t, targetA, "~/.adomnia-server/bin/adomnia install-cli")
	defer dockerExec(t, targetA, "~/.adomnia-server/bin/adomnia install-cli --remove; rm -rf ~/cli-check")
	got := dockerExec(t, targetA, `mkdir -p ~/cli-check && cd ~/cli-check
printf 'openapi: 3.0.0\ninfo: {title: t, version: "1"}\npaths: {}\n' > api.yaml
~/.local/bin/adomnia lint api.yaml --reporter json || [ $? -eq 1 ]`)
	if !strings.Contains(got, "{") {
		t.Fatalf("lint on the server = %q", got)
	}
	// The link is not a helper version: removing the inactive ones leaves it alone.
	if removed, err := m.RemoveInactiveHelpers(t.Context(), m.Statuses()[0].ConnectionID); err != nil {
		t.Fatal(err)
	} else if got := dockerExec(t, targetA, "~/.local/bin/adomnia version"); !strings.HasPrefix(got, "adOmnia ") {
		t.Fatalf("after removing %v: %q", removed, got)
	}
}

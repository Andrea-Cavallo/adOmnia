package copilot

import "testing"

func TestSSHLanguagesContextFilterExcludesSensitiveNamesCaseInsensitively(t *testing.T) {
	filter := LoadContextFilter(t.TempDir())
	for _, name := range []string{".ENV", "config/.Env.Production", "keys/ID_RSA", "certs/server.PEM"} {
		if !filter.Excluded(name) {
			t.Errorf("sensitive path %q was not excluded", name)
		}
	}
	for _, name := range []string{"main.go", "config/environment.ts"} {
		if filter.Excluded(name) {
			t.Errorf("ordinary path %q was excluded", name)
		}
	}
}

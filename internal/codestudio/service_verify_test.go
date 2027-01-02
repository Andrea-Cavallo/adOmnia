package codestudio

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/Andrea-Cavallo/adOmnia/internal/languages/golang"
)

const spinSource = "package main\n\nimport \"os\"\n\nfunc main() {}\n\nfunc spin(path string) int {\n\t_ = os.WriteFile(path, nil, 0600)\n\tfor {\n\t}\n}\n"

func openVerifyProject(t *testing.T) (*Service, string) {
	t.Helper()
	root := t.TempDir()
	writeFixtureFiles(t, root, map[string]string{"go.mod": "module example.com/verify\n\ngo 1.21\n", "main.go": spinSource})
	service := NewService(&memoryStore{}, nil)
	t.Cleanup(service.Shutdown)
	session, err := service.OpenProject(root)
	if err != nil {
		t.Fatal(err)
	}
	return service, string(session.ID)
}

func TestVerificationNeedsALocalAuthorizedProject(t *testing.T) {
	service, id := openVerifyProject(t)
	request := golang.VerifyRequest{RelativePath: "main.go", Line: 7, Arguments: []string{`"x"`}}
	refuses := func(reason string) {
		t.Helper()
		if _, err := service.PreviewVerification(id, request); err == nil || !strings.Contains(err.Error(), reason) {
			t.Errorf("preview error = %v, want %s", err, reason)
		}
		if _, err := service.RunVerification(id, request, ""); err == nil || !strings.Contains(err.Error(), reason) {
			t.Errorf("run error = %v, want %s", err, reason)
		}
	}
	refuses("authorize")
	if _, err := service.SetToolAuthorization(id, true); err != nil {
		t.Fatal(err)
	}
	if preview, err := service.PreviewVerification(id, request); err != nil || preview.Blocked != "" {
		t.Fatal(err, preview.Blocked)
	}
	service.RefuseRunTargets()
	refuses("Remote SSH")
}

func TestVerificationStopsWithItsSession(t *testing.T) {
	stops := map[string]func(*Service, string) error{
		"stop":  (*Service).StopVerification,
		"close": (*Service).CloseSession,
		"revoke": func(service *Service, id string) error {
			_, err := service.SetToolAuthorization(id, false)
			return err
		},
		"shutdown": func(service *Service, _ string) error { service.Shutdown(); return nil },
	}
	for name, stop := range stops {
		t.Run(name, func(t *testing.T) {
			service, id := openVerifyProject(t)
			if _, err := service.SetToolAuthorization(id, true); err != nil {
				t.Fatal(err)
			}
			if info, err := service.DetectToolchain(id); err != nil || !info.Available {
				t.Skipf("go unavailable: %v", err)
			}
			marker := filepath.Join(t.TempDir(), "started")
			request := golang.VerifyRequest{RelativePath: "main.go", Line: 7, Arguments: []string{"`" + marker + "`"}}
			preview, err := service.PreviewVerification(id, request)
			if err != nil || preview.Blocked != "" {
				t.Fatal(err, preview.Blocked)
			}
			results := make(chan golang.VerifyResult, 1)
			go func() {
				result, _ := service.RunVerification(id, request, preview.Source)
				results <- result
			}()
			for deadline := time.Now().Add(time.Minute); ; time.Sleep(20 * time.Millisecond) {
				if _, err := os.Stat(marker); err == nil {
					break
				}
				if time.Now().After(deadline) {
					t.Fatal("the function did not start")
				}
			}
			if err := stop(service, id); err != nil {
				t.Fatal(err)
			}
			if result := <-results; !strings.Contains(result.Error, "stopped") {
				t.Fatalf("result = %+v", result)
			}
		})
	}
}

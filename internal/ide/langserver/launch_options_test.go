package langserver

import (
	"os"
	"slices"
	"sync"
	"testing"
	"time"

	"github.com/Andrea-Cavallo/adOmnia/internal/activity"
)

// A setting that changes while the server is suspended must reach the process that replaces it.
func TestResumedServerStartsWithTheCurrentInitializationOptions(t *testing.T) {
	manager := NewLSPManager(newLanguageRegistry())
	t.Cleanup(manager.Shutdown)
	binary, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	root := t.TempDir()
	var mu sync.Mutex
	setting, launches := "before", []string{}
	options := LanguageServerOptions{
		Language: goID, Binary: binary, Environment: append(os.Environ(), fakeGoplsEnv+"=1"),
		InitializationOptionsAtLaunch: func() any {
			mu.Lock()
			defer mu.Unlock()
			launches = append(launches, setting)
			return map[string]string{"setting": setting}
		},
	}
	session := Session{ID: "resumed", Project: Project{Name: "resumed", RootPath: root, RealPath: root}}
	if _, err := manager.Start(session, options); err != nil {
		t.Fatal(err)
	}
	state, _ := manager.server(session.ID, goID)
	_, _ = manager.activity.Report("main", activity.Background, nil)
	state.mu.Lock()
	epoch := state.idleEpoch
	state.mu.Unlock()
	manager.suspendIdle(state, epoch)
	if status := manager.Status(session.ID, goID); status.PID != 0 {
		t.Fatalf("the server was not suspended: %+v", status)
	}

	mu.Lock()
	setting = "after"
	mu.Unlock()
	_, _ = manager.activity.Report("main", activity.Active, []string{"code-studio:" + string(session.ID)})
	deadline := time.Now().Add(5 * time.Second)
	for manager.Status(session.ID, goID).State != LanguageServerReady && time.Now().Before(deadline) {
		time.Sleep(10 * time.Millisecond)
	}
	mu.Lock()
	defer mu.Unlock()
	if !slices.Equal(launches, []string{"before", "after"}) {
		t.Fatalf("initialization options of the launches = %v", launches)
	}
}

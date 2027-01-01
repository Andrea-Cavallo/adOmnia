package adomniacli

import (
	"context"
	jsonv1 "encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/Andrea-Cavallo/adOmnia/internal/loadtest"
	"github.com/Andrea-Cavallo/adOmnia/internal/requestcontract"
)

func covCLIStressScenario(name string) loadtest.ScenarioFile {
	return loadtest.ScenarioFile{
		Format: loadtest.ScenarioFormat, Version: 1, Name: name,
		Target: loadtest.ScenarioTarget{Kind: "request", Request: &requestcontract.Request{
			ID: "request", Name: "Request", Type: "request", Method: "GET", URL: "http://example.invalid",
		}},
		Workload: loadtest.Workload{Executor: loadtest.ExecutorVUs, VUs: 1, Iterations: 1},
	}
}

func covCLIWriteStressScenario(t *testing.T, file loadtest.ScenarioFile) string {
	t.Helper()
	path, err := loadtest.SaveScenarioFile(t.TempDir(), file)
	if err != nil {
		t.Fatal(err)
	}
	return path
}

func TestCovCLIStressExecuteUsesInjectedRunner(t *testing.T) {
	t.Run("success", func(t *testing.T) {
		called := false
		result, _, err := executeStressFile(covCLIStressScenario("fake"), nil, nil, func(_ context.Context, scenario loadtest.Scenario) (loadtest.Result, error) {
			called = true
			if scenario.Flow == nil {
				return loadtest.Result{}, errors.New("scenario has no flow")
			}
			return loadtest.Result{Successful: 1, Iterations: 1, StartedAt: "start", EndedAt: "end"}, nil
		})
		if err != nil {
			t.Fatal(err)
		}
		if !called || result.FlowName != "fake" || result.StartedAt != "start" || result.FinishedAt != "end" || result.Stats.Requests != 1 {
			t.Fatalf("result = %+v, called = %v", result, called)
		}
	})

	t.Run("runner error", func(t *testing.T) {
		runErr := errors.New("runner failed")
		_, _, err := executeStressFile(covCLIStressScenario("fake"), nil, nil, func(context.Context, loadtest.Scenario) (loadtest.Result, error) {
			return loadtest.Result{}, runErr
		})
		if !errors.Is(err, runErr) {
			t.Fatalf("error = %v", err)
		}
	})

	t.Run("empty result", func(t *testing.T) {
		_, _, err := executeStressFile(covCLIStressScenario("fake"), nil, nil, func(context.Context, loadtest.Scenario) (loadtest.Result, error) {
			return loadtest.Result{}, nil
		})
		if err == nil || !strings.Contains(err.Error(), "flow executed no request") {
			t.Fatalf("error = %v", err)
		}
	})

	t.Run("invalid target does not call runner", func(t *testing.T) {
		file := covCLIStressScenario("fake")
		file.Target.Request = nil
		called := false
		_, _, err := executeStressFile(file, nil, nil, func(context.Context, loadtest.Scenario) (loadtest.Result, error) {
			called = true
			return loadtest.Result{Successful: 1}, nil
		})
		if err == nil || !strings.Contains(err.Error(), "no request") || called {
			t.Fatalf("error = %v, called = %v", err, called)
		}
	})
}

func TestCovCLIStressExecuteRejectsUnresolvedVaultBeforeRunner(t *testing.T) {
	const environmentName = "ADOMNIA_VAULT_COV_CLI_SECRET"
	previous, existed := os.LookupEnv(environmentName)
	if err := os.Unsetenv(environmentName); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		var err error
		if existed {
			err = os.Setenv(environmentName, previous)
		} else {
			err = os.Unsetenv(environmentName)
		}
		if err != nil {
			t.Errorf("restore %s: %v", environmentName, err)
		}
	})

	called := false
	_, _, err := executeStressFile(covCLIStressScenario("vault"), map[string]string{"COV_CLI_SECRET": "vault:reference"}, nil, func(context.Context, loadtest.Scenario) (loadtest.Result, error) {
		called = true
		return loadtest.Result{Successful: 1}, nil
	})
	if err == nil || !strings.Contains(err.Error(), environmentName) || called {
		t.Fatalf("error = %v, called = %v", err, called)
	}
}

func TestCovCLIStressRunToolValidatesJSONAndPlan(t *testing.T) {
	server := &mcpServer{}
	if _, err := server.stressRunTool(jsonv1.RawMessage(`{`)); err == nil || !strings.Contains(err.Error(), "invalid arguments") {
		t.Fatalf("invalid JSON error = %v", err)
	}
	if _, err := server.stressRunTool(jsonv1.RawMessage(`{}`)); err == nil || !strings.Contains(err.Error(), "plan path is required") {
		t.Fatalf("missing plan error = %v", err)
	}
}

func TestCovCLIStressRunValidatesDatasetContainmentAndReads(t *testing.T) {
	escaping := covCLIStressScenario("escaping")
	escaping.Data = &loadtest.DataRef{File: "../outside.csv"}
	escapingPath := covCLIWriteStressScenario(t, escaping)
	if _, err := (&mcpServer{}).runStress(stressRunArgs{Plan: escapingPath}); err == nil || !strings.Contains(err.Error(), "escapes the plan directory") {
		t.Fatalf("escaping dataset error = %v", err)
	}

	missing := covCLIStressScenario("missing")
	missing.Data = &loadtest.DataRef{File: "missing.csv"}
	missingPath := covCLIWriteStressScenario(t, missing)
	if _, err := (&mcpServer{}).runStress(stressRunArgs{Plan: missingPath}); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("missing dataset error = %v", err)
	}
}

func TestCovCLIStressRunVarsValidatesCollectionAndEnvironment(t *testing.T) {
	server := &mcpServer{}
	missing := filepath.Join(t.TempDir(), "missing")
	if _, err := server.stressRunVars(stressRunArgs{Collection: missing}); err == nil || !strings.Contains(err.Error(), "no adOmnia collection") {
		t.Fatalf("missing collection error = %v", err)
	}
	root := exportTestCollection(t, "http://127.0.0.1", "200")
	if _, err := server.stressRunVars(stressRunArgs{Collection: root, Env: "missing"}); err == nil || !strings.Contains(err.Error(), "read environment") {
		t.Fatalf("missing environment error = %v", err)
	}
	plan := writeStressPlan(t, "http://example.invalid", 1000)
	if _, err := server.runStress(stressRunArgs{Plan: plan, Collection: missing}); err == nil || !strings.Contains(err.Error(), "no adOmnia collection") {
		t.Fatalf("runStress collection error = %v", err)
	}
}

func TestCovCLIStressRunReportGatesUseFakeHTTP(t *testing.T) {
	var hits atomic.Int64
	httpServer := httptest.NewServer(http.HandlerFunc(func(response http.ResponseWriter, _ *http.Request) {
		hits.Add(1)
		response.WriteHeader(http.StatusNoContent)
	}))
	defer httpServer.Close()
	plan := writeStressPlan(t, httpServer.URL, 1000)
	inApp := false

	t.Run("unknown reporter", func(t *testing.T) {
		_, err := (&mcpServer{}).runStress(stressRunArgs{Plan: plan, Reporter: "bogus", InApp: &inApp})
		if err == nil || !strings.Contains(err.Error(), `unknown reporter "bogus"`) {
			t.Fatalf("error = %v", err)
		}
	})
	t.Run("CLI report is returned", func(t *testing.T) {
		reply, err := (&mcpServer{}).runStress(stressRunArgs{Plan: plan, Reporter: "cli", InApp: &inApp})
		if err != nil {
			t.Fatal(err)
		}
		if !reply.Passed || !strings.Contains(reply.Report, "adOmnia stress: Checkout CI") || reply.Written != "" {
			t.Fatalf("reply = %+v", reply)
		}
	})
	t.Run("file report requires write opt in", func(t *testing.T) {
		out := filepath.Join(t.TempDir(), "report.txt")
		_, err := (&mcpServer{}).runStress(stressRunArgs{Plan: plan, Reporter: "cli", Out: out, InApp: &inApp})
		if err == nil || !strings.Contains(err.Error(), "--write") {
			t.Fatalf("error = %v", err)
		}
		if _, statErr := os.Stat(out); !errors.Is(statErr, os.ErrNotExist) {
			t.Fatalf("report was written without opt in: %v", statErr)
		}
	})
	t.Run("file report write error", func(t *testing.T) {
		_, err := (&mcpServer{allowWrite: true}).runStress(stressRunArgs{Plan: plan, Reporter: "cli", Out: t.TempDir(), InApp: &inApp})
		if err == nil || !strings.Contains(err.Error(), "write report") {
			t.Fatalf("error = %v", err)
		}
	})
	t.Run("file report success", func(t *testing.T) {
		out := filepath.Join(t.TempDir(), "report.txt")
		reply, err := (&mcpServer{allowWrite: true}).runStress(stressRunArgs{Plan: plan, Reporter: "cli", Out: out, InApp: &inApp})
		if err != nil {
			t.Fatal(err)
		}
		data, err := os.ReadFile(out)
		if err != nil || reply.Written != out || !strings.Contains(string(data), "adOmnia stress: Checkout CI") {
			t.Fatalf("written = %q, report = %q, %v", reply.Written, data, err)
		}
	})
	if got := hits.Load(); got != 20 {
		t.Fatalf("fake HTTP hits = %d, want 20", got)
	}
}

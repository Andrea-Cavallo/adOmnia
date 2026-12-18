package adomniacli

import (
	"context"
	"encoding/json/v2"
	"errors"
	"time"

	"github.com/Andrea-Cavallo/adOmnia/internal/ide/agentcontrol"
	"github.com/Andrea-Cavallo/adOmnia/internal/loadtest"
)

// The app lane of the desktop bridge: tools that change what the running adOmnia shows (Broker Studio
// drafts, a load test followed live in the Performance Lab) instead of working only in this process.

// appCall runs an app operation on the running desktop.
func appCall(ctx context.Context, operation string, args map[string]any) (any, error) {
	directory, err := agentcontrol.Directory()
	if err != nil {
		return nil, err
	}
	return agentcontrol.Call(ctx, directory, agentcontrol.Request{Operation: operation, Arguments: args})
}

// appOpen is desktopRunning; tests replace it so they never drive the developer's own app.
var appOpen = desktopRunning

// desktopRunning reports whether an adOmnia app answers on the app lane.
func desktopRunning() bool {
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	_, err := appCall(ctx, agentcontrol.AppStatus, nil)
	return err == nil
}

// decodeAs converts a bridge reply (generic JSON) into T.
func decodeAs[T any](value any) (T, error) {
	var out T
	data, err := json.Marshal(value)
	if err == nil {
		err = json.Unmarshal(data, &out)
	}
	return out, err
}

type appLoadTestStatus struct {
	Running  bool               `json:"running"`
	Finished *loadtest.Finished `json:"finished,omitempty"`
}

// appStressRunner runs the scenario in the desktop's Performance Lab, which opens and shows it live,
// and waits for its result. Stopping the agent's call (ctx) stops the run in the app too.
func appStressRunner(ctx context.Context, scenario loadtest.Scenario) (loadtest.Result, error) {
	started, err := appCall(ctx, "loadtest_start", map[string]any{"scenario": scenario})
	if err != nil {
		return loadtest.Result{}, err
	}
	reply, _ := started.(map[string]any)
	runID, _ := reply["runId"].(string)
	if runID == "" {
		return loadtest.Result{}, errors.New("the app did not return a run id")
	}
	ticker := time.NewTicker(time.Second)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			stop, cancel := context.WithTimeout(context.Background(), 5*time.Second)
			_, _ = appCall(stop, "loadtest_stop", map[string]any{"runId": runID}) // best effort: the agent is gone
			cancel()
			return loadtest.Result{}, ctx.Err()
		case <-ticker.C:
		}
		raw, err := appCall(ctx, "loadtest_status", map[string]any{"runId": runID})
		if err != nil {
			return loadtest.Result{}, err
		}
		status, err := decodeAs[appLoadTestStatus](raw)
		if err != nil {
			return loadtest.Result{}, err
		}
		if status.Finished == nil {
			continue
		}
		if status.Finished.Result == nil {
			return loadtest.Result{}, errors.New(status.Finished.Error)
		}
		return *status.Finished.Result, nil
	}
}

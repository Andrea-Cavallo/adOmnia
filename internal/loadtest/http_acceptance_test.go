package loadtest

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/Andrea-Cavallo/adOmnia/internal/httpexec"
)

// Exercises the public engine over real loopback HTTP, with server-side observations.
func TestHTTPAcceptance(t *testing.T) {
	type evidence struct {
		Case     string `json:"case"`
		Received int64  `json:"serverReceived"`
		Peak     int64  `json:"serverPeakConcurrency"`
		Result   Result `json:"result"`
	}
	var reports []evidence
	t.Cleanup(func() {
		if directory := os.Getenv("ADOMNIA_HTTP_EVIDENCE"); directory != "" {
			if err := os.MkdirAll(directory, 0755); err != nil {
				t.Error(err)
				return
			}
			data, err := json.MarshalIndent(reports, "", "  ")
			if err != nil {
				t.Error(err)
				return
			}
			if err := os.WriteFile(filepath.Join(directory, "http-acceptance.json"), data, 0644); err != nil {
				t.Error(err)
			}
		}
	})
	for _, tc := range []struct {
		name        string
		workload    Workload
		delay       time.Duration
		failEvery   int64
		timeout     int
		cancelAfter time.Duration
	}{
		{"parallel_25", Workload{Executor: ExecutorProbe, Count: 25}, 100 * time.Millisecond, 0, 2000, 0},
		{"paced_6_100ms", Workload{Executor: ExecutorProbe, Count: 6, GapMs: 100}, 15 * time.Millisecond, 0, 2000, 0},
		{"users_20_500_requests_50_warmup", Workload{Executor: ExecutorVUs, VUs: 20, Iterations: 500, WarmupIterations: 50}, 10 * time.Millisecond, 0, 2000, 0},
		{"rate_80_per_second", Workload{Executor: ExecutorArrivalRate, RPS: 80, DurationS: 3, MaxVUs: 32}, 30 * time.Millisecond, 0, 2000, 0},
		{"overload_pool_2", Workload{Executor: ExecutorArrivalRate, RPS: 200, DurationS: 1.5, MaxVUs: 2}, 150 * time.Millisecond, 0, 2000, 0},
		{"http_503_20_percent", Workload{Executor: ExecutorVUs, VUs: 5, Iterations: 100}, 5 * time.Millisecond, 5, 2000, 0},
		{"timeout_50ms", Workload{Executor: ExecutorProbe, Count: 10}, 250 * time.Millisecond, 0, 50, 0},
		{"stop_during_load", Workload{Executor: ExecutorVUs, VUs: 8, DurationS: 30}, 40 * time.Millisecond, 0, 2000, 1300 * time.Millisecond},
		{"ramp_and_steady", Workload{Executor: ExecutorVUs, Stages: []Stage{{DurationS: 1, TargetVUs: 8, Unmeasured: true}, {DurationS: 2, TargetVUs: 12}}}, 20 * time.Millisecond, 0, 2000, 0},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var received, active, peak atomic.Int64
			var lock sync.Mutex
			var arrivals []time.Time
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				n := received.Add(1)
				current := active.Add(1)
				defer active.Add(-1)
				for old := peak.Load(); current > old; old = peak.Load() {
					if peak.CompareAndSwap(old, current) {
						break
					}
				}
				lock.Lock()
				arrivals = append(arrivals, time.Now())
				lock.Unlock()
				body, _ := io.ReadAll(r.Body)
				if r.Method != "POST" || r.Header.Get("Authorization") != "Bearer local-test" || string(body) != `{"probe":true}` {
					t.Error("request method, authentication or body was not preserved")
					w.WriteHeader(401)
					return
				}
				select {
				case <-time.After(tc.delay):
				case <-r.Context().Done():
					return
				}
				if tc.failEvery > 0 && n%tc.failEvery == 0 {
					w.WriteHeader(503)
				}
				_, _ = w.Write([]byte(`{"ok":true}`))
			}))
			defer server.Close()
			ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
			defer cancel()
			if tc.cancelAfter > 0 {
				timer := time.AfterFunc(tc.cancelAfter, cancel)
				defer timer.Stop()
			}
			maxError := 1.0
			s := Scenario{Name: tc.name, Request: &httpexec.HTTPExecRequest{Method: "POST", URL: server.URL + "/api/probe", Headers: map[string]string{"Authorization": "Bearer local-test", "Content-Type": "application/json"}, Body: `{"probe":true}`, TimeoutMs: tc.timeout}, Workload: tc.workload, Gates: &Gates{MaxP95Ms: 1000, MaxErrorPct: &maxError}}
			var ticks int
			started := time.Now()
			result, err := Run(ctx, s, func(p Progress) { ticks++ })
			if err != nil {
				t.Fatal(err)
			}
			reports = append(reports, evidence{tc.name, received.Load(), peak.Load(), result})
			t.Logf("received=%d peak=%d sent=%d ok=%d failed=%d warmup=%d dropped=%d rps=%.1f p95=%.1fms aborted=%v progress=%d", received.Load(), peak.Load(), result.TotalRequests, result.Successful, result.Failed, result.WarmupSkipped, result.DroppedIterations, result.Throughput, result.P95Ms, result.Aborted, ticks)
			if !result.Aborted && received.Load() != int64(result.TotalRequests) {
				t.Errorf("server received %d, report sent %d", received.Load(), result.TotalRequests)
			}
			if result.Aborted && (received.Load() < int64(result.TotalRequests) || received.Load()-int64(result.TotalRequests) > int64(tc.workload.VUs)) {
				t.Error("stopping may exclude only requests in flight, bounded by the VU pool")
			}
			if result.Successful+result.Failed+result.WarmupSkipped != result.TotalRequests {
				t.Error("measured and excluded counts do not add up")
			}
			checkHTTPAcceptanceCase(t, tc.name, result, peak.Load(), arrivals, ticks, started)
		})
	}
}

// checkHTTPAcceptanceCase holds the expectations specific to each acceptance case.
func checkHTTPAcceptanceCase(t *testing.T, name string, result Result, peak int64, arrivals []time.Time, ticks int, started time.Time) {
	t.Helper()
	switch name {
	case "parallel_25":
		if result.Successful != 25 || peak < 10 {
			t.Error("25 requests must genuinely overlap")
		}
	case "paced_6_100ms":
		if result.Successful != 6 || peak != 1 {
			t.Error("paced requests were lost or overlapped")
		}
		for i := 1; i < len(arrivals); i++ {
			if arrivals[i].Sub(arrivals[i-1]) < 70*time.Millisecond {
				t.Error("request gap was not respected")
			}
		}
	case "users_20_500_requests_50_warmup":
		if result.TotalRequests != 500 || result.Successful != 450 || result.WarmupSkipped != 50 || peak < 2 || peak > 20 {
			t.Error("iteration count, warm-up or concurrency is wrong")
		}
	case "rate_80_per_second":
		if result.TotalRequests < 225 || result.TotalRequests > 245 || result.DroppedIterations != 0 || ticks < 2 {
			t.Error("fixed rate or live progress was not maintained")
		}
	case "overload_pool_2":
		if result.DroppedIterations < 200 || peak > 2 {
			t.Error("overload must be reported without exceeding the pool")
		}
	case "http_503_20_percent":
		if result.Failed != 20 || result.ErrorRate != 20 || result.StatusCodes[503] != 20 || len(result.GateFailures) == 0 {
			t.Error("HTTP errors and failing SLO must be visible")
		}
	case "timeout_50ms":
		if result.Failed != 10 || len(result.ErrorGroups) == 0 {
			t.Error("timeouts must fail every request")
		}
	case "stop_during_load":
		if !result.Aborted || result.Successful == 0 || time.Since(started) > 3*time.Second {
			t.Error("stop must promptly return partial results")
		}
	case "ramp_and_steady":
		if result.WarmupSkipped == 0 || result.Successful == 0 || peak > 12 || ticks < 2 {
			t.Error("ramp must generate excluded warm-up and measured steady load")
		}
	}
}

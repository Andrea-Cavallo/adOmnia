package k6

import (
	"strings"
	"testing"

	"github.com/dop251/goja"
)

func TestGenerateResolvesTemplatedObjectKeys(t *testing.T) {
	for _, kind := range []string{"header", "form", "apikey"} {
		t.Run(kind, func(t *testing.T) {
			request := Request{ID: "r", Name: "Request", Method: "POST", URL: "https://api.example.test", VerifyTLS: true}
			switch kind {
			case "header":
				request.Headers = []Pair{{Key: "{{key}}", Value: "{{value}}"}}
			case "form":
				request.BodyType = "urlencoded"
				request.Form = []FormField{{Key: "{{key}}", Value: "{{value}}"}}
			case "apikey":
				request.Auth = AuthConfig{Type: "apikey", KeyName: "{{key}}", KeyValue: "{{value}}", KeyIn: "header"}
			}
			plan := Plan{
				Test: LoadTest{Name: "Dynamic keys", Scenarios: []LoadScenario{{
					Executor: LoadExecutor{Type: "constant-vus", VUs: 1, DurationMs: 1000},
					Steps:    []LoadStep{{ID: "step", RequestID: "r"}},
				}}},
				Requests:  map[string]Request{"r": request},
				Variables: []Variable{{Name: "key", Value: "X-Dynamic"}, {Name: "value", Value: "resolved-value"}},
			}
			result := Generate(plan, Options{})
			if len(result.Warnings) != 0 {
				t.Fatalf("unexpected export warnings: %+v", result.Warnings)
			}
			var lines []string
			for line := range strings.SplitSeq(result.Script, "\n") {
				if !strings.HasPrefix(line, "import ") {
					lines = append(lines, strings.TrimPrefix(line, "export "))
				}
			}
			source := strings.ReplaceAll(strings.Join(lines, "\n"), "default function", "function main")
			vm := goja.New()
			calls := 0
			err := vm.Set("capture", func(method, target string, body any, params map[string]any) {
				calls++
				if method != "POST" || target != request.URL {
					t.Errorf("unexpected request: %s %s", method, target)
				}
				if kind == "form" {
					if body != "X-Dynamic=resolved-value" {
						t.Errorf("form body = %#v", body)
					}
					return
				}
				values, ok := params["headers"].(map[string]any)
				if !ok || values["X-Dynamic"] != "resolved-value" {
					t.Errorf("resolved fields = %#v", params)
				}
			})
			if err != nil {
				t.Fatal(err)
			}
			_, err = vm.RunString("const __ENV = {}; const http = { request: capture }; function group(name, fn) { fn(); }\n" + source + "\nmain();")
			if err != nil {
				t.Fatal(err)
			}
			if calls != 1 {
				t.Fatalf("sent %d requests, want 1", calls)
			}
		})
	}
}

func TestStepThinkTimeRunsOnlyWhenStepRuns(t *testing.T) {
	for _, once := range []bool{false, true} {
		for _, jitter := range []int{0, 1000} {
			plan := checkoutPlan()
			step := LoadStep{ID: "st", RequestID: "req-order", Once: once, ThinkTimeMs: 500, ThinkJitterMs: jitter}
			generator := &generator{plan: plan, needs: map[string]bool{}}
			generator.writeStep(1, step, Request{Method: "GET", URL: "http://localhost", VerifyTLS: true}, "order")
			vm := goja.New()
			requests, sleeps := 0, 0
			if err := vm.Set("request", func() { requests++ }); err != nil {
				t.Fatal(err)
			}
			if err := vm.Set("sleep", func(seconds float64) {
				sleeps++
				if seconds < 0.5 || seconds > 0.5+float64(jitter)/1000 {
					t.Errorf("sleep = %v, jitter = %d", seconds, jitter)
				}
			}); err != nil {
				t.Fatal(err)
			}
			_, err := vm.RunString("const done = {}; const http = { request }; function group(name, fn) { fn(); } function iteration() {\n" + generator.out.String() + "\n} for (let i = 0; i < 3; i++) iteration();")
			if err != nil {
				t.Fatal(err)
			}
			want := 3
			if once {
				want = 1
			}
			if requests != want || sleeps != want {
				t.Errorf("once=%v jitter=%d: requests=%d sleeps=%d, want %d each", once, jitter, requests, sleeps, want)
			}
		}
	}
}

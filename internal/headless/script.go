package headless

import (
	_ "embed"
	"errors"
	"fmt"
	"maps"
	"strings"
	"time"

	"github.com/Andrea-Cavallo/adOmnia/internal/httpexec"
	"github.com/dop251/goja"
)

//go:embed pm.js
var pmSource string

type ScriptTest struct {
	Name  string
	Error string
}

func RunScript(source string, vars map[string]string, response *httpexec.HTTPExecResponse) ([]ScriptTest, error) {
	if strings.TrimSpace(source) == "" {
		return nil, nil
	}
	runtime := goja.New()
	timer := time.AfterFunc(2*time.Second, func() { runtime.Interrupt("script execution timed out") })
	defer timer.Stop()
	tests := []ScriptTest{}
	received := map[string]any{"status": 0, "body": "", "headers": map[string]string{}}
	if response != nil {
		received = map[string]any{"status": response.Status, "body": response.Body, "headers": response.Headers}
	}
	pm, err := newPM(runtime, map[string]any{
		"response": received,
		"get":      func(key string) string { return vars[key] },
		"set":      func(key, value string) { vars[key] = value },
		"unset":    func(key string) { delete(vars, key) },
		"all":      func() map[string]string { return maps.Clone(vars) },
		"test":     func(name, failure string) { tests = append(tests, ScriptTest{Name: name, Error: failure}) },
	})
	if err != nil {
		return nil, err
	}
	silent := func(goja.FunctionCall) goja.Value { return goja.Undefined() }
	_ = runtime.Set("console", map[string]any{"log": silent, "warn": silent, "error": silent})
	_ = runtime.Set("pm", pm)
	_ = runtime.Set("adomnia", pm)
	if _, err := runtime.RunString(source); err != nil {
		return tests, fmt.Errorf("script: %w", err)
	}
	for _, test := range tests {
		if test.Error != "" {
			return tests, fmt.Errorf("script test %q failed: %s", test.Name, test.Error)
		}
	}
	return tests, nil
}

func newPM(runtime *goja.Runtime, native map[string]any) (goja.Value, error) {
	factory, err := runtime.RunString(pmSource)
	if err != nil {
		return nil, fmt.Errorf("script runtime: %w", err)
	}
	build, ok := goja.AssertFunction(factory)
	if !ok {
		return nil, errors.New("script runtime: not a function")
	}
	return build(goja.Undefined(), runtime.ToValue(native))
}

package python

import (
	"bytes"
	"os"
	"path/filepath"
	"reflect"
	"runtime"
	"strings"
	"testing"

	"github.com/Andrea-Cavallo/adOmnia/internal/ide/run"
	idetesting "github.com/Andrea-Cavallo/adOmnia/internal/ide/testing"
	"github.com/Andrea-Cavallo/adOmnia/internal/jsonutil"
)

func TestCovPythonServerArgumentsFlaskGuidedFields(t *testing.T) {
	tests := []struct {
		name    string
		options Options
		want    string
		wantOK  bool
	}{
		{
			name:    "Flask host port and debug",
			options: Options{Module: "flask", App: "app:create_app", Host: "127.0.0.1", Port: 5001, Reload: true},
			want:    "-m flask --app app:create_app run --host 127.0.0.1 --port 5001 --debug",
			wantOK:  true,
		},
		{
			name:    "uvicorn defaults",
			options: Options{Module: "uvicorn", App: "app:app"},
			want:    "-m uvicorn app:app",
			wantOK:  true,
		},
		{name: "plain module", options: Options{Module: "package.main"}, wantOK: false},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			arguments, ok := serverArguments(test.options)
			if ok != test.wantOK || strings.Join(arguments, " ") != test.want {
				t.Fatalf("serverArguments(%+v) = %v, %v; want %q, %v", test.options, arguments, ok, test.want, test.wantOK)
			}
		})
	}
}

func TestCovPythonRunKindsAndSchema(t *testing.T) {
	language := New()
	if kinds := language.RunKinds(); !reflect.DeepEqual(kinds, []string{"script", "module"}) {
		t.Fatalf("run kinds: %v", kinds)
	}
	script := language.RunSchema("script")
	if script.Language != ID || script.Kind != "script" || len(script.Fields) != 2 || script.Fields[1].Key != "script" || !script.Fields[1].Required {
		t.Fatalf("script schema: %+v", script)
	}
	module := language.RunSchema("module")
	if len(module.Fields) != 6 || module.Fields[1].Key != "module" {
		t.Fatalf("module schema: %+v", module)
	}
	for _, field := range module.Fields[2:] {
		condition := field.VisibleWhen
		if condition == nil || condition.Field != "module" || !reflect.DeepEqual(condition.Equals, []string{"uvicorn", "flask"}) {
			t.Errorf("field %s has condition %+v", field.Key, condition)
		}
	}
	if module.Fields[3].Default != "127.0.0.1" || module.Fields[5].Section != run.SectionAdvanced {
		t.Fatalf("module field defaults: %+v", module.Fields)
	}
	if other := language.RunSchema("other"); other.Kind != "other" || len(other.Fields) != 1 || other.Fields[0].Key != "interpreter" {
		t.Fatalf("unknown kind schema: %+v", other)
	}
}

func TestCovPythonCommandSpecRejectsInvalidOptionsAndInterpreter(t *testing.T) {
	if _, err := optionsFor("module", []byte(`{bad`)); err == nil {
		t.Fatal("malformed run options were accepted")
	}
	root := t.TempDir()
	missing := filepath.Join(root, "missing-python")
	data := mustJSON(t, Options{Interpreter: missing, Module: "pkg"})
	_, err := New().CommandSpec(run.Request{Kind: "module", Root: root, WorkingDirectory: root, LanguageOptions: data})
	if err == nil {
		t.Fatal("missing explicit interpreter was accepted")
	}
}

func TestCovPythonResolveScriptRejectsInvalidPaths(t *testing.T) {
	root := t.TempDir()
	writeFile(t, root, "scripts/placeholder.py", "")
	missingRoot := filepath.Join(root, "missing-root")
	tests := []struct {
		name       string
		root       string
		workingDir string
		script     string
		want       string
	}{
		{name: "missing root", root: missingRoot, workingDir: missingRoot, script: "app.py", want: "cannot resolve project root"},
		{name: "missing script", root: root, workingDir: root, script: "missing.py", want: "Python script does not exist"},
		{name: "directory script", root: root, workingDir: root, script: "scripts", want: "select a Python script file"},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			if _, err := resolveScript(test.root, test.workingDir, test.script); err == nil || !strings.Contains(err.Error(), test.want) {
				t.Fatalf("error = %v, want text %q", err, test.want)
			}
		})
	}
}

func TestCovPythonTestCommandBuildsArgvAndWritesPlugin(t *testing.T) {
	root := t.TempDir()
	interpreter := writeFile(t, root, "python.exe", "")
	writeFile(t, root, "tests/test_a.py", "")
	data, err := jsonutil.Marshal(TestOptions{
		Interpreter: interpreter,
		Packages:    []string{"tests/test_a.py"},
		Run:         "tests/test_a.py::test_one",
		Coverage:    true,
	})
	if err != nil {
		t.Fatal(err)
	}
	spec, parser, err := New().TestCommand(idetesting.Request{
		Root: root, WorkingDirectory: root, LanguageOptions: data,
		Environment: []string{"KEEP=1", "ADOMNIA_PYTEST_EVENTS=old", "PYTHONPATH=existing"},
	})
	if err != nil {
		t.Fatal(err)
	}
	if parser == nil || spec.Executable != interpreter || len(spec.Arguments) != 8 {
		t.Fatalf("test command = %+v, parser %v", spec, parser)
	}
	if got := strings.Join(spec.Arguments[:7], " "); got != "-m pytest -p adomnia_pytest_events tests/test_a.py tests/test_a.py::test_one --cov" {
		t.Fatalf("test arguments: %q", got)
	}
	var eventsPath, pythonPath string
	for _, entry := range spec.Environment {
		key, value, found := strings.Cut(entry, "=")
		if !found {
			continue
		}
		switch {
		case strings.EqualFold(key, "ADOMNIA_PYTEST_EVENTS"):
			eventsPath = value
		case strings.EqualFold(key, "PYTHONPATH"):
			pythonPath = value
		}
	}
	if eventsPath == "" || spec.Arguments[7] != "--cov-report=json:"+eventsPath+".coverage.json" {
		t.Fatalf("events path %q with arguments %v", eventsPath, spec.Arguments)
	}
	if info, err := os.Stat(eventsPath); err != nil || !info.Mode().IsRegular() {
		t.Fatalf("events file was not created: %v", err)
	}
	pluginDirectory, err := preparePytestPlugin()
	if err != nil {
		t.Fatal(err)
	}
	if pythonPath != pluginDirectory+string(os.PathListSeparator)+"existing" {
		t.Fatalf("PYTHONPATH = %q", pythonPath)
	}
	plugin, err := os.ReadFile(filepath.Join(pluginDirectory, pytestPluginModule+".py"))
	if err != nil || !bytes.Equal(plugin, pytestPluginSource) {
		t.Fatalf("plugin content differs: %v", err)
	}
	if again, err := preparePytestPlugin(); err != nil || again != pluginDirectory {
		t.Fatalf("plugin cache = %q, %v", again, err)
	}
	if spec.DisplayCommand != "python "+strings.Join(spec.Arguments, " ") {
		t.Fatalf("display command = %q", spec.DisplayCommand)
	}
}

func TestCovPythonTestCommandRejectsMissingInterpreter(t *testing.T) {
	root := t.TempDir()
	data, err := jsonutil.Marshal(TestOptions{Interpreter: filepath.Join(root, "missing-python")})
	if err != nil {
		t.Fatal(err)
	}
	if _, _, err := New().TestCommand(idetesting.Request{Root: root, WorkingDirectory: root, LanguageOptions: data}); err == nil {
		t.Fatal("missing test interpreter was accepted")
	}
}

func TestCovPythonTestCommandChecksBatchSafety(t *testing.T) {
	root := t.TempDir()
	interpreter := writeFile(t, root, "python.bat", "")
	writeFile(t, root, "test_a.py", "")
	data, err := jsonutil.Marshal(TestOptions{Interpreter: interpreter, Packages: []string{"test_a.py::test one"}})
	if err != nil {
		t.Fatal(err)
	}
	_, _, err = New().TestCommand(idetesting.Request{Root: root, WorkingDirectory: root, LanguageOptions: data})
	if runtime.GOOS == "windows" {
		if err == nil || !strings.Contains(err.Error(), "cannot pass safely") {
			t.Fatalf("unsafe batch argument error = %v", err)
		}
		return
	}
	if err != nil {
		t.Fatalf("non-Windows command construction failed: %v", err)
	}
}

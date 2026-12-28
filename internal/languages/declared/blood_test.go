package declared

import (
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"testing"
	"time"

	"github.com/Andrea-Cavallo/adOmnia/internal/ide/language"
	idetesting "github.com/Andrea-Cavallo/adOmnia/internal/ide/testing"
)

func bloodResults(t *testing.T, line string) []idetesting.TestResult {
	t.Helper()
	parser := &bloodParser{}
	parser.Parse([]byte(line))
	return treeFromEvents(t, parser.Finish())
}

func TestBloodReportBecomesTheTestTree(t *testing.T) {
	results := bloodResults(t, `{"ok":false,"choices":[`+
		`{"name":"hello.greets","refusal":"","cached":true,"observation":{"stop":"Complete"}},`+
		`{"name":"hello.fails","refusal":"","observation":{"stop":"Failed","detail":"blood failure: assert failed in hello:hello.fails (main.blood:17)\n2 != 3\n"}},`+
		`{"name":"hello.broken","refusal":"[check] rejected untyped_literal\n  --> src/a.blood:16:12","observation":null},`+
		`{"name":"hello.not run","refusal":"","observation":null}],`+
		`"refusals":[{"name":"hello.broken","why":"same"}]}`)
	for name, want := range map[string]string{"hello.greets": "pass", "hello.fails": "fail", "hello.broken": "fail", "hello.not run": "skip"} {
		if got := findTest(results, "blood", name); got == nil || got.Status != want {
			t.Errorf("%s = %+v, want %s", name, got, want)
		}
	}
	for name, want := range map[string]idetesting.TestLocation{"hello.fails": {File: "main.blood", Line: 17}, "hello.broken": {File: "src/a.blood", Line: 16}} {
		if got := findTest(results, "blood", name); got.Failure == nil || got.Failure.File != want.File || got.Failure.Line != want.Line {
			t.Errorf("%s location = %+v", name, got.Failure)
		}
	}
}

// A project that does not load must fail visibly, never show an empty green run.
func TestBloodLoadErrorsAreFailures(t *testing.T) {
	for name, line := range map[string]string{
		"request":    `{"ok":false,"choices":[],"refusals":[{"name":"request","why":"[load] rejected syntax_error"}]}`,
		"no_project": `{"ok":false,"error":"no_project","message":"no Blood workspace or package found"}`,
	} {
		if got := findTest(bloodResults(t, line), "blood", name); got == nil || got.Status != "fail" || got.Output == "" {
			t.Errorf("%s = %+v", name, got)
		}
	}
}

func TestBloodRerunUsesTheFullName(t *testing.T) {
	if got := rerunBlood("shop.adds 1∕2", []string{"--json", "test"}); !slices.Equal(got, []string{"--json", "test", "shop.adds 1/2"}) {
		t.Fatalf("rerun = %v", got)
	}
}

func TestBloodServicesMountsAndRouters(t *testing.T) {
	services := `namespace shop
@derive(http.Api)
pub service Items {
    /// @http.get(path: "/comment")
    @http.get(path: "/{id}", description: "One item")
    @http.headers(tenant: "X-Tenant")
    fn get(id: i64) -> Item

    @http.post("/", status: 201)
    fn create(item: Item) -> Item
}

@derive(http.Api)
service Root {
    @http.mount(path: "/v1/items")
    fn v1(mut r: At<Items.Http.Routes>) -> Response
    @http.mount(path: "/v2/items")
    fn v2(
        mut r: At<shop.Items.Http.Routes>,
    ) -> Response
    @http.get(path: "/*path", public: true)
    fn spa(path: str) -> str
}`
	got := EndpointsInFile("src/api.blood", []byte(services))
	expectRoutes(t, got, "GET /v1/items/{id}", "GET /v2/items/{id}", "POST /v1/items", "POST /v2/items", "GET /{path}")
	if len(got) != 5 {
		t.Fatalf("unexpected routes: %v", routeKeys(got))
	}
	if got[0].Handler != "Items.get" || got[0].Line != 5 || got[0].Language != "blood" {
		t.Fatalf("endpoint = %+v", got[0])
	}
	router := `layer App.Hello: http.App {
    fn routes(mut b: http.RouterBuilder) fails { http.RouteConflict } {
        b.add(.Get, "/hello/{name}", 1)?
        b.add_with_plan(http.Method.Post, "/v1/chat", CHAT, http.BodyPlan.Worker {})?
    }
}`
	expectRoutes(t, EndpointsInFile("main.blood", []byte(router)), "GET /hello/{name}", "POST /v1/chat")
	if got := EndpointsInFile("api_tests.blood", []byte(services)); len(got) != 0 {
		t.Fatalf("test files declare no routes: %v", routeKeys(got))
	}
	loop := "service A {\n@http.mount(path: \"/b\")\nfn b(r: At<A.Http.Routes>)\n@http.get(path: \"/x\")\nfn x()\n}"
	if got := EndpointsInFile("loop.blood", []byte(loop)); len(got) != 1 {
		t.Fatalf("a service mounting itself must end: %v", routeKeys(got))
	}
}

// Runs the real toolchain when it is installed: the JSON report is not a documented contract.
func TestRealBloodTestReport(t *testing.T) {
	if _, err := exec.LookPath("blood"); err != nil {
		t.Skip("blood is not on PATH")
	}
	root := t.TempDir()
	for name, content := range map[string]string{
		"package.blood": "Package {\n    name: \"demo\"\n}\n",
		"main.blood":    "namespace demo\n\nfn two() -> u64 { 2 }\n\ntest \"passes\" {\n    assert two() == 2\n}\n\ntest \"fails here\" {\n    assert two() == 3\n}\n",
	} {
		if err := os.WriteFile(filepath.Join(root, name), []byte(content), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	run := func(options string) []idetesting.TestResult {
		spec, parser, err := rowAdapter(t, "blood").(language.TestRunner).TestCommand(idetesting.Request{Root: root, WorkingDirectory: root, LanguageOptions: []byte(options)})
		if err != nil {
			t.Fatal(err)
		}
		command := exec.Command(spec.Executable, spec.Arguments...)
		command.Dir, command.WaitDelay = root, time.Minute
		output, _ := command.Output() // a failing test exits 1
		parser.Parse(output)
		return treeFromEvents(t, parser.(idetesting.Finisher).Finish())
	}
	results := run(`{}`)
	if got := findTest(results, "blood", "demo.passes"); got == nil || got.Status != "pass" {
		t.Fatalf("passes = %+v", results)
	}
	if got := findTest(results, "blood", "demo.fails here"); got == nil || got.Status != "fail" || got.Failure == nil || got.Failure.Line != 10 {
		t.Fatalf("fails = %+v", got)
	}
	if again := run(`{"run":"demo.fails here"}`); findTest(again, "blood", "demo.passes") != nil || findTest(again, "blood", "demo.fails here") == nil {
		t.Fatalf("single rerun = %+v", again)
	}
}

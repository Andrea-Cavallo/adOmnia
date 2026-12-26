package run

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"
)

func TestIsToolRunKind(t *testing.T) {
	for kind, want := range map[string]bool{"make": true, "docker-build": true, "docker-run": true, "docker-compose": true, "run": false, "": false} {
		if got := IsToolRunKind(kind); got != want {
			t.Errorf("IsToolRunKind(%q) = %v", kind, got)
		}
	}
}

func TestNormalizeToolConfigurationDefaults(t *testing.T) {
	cases := []struct {
		name       string
		in         Configuration
		wantTarget string
		wantArgs   []string
		wantErr    bool
	}{
		{"make defaults to Makefile", Configuration{Kind: RunKindMake, ProgramArguments: []string{" build ", "", "GOOS=linux"}, Docker: DockerOptions{Tag: "x"}}, "Makefile", []string{"build", "GOOS=linux"}, false},
		{"make refuses flags", Configuration{Kind: RunKindMake, ProgramArguments: []string{"-j8"}}, "Makefile", nil, true},
		{"compose defaults to up", Configuration{Kind: RunKindDockerCompose}, "docker-compose.yml", []string{"up"}, false},
		{"compose refuses exec", Configuration{Kind: RunKindDockerCompose, ProgramArguments: []string{"exec"}}, "docker-compose.yml", nil, true},
		{"docker defaults to Dockerfile", Configuration{Kind: RunKindDockerBuild, Files: []string{"x"}, BinaryPath: "y"}, "Dockerfile", nil, false},
		{"docker refuses an invalid tag", Configuration{Kind: RunKindDockerRun, Target: "build/Dockerfile", Docker: DockerOptions{Tag: "UPPER CASE"}}, "build/Dockerfile", nil, true},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got, err := NormalizeToolConfiguration(tc.in)
			if (err != nil) != tc.wantErr {
				t.Fatalf("err = %v, wantErr %v", err, tc.wantErr)
			}
			if got.Target != tc.wantTarget || got.Files != nil || got.BinaryPath != "" {
				t.Fatalf("normalized = %+v", got)
			}
			if !tc.wantErr && tc.wantArgs != nil && !slices.Equal(got.ProgramArguments, tc.wantArgs) {
				t.Fatalf("arguments = %v, want %v", got.ProgramArguments, tc.wantArgs)
			}
			if (tc.in.Kind == RunKindMake || tc.in.Kind == RunKindDockerCompose) && got.Docker.Tag != "" {
				t.Fatal("make and compose must drop the Docker options")
			}
			if tc.in.Kind == RunKindDockerBuild && got.Docker.Context != "." {
				t.Fatalf("docker context default = %q", got.Docker.Context)
			}
		})
	}
}

func TestComposeServiceNames(t *testing.T) {
	if !ValidComposeService("api-1.db_x") || ValidComposeService("-bad") || ValidComposeService("") {
		t.Fatal("unexpected ValidComposeService result")
	}
	if got, err := NormalizeComposeArguments([]string{"up", "api", "db"}); err != nil || !slices.Equal(got, []string{"up", "api", "db"}) {
		t.Fatalf("up services = %v, %v", got, err)
	}
	if _, err := NormalizeComposeArguments([]string{"up", "bad name"}); err == nil {
		t.Fatal("an invalid service name must be refused")
	}
}

func TestNormalizeDockerOptions(t *testing.T) {
	good, err := NormalizeDockerOptions(DockerOptions{
		Context: "  ", Tag: " app:dev ", Stage: " builder ",
		BuildArgs: []EnvironmentEntry{{Key: " VERSION ", Value: "1"}, {Key: ""}},
		Ports:     []string{" 8080 ", "127.0.0.1:9000:90/tcp", ""},
		Volumes:   []string{"data:/data:ro"},
	})
	if err != nil {
		t.Fatal(err)
	}
	if good.Context != "." || good.Tag != "app:dev" || good.Stage != "builder" || len(good.BuildArgs) != 1 || good.BuildArgs[0].Key != "VERSION" || !slices.Equal(good.Ports, []string{"8080", "127.0.0.1:9000:90/tcp"}) {
		t.Fatalf("normalized = %+v", good)
	}
	for name, options := range map[string]DockerOptions{
		"stage":     {Stage: "bad stage"},
		"build arg": {BuildArgs: []EnvironmentEntry{{Key: "1BAD"}}},
		"duplicate": {BuildArgs: []EnvironmentEntry{{Key: "A"}, {Key: "A"}}},
		"port":      {Ports: []string{"http"}},
		"volume":    {Volumes: []string{"/etc:/etc"}},
	} {
		if _, err := NormalizeDockerOptions(options); err == nil {
			t.Errorf("%s: expected an error", name)
		}
	}
}

func TestSplitVolume(t *testing.T) {
	cases := []struct {
		volume, host, container, mode string
		ok                            bool
	}{
		{"data:/data", "data", "/data", "", true},
		{" ./cfg : /etc/app : ro ", "./cfg", "/etc/app", "ro", true},
		{"data:/data:rw", "data", "/data", "rw", true},
		{"data", "", "", "", false},
		{"a:b:c:d", "", "", "", false},
		{"data:/data:xx", "", "", "", false},
		{"/abs:/data", "", "", "", false},
		{`\abs:/data`, "", "", "", false},
		{"-v:/data", "", "", "", false},
		{":/data", "", "", "", false},
		{"data:relative", "", "", "", false},
	}
	for _, tc := range cases {
		host, container, mode, err := SplitVolume(tc.volume)
		if (err == nil) != tc.ok || host != tc.host || container != tc.container || mode != tc.mode {
			t.Errorf("SplitVolume(%q) = %q %q %q %v", tc.volume, host, container, mode, err)
		}
	}
}

func TestValidateToolPathsConfinesToTheProject(t *testing.T) {
	root := t.TempDir()
	for _, name := range []string{"Dockerfile", "Makefile"} {
		if err := os.WriteFile(filepath.Join(root, name), []byte("x"), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	cases := []struct {
		name   string
		kind   Kind
		target string
		docker DockerOptions
		ok     bool
	}{
		{"docker inside", RunKindDockerBuild, "Dockerfile", DockerOptions{Context: ".", Volumes: []string{"data:/data"}}, true},
		{"make ignores docker options", RunKindMake, "Makefile", DockerOptions{Context: "../.."}, true},
		{"target outside", RunKindDockerBuild, "../Dockerfile", DockerOptions{Context: "."}, false},
		{"absolute target", RunKindDockerBuild, filepath.Join(root, "Dockerfile"), DockerOptions{Context: "."}, false},
		{"flag target", RunKindMake, "-f", DockerOptions{}, false},
		{"context outside", RunKindDockerBuild, "Dockerfile", DockerOptions{Context: "../other"}, false},
		{"volume outside", RunKindDockerRun, "Dockerfile", DockerOptions{Context: ".", Volumes: []string{"../secrets:/s"}}, false},
		{"volume malformed", RunKindDockerRun, "Dockerfile", DockerOptions{Context: ".", Volumes: []string{"nocolon"}}, false},
	}
	for _, tc := range cases {
		if err := ValidateToolPaths(root, root, tc.kind, tc.target, tc.docker); (err == nil) != tc.ok {
			t.Errorf("%s: err = %v", tc.name, err)
		}
	}
}

func TestDockerArgumentsKeepSecretsOutOfTheCommandLine(t *testing.T) {
	options := DockerOptions{Stage: "prod", NoCache: true, BuildArgs: []EnvironmentEntry{{Key: "VERSION", Value: "1.0"}, {Key: "TOKEN", Value: "s3cret"}}}
	got := DockerBuildArguments("/p/Dockerfile", "app:dev", "/p", options, SecretSet([]string{"TOKEN"}))
	want := []string{"build", "--progress=plain", "-f", "/p/Dockerfile", "-t", "app:dev", "--target", "prod", "--no-cache", "--build-arg", "VERSION=1.0", "--build-arg", "TOKEN", "/p"}
	if !slices.Equal(got, want) {
		t.Fatalf("DockerBuildArguments = %v\nwant %v", got, want)
	}
	if strings.Contains(strings.Join(got, " "), "s3cret") {
		t.Fatal("a secret build arg reached the command line")
	}
}

func TestImageTag(t *testing.T) {
	for name, want := range map[string]string{"My Project!": "my-project:dev", "api.v2": "api.v2:dev", "___": "adomnia-project:dev", "": "adomnia-project:dev"} {
		if got := ImageTag(Session{Project: ToolProject{Name: name}}, DockerOptions{}); got != want {
			t.Errorf("ImageTag(%q) = %q, want %q", name, got, want)
		}
	}
	if got := ImageTag(Session{}, DockerOptions{Tag: "custom:1"}); got != "custom:1" {
		t.Fatalf("explicit tag ignored: %q", got)
	}
}

func TestToolEnvironment(t *testing.T) {
	request := ToolRequest{
		Environment: map[string]string{"PLAIN": "1", "API_KEY": "k"},
		Secrets:     []string{"API_KEY", "BUILD_TOKEN", "UNKNOWN"},
		Docker:      DockerOptions{BuildArgs: []EnvironmentEntry{{Key: "BUILD_TOKEN", Value: "t"}, {Key: "OPEN", Value: "o"}}},
	}
	for _, kind := range []string{"make", "docker-compose"} {
		if got := ToolEnvironment(kind, request); len(got) != 2 || got["PLAIN"] != "1" {
			t.Errorf("%s gets the whole environment, got %v", kind, got)
		}
	}
	got := ToolEnvironment("docker-run", request)
	if len(got) != 2 || got["API_KEY"] != "k" || got["BUILD_TOKEN"] != "t" {
		t.Fatalf("docker must receive only secret values, got %v", got)
	}
}

func writeProjectFile(t *testing.T, root, name, content string) {
	t.Helper()
	path := filepath.Join(root, filepath.FromSlash(name))
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}
}

func TestToolCommandSpecMake(t *testing.T) {
	root := t.TempDir()
	writeProjectFile(t, root, "build/Makefile", "all:\n")
	tools := &Tools{ResolveMake: func(SessionID) (string, error) { return "/usr/bin/make", nil }}
	spec, err := tools.ToolCommandSpec(Session{ID: "s"}, "make", root, "build/Makefile", ToolRequest{ProgramArguments: []string{"test", "V=1"}})
	if err != nil {
		t.Fatal(err)
	}
	file := filepath.Join(root, "build", "Makefile")
	if spec.Executable != "/usr/bin/make" || !slices.Equal(spec.Arguments, []string{"-f", file, "test", "V=1"}) || spec.DisplayCommand != "make -f build/Makefile test V=1" {
		t.Fatalf("spec = %+v", spec)
	}
	if _, err := tools.ToolCommandSpec(Session{}, "make", root, "Missing", ToolRequest{}); err == nil || !strings.Contains(err.Error(), "not found") {
		t.Fatalf("missing Makefile: err = %v", err)
	}
	if _, err := tools.ToolCommandSpec(Session{}, "make", root, "build/Makefile", ToolRequest{ProgramArguments: []string{"--always-make"}}); err == nil {
		t.Fatal("make flags must be refused")
	}
	broken := &Tools{ResolveMake: func(SessionID) (string, error) { return "", errors.New("make not installed") }}
	if _, err := broken.ToolCommandSpec(Session{}, "make", root, "build/Makefile", ToolRequest{}); err == nil || err.Error() != "make not installed" {
		t.Fatalf("resolver error lost: %v", err)
	}
}

func TestResolveDocker(t *testing.T) {
	t.Run("missing CLI", func(t *testing.T) {
		t.Setenv("PATH", t.TempDir())
		if _, err := ResolveDocker(); err == nil || !strings.Contains(err.Error(), "Docker not found") {
			t.Fatalf("err = %v", err)
		}
	})
	t.Run("daemon down", func(t *testing.T) {
		installFakeDocker(t)
		t.Setenv(fakeDockerDaemonEnv, "down")
		if _, err := ResolveDocker(); err == nil || !strings.Contains(err.Error(), "Cannot connect") {
			t.Fatalf("err = %v", err)
		}
	})
	t.Run("ready", func(t *testing.T) {
		binary, calls := installFakeDocker(t)
		got, err := ResolveDocker()
		if err != nil || !strings.EqualFold(filepath.Clean(got), filepath.Clean(binary)) {
			t.Fatalf("ResolveDocker = %q, %v", got, err)
		}
		if line := waitForCall(t, calls, "version"); line != "version --format {{.Server.Version}}" {
			t.Fatalf("probe = %q", line)
		}
	})
}

func TestToolCommandSpecDockerBuildAndCompose(t *testing.T) {
	installFakeDocker(t)
	root := t.TempDir()
	writeProjectFile(t, root, "Dockerfile", "FROM scratch\n")
	writeProjectFile(t, root, "compose.yml", "services: {}\n")
	tools := &Tools{}
	session := Session{ID: "s1", Project: ToolProject{Name: "Shop API", RealPath: root}}

	spec, err := tools.ToolCommandSpec(session, "docker-build", root, "Dockerfile", ToolRequest{Docker: DockerOptions{BuildArgs: []EnvironmentEntry{{Key: "TOKEN", Value: "v"}}}, Secrets: []string{"TOKEN"}})
	if err != nil {
		t.Fatal(err)
	}
	if !slices.Contains(spec.Arguments, "shop-api:dev") || !slices.Contains(spec.Arguments, "TOKEN") || spec.Arguments[len(spec.Arguments)-1] != root {
		t.Fatalf("build spec = %+v", spec)
	}
	if _, err := tools.ToolCommandSpec(session, "docker-build", root, "Dockerfile", ToolRequest{Docker: DockerOptions{Stage: "bad stage"}}); err == nil {
		t.Fatal("invalid options must be refused")
	}

	compose, err := tools.ToolCommandSpec(session, "docker-compose", root, "compose.yml", ToolRequest{ProgramArguments: []string{"up", "db"}})
	if err != nil {
		t.Fatal(err)
	}
	if compose.DisplayCommand != "docker compose -f compose.yml up db" || compose.OnStop == nil {
		t.Fatalf("compose spec = %+v", compose)
	}
	down, err := ComposeCommandSpec(filepath.Join(root, "compose.yml"), "compose.yml", []string{"down", "--volumes"})
	if err != nil || down.OnStop != nil {
		t.Fatalf("compose down needs no stop hook: %+v, %v", down, err)
	}
	if _, err := ComposeCommandSpec(filepath.Join(root, "compose.yml"), "compose.yml", []string{"logs"}); err == nil {
		t.Fatal("unsupported compose command accepted")
	}
}

func TestComposeStopStopsTheStack(t *testing.T) {
	_, calls := installFakeDocker(t)
	root := t.TempDir()
	writeProjectFile(t, root, "docker-compose.yml", "services: {}\n")
	spec, err := ComposeCommandSpec(filepath.Join(root, "docker-compose.yml"), "docker-compose.yml", []string{"up", "api"})
	if err != nil {
		t.Fatal(err)
	}
	spec.OnStop()
	if line := waitForCall(t, calls, "compose -f"); !strings.HasSuffix(line, "stop -t 3 api") {
		t.Fatalf("stop call = %q", line)
	}
}

func TestDockerRunSpec(t *testing.T) {
	_, calls := installFakeDocker(t)
	root := t.TempDir()
	tools := &Tools{}
	request := ToolRequest{
		ProgramArguments: []string{"--serve", "--verbose"},
		Environment:      map[string]string{"B": "2", "A": "1", "TOKEN": "s3cret"},
		Secrets:          []string{"TOKEN"},
		Docker:           DockerOptions{Ports: []string{"8080:80"}, Volumes: []string{"data:/data:ro", "cache:/cache"}},
	}
	spec, name, err := tools.DockerRunSpec(Session{ID: "sess", Project: ToolProject{Name: "web"}}, root, request)
	if err != nil {
		t.Fatal(err)
	}
	joined := strings.Join(spec.Arguments, " ")
	for _, fragment := range []string{
		"run --rm -i --name " + name, "--label adomnia.goide.session=sess", "-p 8080:80",
		"-v " + filepath.Join(root, "data") + ":/data:ro", "-v " + filepath.Join(root, "cache") + ":/cache",
		"-e A=1 -e B=2 -e TOKEN web:dev --serve --verbose",
	} {
		if !strings.Contains(joined, fragment) {
			t.Errorf("arguments %q miss %q", joined, fragment)
		}
	}
	if strings.Contains(joined, "s3cret") || strings.Contains(spec.DisplayCommand, "--serve") || !strings.HasSuffix(spec.DisplayCommand, "<2 container args>") {
		t.Fatalf("display = %q", spec.DisplayCommand)
	}
	spec.OnStop()
	if line := waitForCall(t, calls, "stop"); line != "stop -t 3 "+name {
		t.Fatalf("stop call = %q", line)
	}
	if _, _, err := tools.DockerRunSpec(Session{}, root, ToolRequest{Docker: DockerOptions{Ports: []string{"x"}}}); err == nil {
		t.Fatal("invalid port accepted")
	}
}

type toolRunHarness struct {
	tools    *Tools
	recorded *recordedEvents
	mu       sync.Mutex
	remember []ToolRequest
}

func newToolRunHarness(t *testing.T, authorized bool) *toolRunHarness {
	t.Helper()
	processes, recorded := newManager(t)
	harness := &toolRunHarness{recorded: recorded}
	harness.tools = &Tools{
		Processes: processes,
		Remember: func(_ RunID, request ToolRequest) {
			harness.mu.Lock()
			harness.remember = append(harness.remember, request)
			harness.mu.Unlock()
		},
		Authorized: func(SessionID) bool { return authorized },
	}
	return harness
}

func (h *toolRunHarness) remembered() []ToolRequest {
	h.mu.Lock()
	defer h.mu.Unlock()
	return slices.Clone(h.remember)
}

func TestStartToolRunDockerRunStartsTheContainerAfterTheBuild(t *testing.T) {
	_, calls := installFakeDocker(t)
	root := t.TempDir()
	writeProjectFile(t, root, "Dockerfile", "FROM scratch\n")
	harness := newToolRunHarness(t, true)
	session := Session{ID: "s1", Project: ToolProject{Name: "app", RealPath: root}}

	build, err := harness.tools.StartToolRun(session, "docker-run", root, ToolRequest{Environment: map[string]string{"A": "1"}})
	if err != nil {
		t.Fatal(err)
	}
	if build.Kind != "docker-build" {
		t.Fatalf("the first step is the build, got %q", build.Kind)
	}
	waitForCall(t, calls, "run --rm -i")
	deadline := time.Now().Add(20 * time.Second)
	for len(harness.remembered()) < 2 && time.Now().Before(deadline) {
		time.Sleep(20 * time.Millisecond)
	}
	remembered := harness.remembered()
	if len(remembered) != 2 || remembered[0].Target != "Dockerfile" || remembered[0].Kind != "docker-run" || remembered[0].SessionID != "s1" {
		t.Fatalf("remembered = %+v", remembered)
	}
	if !strings.Contains(harness.recorded.text(build.ID, "stderr"), "container avviato") {
		t.Fatalf("missing notice: %q", harness.recorded.text(build.ID, "stderr"))
	}
}

func TestStartToolRunSkipsTheContainer(t *testing.T) {
	for name, setup := range map[string]struct {
		buildExit  string
		authorized bool
	}{
		"when the build fails":            {"1", true},
		"when the project is not trusted": {"0", false},
	} {
		t.Run(name, func(t *testing.T) {
			_, calls := installFakeDocker(t)
			t.Setenv(fakeDockerBuildEnv, setup.buildExit)
			root := t.TempDir()
			writeProjectFile(t, root, "Dockerfile", "FROM scratch\n")
			harness := newToolRunHarness(t, setup.authorized)
			build, err := harness.tools.StartToolRun(Session{ID: "s", Project: ToolProject{Name: "app", RealPath: root}}, "docker-run", root, ToolRequest{})
			if err != nil {
				t.Fatal(err)
			}
			if !harness.tools.Processes.WaitStopped(build.ID, 30*time.Second) {
				t.Fatal("build did not finish")
			}
			harness.recorded.waitFinished(t)
			for _, line := range fakeDockerCalls(t, calls) {
				if strings.HasPrefix(line, "run ") {
					t.Fatalf("container started: %q", line)
				}
			}
			if got := len(harness.remembered()); got != 1 {
				t.Fatalf("remembered %d requests, want only the build", got)
			}
		})
	}
}

func TestStartToolRunMakeAndCompose(t *testing.T) {
	binary, calls := installFakeDocker(t)
	root := t.TempDir()
	writeProjectFile(t, root, "Makefile", "all:\n")
	writeProjectFile(t, root, "docker-compose.yml", "services: {}\n")
	harness := newToolRunHarness(t, true)
	harness.tools.ResolveMake = func(SessionID) (string, error) { return binary, nil }
	session := Session{ID: "s", Project: ToolProject{Name: "app", RealPath: root}}

	execution, err := harness.tools.StartToolRun(session, "make", root, ToolRequest{ProgramArguments: []string{"lint"}, Environment: map[string]string{"MAKEFLAGS": "-j2"}})
	if err != nil {
		t.Fatal(err)
	}
	if execution.Kind != "make" || !strings.HasPrefix(execution.Command, "make -f Makefile lint") {
		t.Fatalf("make execution = %+v", execution)
	}
	waitForCall(t, calls, "-f "+filepath.Join(root, "Makefile")+" lint")

	// docker-compose with the Dockerfile default falls back to docker-compose.yml.
	compose, err := harness.tools.StartToolRun(session, "docker-compose", root, ToolRequest{})
	if err != nil {
		t.Fatal(err)
	}
	waitForCall(t, calls, "compose -f "+filepath.Join(root, "docker-compose.yml")+" up")
	if err := harness.tools.Processes.Stop(compose.ID); err != nil {
		t.Fatal(err)
	}
	if line := waitForCall(t, calls, "compose -f "+filepath.Join(root, "docker-compose.yml")+" stop"); !strings.HasSuffix(line, "stop -t 3") {
		t.Fatalf("stop call = %q", line)
	}

	for name, request := range map[string]ToolRequest{
		"outside":      {Target: "../Makefile"},
		"bad env name": {Environment: map[string]string{"1X": "y"}},
	} {
		if _, err := harness.tools.StartToolRun(session, "make", root, request); err == nil {
			t.Errorf("%s: expected an error", name)
		}
	}
	if _, err := harness.tools.StartToolRun(session, "docker-build", root, ToolRequest{Docker: DockerOptions{Tag: "BAD TAG"}}); err == nil {
		t.Fatal("invalid docker options accepted")
	}
	if _, err := harness.tools.StartToolRun(session, "docker-build", root, ToolRequest{}); err == nil {
		t.Fatal("a missing Dockerfile must fail")
	}
}

func TestWaitComposeReady(t *testing.T) {
	installFakeDocker(t)
	file := filepath.Join(t.TempDir(), "docker-compose.yml")
	alive := func() bool { return true }

	t.Run("ready", func(t *testing.T) {
		t.Setenv(fakeDockerPSEnv, `[{"Service":"db","State":"running","Health":"healthy"},{"Service":"init","State":"exited","ExitCode":0}]`)
		if err := WaitComposeReady(t.Context(), file, []string{"db"}, alive, func(string) {}); err != nil {
			t.Fatal(err)
		}
	})
	t.Run("failed container", func(t *testing.T) {
		t.Setenv(fakeDockerPSEnv, `{"Service":"db","State":"exited","ExitCode":2}`)
		if err := WaitComposeReady(t.Context(), file, nil, alive, func(string) {}); err == nil || !strings.Contains(err.Error(), "db exited with code 2") {
			t.Fatalf("err = %v", err)
		}
	})
	t.Run("unreadable output", func(t *testing.T) {
		t.Setenv(fakeDockerPSEnv, `{not json`)
		if err := WaitComposeReady(t.Context(), file, nil, alive, func(string) {}); err == nil || !strings.Contains(err.Error(), "could not read") {
			t.Fatalf("err = %v", err)
		}
	})
	t.Run("compose up stopped", func(t *testing.T) {
		t.Setenv(fakeDockerPSEnv, `{"Service":"db","State":"created"}`)
		if err := WaitComposeReady(t.Context(), file, nil, func() bool { return false }, func(string) {}); err == nil || !strings.Contains(err.Error(), "stopped") {
			t.Fatalf("err = %v", err)
		}
	})
	t.Run("timeout names what is still waiting", func(t *testing.T) {
		t.Setenv(fakeDockerPSEnv, `{"Service":"db","State":"running","Health":"starting"}`)
		ctx, cancel := context.WithTimeout(t.Context(), 6*time.Second) // long enough to start the fake docker on a busy computer
		defer cancel()
		var progress []string
		err := WaitComposeReady(ctx, file, nil, alive, func(line string) { progress = append(progress, line) })
		if err == nil || !strings.Contains(err.Error(), "db (starting)") {
			t.Fatalf("err = %v", err)
		}
		if len(progress) != 1 || progress[0] != "Waiting for db (starting)…" {
			t.Fatalf("progress must be reported once per change: %v", progress)
		}
	})
	t.Run("timeout with nothing listed", func(t *testing.T) {
		t.Setenv(fakeDockerPSEnv, ``)
		ctx, cancel := context.WithTimeout(t.Context(), 200*time.Millisecond)
		defer cancel()
		if err := WaitComposeReady(ctx, file, nil, nil, func(string) {}); err == nil || err.Error() != "containers not ready in time" {
			t.Fatalf("err = %v", err)
		}
	})
	t.Run("no docker", func(t *testing.T) {
		t.Setenv("PATH", t.TempDir())
		if err := WaitComposeReady(t.Context(), file, nil, alive, func(string) {}); err == nil {
			t.Fatal("expected an error without docker")
		}
	})
}

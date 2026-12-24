package docker

import (
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

const psTwoContainers = `{"ID":"0123456789abcdef","Names":"adomnia-redis-redis-1","Image":"redis:7","State":"running","Status":"Up 5 minutes (healthy)","Ports":"6379/tcp"}
not json at all
{"ID":"short","Names":"adomnia-redis-other-1","Image":"busybox","State":"exited","Status":"Exited (0) 1 minute ago","Ports":""}
`

func TestGetPresetsSortedAndComplete(t *testing.T) {
	presets := NewDockerLab().GetPresets()
	if len(presets) != len(getPresets()) {
		t.Fatalf("GetPresets returned %d presets, want %d", len(presets), len(getPresets()))
	}
	for i := 1; i < len(presets); i++ {
		if presets[i-1].ID >= presets[i].ID {
			t.Fatalf("presets not sorted by id: %q before %q", presets[i-1].ID, presets[i].ID)
		}
	}
	for _, p := range presets {
		if p.Name == "" || len(p.Services) == 0 {
			t.Errorf("preset %q has no name or services", p.ID)
		}
	}
}

func TestGenerateLabRendersComposeEnvAndReadme(t *testing.T) {
	out := NewDockerLab().GenerateLab([]string{"postgres", "redis", "does-not-exist", "kafka+ui"})

	compose := out.ComposeContent
	for _, want := range []string{
		"# Presets: postgres, redis, does-not-exist, kafka+ui",
		"  postgres:\n    image: postgres:16-alpine\n",
		"      - \"127.0.0.1:${POSTGRES_PORT:-5432}:5432\"",
		"      POSTGRES_DB: \"${POSTGRES_DB:-adomnia}\"",
		"    command: redis-server",
		"    restart: unless-stopped",
		"    healthcheck:\n      test: [\"CMD-SHELL\", \"pg_isready -U ${POSTGRES_USER:-postgres}\"]",
		"      retries: 5",
		"    depends_on:\n      kafka:\n        condition: service_healthy",
		"volumes:\n  postgres_data:\n",
	} {
		if !strings.Contains(compose, want) {
			t.Errorf("compose missing %q\n%s", want, compose)
		}
	}
	if strings.Contains(compose, "does-not-exist:") {
		t.Error("unknown preset produced a service")
	}

	if !strings.Contains(out.EnvContent, "POSTGRES_PORT=5432\n") {
		t.Errorf("env missing POSTGRES_PORT:\n%s", out.EnvContent)
	}
	keys := envKeys(out.EnvContent)
	for i := 1; i < len(keys); i++ {
		if keys[i-1] > keys[i] {
			t.Fatalf("env keys not sorted: %v", keys)
		}
	}

	for _, want := range []string{"- **PostgreSQL** — ", "| postgres |", "## Quick Start"} {
		if !strings.Contains(out.ReadmeContent, want) {
			t.Errorf("readme missing %q\n%s", want, out.ReadmeContent)
		}
	}
}

func envKeys(env string) []string {
	var keys []string
	for line := range strings.SplitSeq(env, "\n") {
		if k, _, ok := strings.Cut(line, "="); ok && !strings.HasPrefix(line, "#") {
			keys = append(keys, k)
		}
	}
	return keys
}

func TestMergePresetsDeduplicates(t *testing.T) {
	a := PresetDef{
		ID:       "a",
		Services: map[string]DockerService{"db": {Image: "a-db"}},
		Volumes:  []string{"v1", "v2"},
		Networks: []string{"net"},
		EnvVars:  map[string]string{"PORT": "1", "A": "a"},
	}
	b := PresetDef{
		ID:       "b",
		Services: map[string]DockerService{"db": {Image: "b-db"}},
		Volumes:  []string{"v2", "v3"},
		Networks: []string{"net", "other"},
		EnvVars:  map[string]string{"PORT": "2", "B": "b"},
	}
	merged := mergePresets([]PresetDef{a, b})

	if merged.services["db"].Image != "a-db" || merged.services["b_db"].Image != "b-db" {
		t.Fatalf("service conflict not prefixed: %+v", merged.services)
	}
	if strings.Join(merged.volumes, ",") != "v1,v2,v3" {
		t.Errorf("volumes = %v", merged.volumes)
	}
	if strings.Join(merged.networks, ",") != "net,other" {
		t.Errorf("networks = %v", merged.networks)
	}
	if merged.env["PORT"] != "1" || merged.env["B"] != "b" {
		t.Errorf("first preset must win env conflicts: %v", merged.env)
	}

	compose := renderCompose([]string{"a", "b"}, mergedLab{
		services: map[string]DockerService{"svc": {Image: "img", Networks: []string{"net"}}},
		networks: []string{"net"},
	})
	for _, want := range []string{"    networks:\n      - net\n", "networks:\n  net:\n    driver: bridge\n"} {
		if !strings.Contains(compose, want) {
			t.Errorf("compose missing %q\n%s", want, compose)
		}
	}
	if strings.Contains(compose, "\nvolumes:") {
		t.Error("empty volumes section rendered")
	}
}

func TestConnectionLabel(t *testing.T) {
	preset := PresetDef{EnvVars: map[string]string{"PG_PORT": "15432", "REF": "${OTHER}"}}
	cases := []struct {
		name  string
		ports []string
		want  string
	}{
		{"no ports", nil, ""},
		{"literal env value", []string{"${PG_PORT}:5432"}, "`localhost:15432`"},
		{"env referencing env", []string{"${REF}:80"}, "`localhost:80`"},
		{"unknown env", []string{"${NOPE}:9000"}, "`localhost:9000`"},
		{"env with default", []string{"${PG_PORT:-5432}:5432"}, "`localhost:15432`"},
		{"env with default not in preset env", []string{"${NOPE:-9000}:9000"}, "`localhost:9000`"},
		{"host IP with env default", []string{"127.0.0.1:${PG_PORT:-5432}:5432"}, "`localhost:15432`"},
		{"host IP with udp protocol", []string{"127.0.0.1:${PG_PORT:-5432}:5432/udp"}, "`localhost:15432`"},
		{"plain mapping", []string{"8080:80"}, "`localhost:8080`"},
		{"no colon", []string{"8080"}, ""},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := connectionLabel(preset, DockerService{Ports: tc.ports}); got != tc.want {
				t.Fatalf("connectionLabel = %q, want %q", got, tc.want)
			}
		})
	}
}

// F-e1453ba4cc: le password di default dei preset (postgres, root, admin, guest…) sono
// pubbliche; ogni lab generato deve avere password casuali nel .env, mentre porte e
// nomi utente restano quelli del preset.
func TestGenerateLabRandomizesPasswords(t *testing.T) {
	lab := NewDockerLab()
	ids := []string{"postgres", "mysql", "mongodb", "redis", "rabbitmq", "grafana"}
	first := lab.GenerateLab(ids)
	second := lab.GenerateLab(ids)

	knownDefaults := map[string]bool{
		"postgres": true, "root": true, "adomnia": true,
		"admin": true, "redis": true, "guest": true,
	}
	for _, key := range []string{
		"POSTGRES_PASSWORD", "MYSQL_ROOT_PASSWORD", "MYSQL_PASSWORD",
		"MONGO_PASSWORD", "REDIS_PASSWORD", "RABBITMQ_PASSWORD", "GRAFANA_PASSWORD",
	} {
		v1, v2 := envValue(first.EnvContent, key), envValue(second.EnvContent, key)
		if v1 == "" {
			t.Errorf("%s missing from generated .env", key)
			continue
		}
		if knownDefaults[v1] {
			t.Errorf("%s keeps the public default %q", key, v1)
		}
		if len(v1) < 20 {
			t.Errorf("%s too short to be a generated password: %q", key, v1)
		}
		if v1 == v2 {
			t.Errorf("%s is not random across generations: %q", key, v1)
		}
	}
	for key, want := range map[string]string{
		"POSTGRES_PORT": "5432", "POSTGRES_USER": "postgres", "POSTGRES_DB": "adomnia",
		"MYSQL_PORT": "3306", "REDIS_PORT": "6379", "GRAFANA_USER": "admin",
	} {
		if got := envValue(first.EnvContent, key); got != want {
			t.Errorf("non-password var %s = %q, want %q", key, got, want)
		}
	}
}

func envValue(env, key string) string {
	for line := range strings.SplitSeq(env, "\n") {
		if k, v, ok := strings.Cut(line, "="); ok && k == key {
			return v
		}
	}
	return ""
}

// Il .env scritto da LabUp contiene le password casuali (non i default pubblici) ed è
// leggibile solo dal proprietario (0600; su Windows i bit di permesso non sono applicati).
func TestLabUpWritesRandomizedEnvFile(t *testing.T) {
	home, _ := useFakeDocker(t)
	if _, err := NewDockerLab().LabUp([]string{"redis"}); err != nil {
		t.Fatalf("LabUp: %v", err)
	}
	envPath := filepath.Join(home, ".adomnia", "labs", "adomnia-redis", ".env")
	data, err := os.ReadFile(envPath)
	if err != nil {
		t.Fatalf("read .env: %v", err)
	}
	password := envValue(string(data), "REDIS_PASSWORD")
	if password == "" || password == "redis" || len(password) < 20 {
		t.Errorf("REDIS_PASSWORD nel .env non è una password generata: %q", password)
	}
	if runtime.GOOS != "windows" {
		info, err := os.Stat(envPath)
		if err != nil {
			t.Fatalf("stat .env: %v", err)
		}
		if info.Mode().Perm() != 0o600 {
			t.Errorf(".env permessi = %o, want 600", info.Mode().Perm())
		}
	}
}

func TestSmallHelpers(t *testing.T) {
	if got := labProjectName([]string{"kafka+ui", "my svc"}); got != "adomnia-kafka-ui-my-svc" {
		t.Errorf("labProjectName = %q", got)
	}
	if got := yamlString(`a"b\c`); got != `"a\"b\\c"` {
		t.Errorf("yamlString = %s", got)
	}
	if got := strings.Join(quoteAll([]string{"a", "b"}), ","); got != `"a","b"` {
		t.Errorf("quoteAll = %s", got)
	}
	if got := (DockerLabError{Code: "c", Message: "m"}).Error(); got != "m" {
		t.Errorf("Error() = %q", got)
	}
	if got := (DockerLabError{Code: "c"}).Error(); got != "c" {
		t.Errorf("Error() without message = %q", got)
	}
	if e := dockerDaemonError("  boom \n"); e.Code != "docker_daemon_not_running" || e.Details != "boom" {
		t.Errorf("dockerDaemonError = %+v", e)
	}
}

func TestIsDockerDaemonUnavailable(t *testing.T) {
	cases := []struct {
		output string
		err    error
		want   bool
	}{
		{"Cannot connect to the Docker daemon at unix:///var/run/docker.sock", nil, true},
		{"", errors.New("error during connect: open //./pipe/docker_engine"), true},
		{"dockerDesktopLinuxEngine: The system cannot find the file", nil, true},
		{"Docker Desktop is not running", nil, true},
		{"manifest unknown", errors.New("exit status 1"), false},
		{"", nil, false},
	}
	for _, tc := range cases {
		if got := isDockerDaemonUnavailable(tc.output, tc.err); got != tc.want {
			t.Errorf("isDockerDaemonUnavailable(%q, %v) = %v, want %v", tc.output, tc.err, got, tc.want)
		}
	}
}

func TestWriteLabSupportFiles(t *testing.T) {
	dir := t.TempDir()
	existing := filepath.Join(dir, "prometheus.yml")
	if err := os.WriteFile(existing, []byte("custom"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := writeLabSupportFiles(dir, []string{"mock-server", "otel", "prometheus", "unknown"}); err != nil {
		t.Fatalf("writeLabSupportFiles: %v", err)
	}
	for _, name := range []string{"mock-db.json", "otel-config.yaml"} {
		if data, err := os.ReadFile(filepath.Join(dir, name)); err != nil || len(data) == 0 {
			t.Errorf("%s not written: %v", name, err)
		}
	}
	if data, _ := os.ReadFile(existing); string(data) != "custom" {
		t.Errorf("existing prometheus.yml overwritten: %q", data)
	}

	empty := t.TempDir()
	if err := writeLabSupportFiles(empty, []string{"postgres"}); err != nil {
		t.Fatal(err)
	}
	if entries, _ := os.ReadDir(empty); len(entries) != 0 {
		t.Errorf("postgres needs no support files, got %d", len(entries))
	}
}

func TestLabUpRunsComposeSequence(t *testing.T) {
	home, calls := useFakeDocker(t)
	res, err := NewDockerLab().LabUp([]string{"mock-server"})
	if err != nil {
		t.Fatalf("LabUp: %v", err)
	}
	if res.ProjectName != "adomnia-mock-server" {
		t.Errorf("project = %q", res.ProjectName)
	}
	wantDir := filepath.Join(home, ".adomnia", "labs", "adomnia-mock-server")
	if res.Dir != wantDir {
		t.Errorf("dir = %q, want %q", res.Dir, wantDir)
	}
	for _, name := range []string{"docker-compose.yml", ".env", "mock-db.json"} {
		if _, err := os.Stat(filepath.Join(wantDir, name)); err != nil {
			t.Errorf("%s missing: %v", name, err)
		}
	}
	if !strings.Contains(res.Output, "up -d --remove-orphans") {
		t.Errorf("output = %q", res.Output)
	}
	got := calls()
	wantPrefixes := []string{"compose version", "info --format", "compose -f", "compose -f", "compose -f"}
	wantSuffixes := []string{"", "", "config --quiet", "pull", "up -d --remove-orphans"}
	if len(got) != len(wantPrefixes) {
		t.Fatalf("docker calls = %q", got)
	}
	for i := range got {
		if !strings.HasPrefix(got[i], wantPrefixes[i]) || !strings.HasSuffix(got[i], wantSuffixes[i]) {
			t.Errorf("call %d = %q", i, got[i])
		}
	}
}

func TestLabUpMapsFailures(t *testing.T) {
	cases := []struct {
		name     string
		failOn   string
		output   string
		wantCode string
	}{
		{"compose missing", "compose version", "unknown command", "docker_compose_missing"},
		{"daemon down at info", "info --format", "Cannot connect to the Docker daemon", "docker_daemon_not_running"},
		{"info other error", "info --format", "permission denied", "docker_daemon_not_running"},
		{"invalid compose", "config --quiet", "yaml: line 3", "invalid_compose_file"},
		{"pull failure", " pull", "manifest unknown", "image_pull_failure"},
		{"pull daemon down", " pull", "error during connect", "docker_daemon_not_running"},
		{"up failure", "up -d", "port is already allocated", "compose_up_failure"},
		{"up daemon down", "up -d", "daemon is not running", "docker_daemon_not_running"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			useFakeDocker(t)
			t.Setenv(fakeDockerFailEnv, tc.failOn)
			t.Setenv(fakeDockerFailOutputEnv, tc.output)
			_, err := NewDockerLab().LabUp([]string{"redis"})
			var labErr DockerLabError
			if !errors.As(err, &labErr) {
				t.Fatalf("LabUp error = %v, want DockerLabError", err)
			}
			if labErr.Code != tc.wantCode {
				t.Errorf("code = %q, want %q", labErr.Code, tc.wantCode)
			}
			if !strings.Contains(labErr.Details, tc.output) {
				t.Errorf("details %q do not carry docker output %q", labErr.Details, tc.output)
			}
		})
	}
}

func TestLabUpWithoutDockerCLI(t *testing.T) {
	useFakeDocker(t)
	t.Setenv("PATH", t.TempDir())
	_, err := NewDockerLab().LabUp([]string{"redis"})
	var labErr DockerLabError
	if !errors.As(err, &labErr) || labErr.Code != "docker_cli_missing" {
		t.Fatalf("LabUp without docker = %v", err)
	}
}

func TestLabUpFailsWhenLabDirCannotBeCreated(t *testing.T) {
	home, _ := useFakeDocker(t)
	// A file where the .adomnia directory should be makes MkdirAll fail.
	if err := os.WriteFile(filepath.Join(home, ".adomnia"), []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := NewDockerLab().LabUp([]string{"redis"}); err == nil || !strings.Contains(err.Error(), "lab directory") {
		t.Fatalf("LabUp error = %v", err)
	}
}

func TestLabStatusParsesDockerPs(t *testing.T) {
	_, calls := useFakeDocker(t)
	t.Setenv(fakeDockerPsEnv, psTwoContainers)
	got, err := NewDockerLab().LabStatus("adomnia-redis")
	if err != nil {
		t.Fatalf("LabStatus: %v", err)
	}
	if len(got) != 2 {
		t.Fatalf("containers = %+v", got)
	}
	first := got[0]
	if first.ID != "0123456789ab" || !first.Running || first.Health != "healthy" || first.Name != "adomnia-redis-redis-1" {
		t.Errorf("first container = %+v", first)
	}
	if got[1].ID != "short" || got[1].Running || got[1].Health != "" {
		t.Errorf("second container = %+v", got[1])
	}
	if c := calls(); len(c) != 1 || !strings.Contains(c[0], "label=com.docker.compose.project=adomnia-redis") {
		t.Errorf("docker calls = %q", c)
	}

	t.Setenv(fakeDockerFailEnv, "ps")
	if _, err := NewDockerLab().LabStatus("adomnia-redis"); err == nil {
		t.Fatal("LabStatus ignored docker ps failure")
	}
}

func TestLabDownLogsAndList(t *testing.T) {
	_, calls := useFakeDocker(t)
	lab := NewDockerLab()

	out, err := lab.LabDown("adomnia-redis")
	if err != nil || !strings.Contains(out, "compose -p adomnia-redis down --remove-orphans") {
		t.Fatalf("LabDown = %q, %v", out, err)
	}
	out, err = lab.LabLogs("adomnia-redis", 50)
	if err != nil || !strings.Contains(out, "logs --no-color --tail 50") {
		t.Fatalf("LabLogs = %q, %v", out, err)
	}

	t.Setenv(fakeDockerLsEnv, `[{"Name":"adomnia-redis","Status":"running(1)","ConfigFiles":"/x/docker-compose.yml"},{"Name":"other","Status":"running(2)"}]`)
	labs, err := lab.LabList()
	if err != nil {
		t.Fatalf("LabList: %v", err)
	}
	if len(labs) != 1 || labs[0].ProjectName != "adomnia-redis" || labs[0].Status != "running(1)" || labs[0].ConfigFiles != "/x/docker-compose.yml" {
		t.Fatalf("LabList = %+v", labs)
	}
	if len(calls()) != 3 {
		t.Errorf("docker calls = %q", calls())
	}

	t.Setenv(fakeDockerLsEnv, "not json")
	if _, err := lab.LabList(); err == nil || !strings.Contains(err.Error(), "parse") {
		t.Fatalf("LabList bad json = %v", err)
	}

	t.Setenv(fakeDockerFailEnv, "adomnia-redis")
	t.Setenv(fakeDockerFailOutputEnv, "no such project")
	if out, err := lab.LabDown("adomnia-redis"); err == nil || out != "no such project" {
		t.Fatalf("LabDown failure = %q, %v", out, err)
	}
	if _, err := lab.LabLogs("adomnia-redis", 10); err == nil {
		t.Fatal("LabLogs ignored failure")
	}
	t.Setenv(fakeDockerFailEnv, "compose ls")
	if _, err := lab.LabList(); err == nil {
		t.Fatal("LabList ignored failure")
	}
}

func TestLabRestartAndExecOnlyTouchLabContainers(t *testing.T) {
	_, calls := useFakeDocker(t)
	t.Setenv(fakeDockerPsEnv, psTwoContainers)
	lab := NewDockerLab()

	out, err := lab.LabRestart("adomnia-redis", "")
	if err != nil || !strings.Contains(out, "compose -p adomnia-redis restart") {
		t.Fatalf("LabRestart all = %q, %v", out, err)
	}
	out, err = lab.LabRestart("adomnia-redis", "0123456789ab")
	if err != nil || out != "ok: restart 0123456789ab" {
		t.Fatalf("LabRestart one = %q, %v", out, err)
	}
	if _, err := lab.LabRestart("adomnia-redis", "foreign"); err == nil || !strings.Contains(err.Error(), "not part of") {
		t.Fatalf("LabRestart foreign = %v", err)
	}

	out, err = lab.LabExec("adomnia-redis", "short", "  ls /data  ")
	if err != nil || out != "ran ls /data in short" {
		t.Fatalf("LabExec = %q, %v", out, err)
	}
	if _, err := lab.LabExec("adomnia-redis", "foreign", "ls"); err == nil {
		t.Fatal("LabExec ran in a foreign container")
	}
	if _, err := lab.LabExec("adomnia-redis", "short", " "); err == nil {
		t.Fatal("LabExec accepted an empty command")
	}
	if _, err := lab.LabExec("postgres", "short", "ls"); err == nil {
		t.Fatal("LabExec accepted a non-lab project")
	}
	for _, c := range calls() {
		if strings.Contains(c, "foreign") {
			t.Errorf("docker invoked for a foreign container: %q", c)
		}
	}

	t.Setenv(fakeDockerFailEnv, "exec")
	t.Setenv(fakeDockerFailOutputEnv, "sh: not found")
	if out, err := lab.LabExec("adomnia-redis", "short", "ls"); err == nil || out != "sh: not found" {
		t.Fatalf("LabExec failure = %q, %v", out, err)
	}
	t.Setenv(fakeDockerFailEnv, "restart")
	if _, err := lab.LabRestart("adomnia-redis", ""); err == nil {
		t.Fatal("LabRestart ignored failure")
	}
	t.Setenv(fakeDockerFailEnv, "ps")
	if _, err := lab.LabRestart("adomnia-redis", "short"); err == nil {
		t.Fatal("LabRestart ignored docker ps failure")
	}
}

func TestPresetPortsBindLoopbackOnly(t *testing.T) {
	for id, preset := range getPresets() {
		for name, service := range preset.Services {
			for _, port := range service.Ports {
				if !strings.HasPrefix(port, "127.0.0.1:") {
					t.Errorf("preset %q service %q publishes %q on all interfaces", id, name, port)
				}
			}
		}
	}
}

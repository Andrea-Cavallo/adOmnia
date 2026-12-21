package remote

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"unicode/utf16"
)

func TestMain(m *testing.M) {
	if os.Getenv("ADOMNIA_SUBB_REMOTE_FAKE") == "1" && len(os.Args) > 1 {
		switch os.Args[1] {
		case "inspect":
			if os.Getenv("ADOMNIA_SUBB_REMOTE_INSPECT_BAD") == "1" {
				_, _ = os.Stdout.WriteString("not-json")
			} else {
				_, _ = os.Stdout.WriteString(`{"Name":"/web","Config":{"Image":"nginx"},"State":{"Running":true},"Mounts":[{"Source":"/run/desktop/mnt/host/c/Projects","Destination":"/workspaces"},{"Source":"/mnt/c/Projects/Orders","Destination":"/deeper"}],"NetworkSettings":{"Ports":{"80/tcp":[{"HostIp":"127.0.0.1","HostPort":"8080"}],"443/tcp":[{"HostIp":"0.0.0.0","HostPort":"8443"}]}}}`)
			}
		case "ps":
			_, _ = os.Stdout.WriteString("web\napi\nbad name!\n\n")
		case "-l":
			text := "\ufeffUbuntu\n docker-desktop\nDocker-Desktop-Data\nDebian\n"
			units := utf16.Encode([]rune(text))
			out := make([]byte, 0, len(units)*2)
			for _, unit := range units {
				out = append(out, byte(unit), byte(unit>>8))
			}
			_, _ = os.Stdout.Write(out)
		}
		os.Exit(0)
	}
	os.Exit(m.Run())
}

func copySelfAs(t *testing.T, dir, name string) string {
	t.Helper()
	data, err := os.ReadFile(os.Args[0])
	if err != nil {
		t.Fatalf("read test binary: %v", err)
	}
	path := filepath.Join(dir, name)
	if err := os.WriteFile(path, data, 0o755); err != nil {
		t.Fatalf("write fake %s: %v", name, err)
	}
	return path
}

func TestSubbRemoteValidateLabelRootWrap(t *testing.T) {
	// WSL targets are only accepted on Windows.
	if err := (Target{Kind: KindWSL, Name: "Ubuntu"}).Validate(); (err == nil) != (runtime.GOOS == "windows") {
		t.Fatalf("WSL target validation = %v", err)
	}
	if (Target{Kind: KindSSH, Name: "box", Directory: "/srv"}).Validate() != nil {
		t.Fatal("valid SSH target rejected")
	}
	if (Target{Kind: KindContainer, Name: "dev", Directory: "/workspace", User: "vscode"}).Validate() != nil {
		t.Fatal("valid container target rejected")
	}
	bad := []Target{
		{Kind: KindSSH, Name: "box", Directory: "/srv", User: "me"},
		{Kind: KindSSH, Name: "box", Directory: "/srv", DevContainerConfig: "/cfg"},
		{Kind: KindContainer, Name: "dev", Directory: "/w", User: "-bad"},
		{Kind: KindSSH, Name: "box", Directory: "/srv\nx"},
		{Kind: KindSSH, Name: "bad name", Directory: "/srv"},
	}
	for _, target := range bad {
		if target.Validate() == nil {
			t.Errorf("target should be rejected: %+v", target)
		}
	}
	if got := (Target{Kind: KindWSL, Name: "Ubuntu"}).Label(); got != "Ubuntu (WSL)" {
		t.Fatalf("WSL label = %q", got)
	}
	if got := (Target{Kind: KindSSH, Name: "box"}).Label(); got != "box (SSH)" {
		t.Fatalf("SSH label = %q", got)
	}
	if got := (Target{Kind: KindContainer, Name: "dev"}).Label(); got != "dev (container)" {
		t.Fatalf("container label = %q", got)
	}
	if root, err := (Target{Kind: KindContainer, Name: "dev", Directory: "/workspace/./app"}).RemoteRoot("C:\\x"); err != nil || root != "/workspace/app" {
		t.Fatalf("RemoteRoot directory = %q %v", root, err)
	}
	if _, err := (Target{Kind: KindContainer, Name: "dev"}).RemoteRoot("C:\\x"); err == nil {
		t.Fatal("non-WSL without directory must fail")
	}
	if root, err := (Target{Kind: KindContainer, Name: "dev", Directory: "/workspace"}).Wrap("C:\\root", "go", nil, "relative/dir", nil); err == nil || root.Executable != "" {
		t.Fatal("working directory outside project must fail")
	}
	if _, err := (Target{Kind: KindContainer, Name: "dev"}).Wrap("C:\\root", "go", nil, "C:\\root", nil); err == nil {
		t.Fatal("target without remote root must fail")
	}
	if _, err := (Target{Kind: KindContainer, Name: "dev", Directory: "/workspace"}).Wrap("C:\\root", "go", nil, "C:\\root", map[string]string{"bad-name": "x"}); err == nil || !strings.Contains(err.Error(), "invalid variable") {
		t.Fatalf("invalid env key = %v", err)
	}
	// WSL wraps via wsl.exe and passes WSLENV when variables are present.
	if runtime.GOOS == "windows" {
		root := `C:\work\proj`
		command, err := (Target{Kind: KindWSL, Name: "Ubuntu"}).Wrap(root, `C:\work\proj\bin\app.exe`, []string{"--dir=" + root + `\sub`}, root, map[string]string{"B": "2", "A": "1"})
		if err != nil {
			t.Fatal(err)
		}
		if command.Executable != "wsl.exe" {
			t.Fatalf("WSL executable = %q", command.Executable)
		}
		joined := strings.Join(command.Environment, ",")
		if !strings.Contains(joined, "A=1") || !strings.Contains(joined, "B=2") || !strings.Contains(joined, "WSLENV=A/u:B/u") {
			t.Fatalf("WSL environment = %v", command.Environment)
		}
		if !strings.Contains(command.Arguments[len(command.Arguments)-1], "/mnt/c/work/proj/bin/app.exe") {
			t.Fatalf("WSL script = %s", command.Arguments[len(command.Arguments)-1])
		}
	}
	// Docker exec with a user.
	command, err := (Target{Kind: KindContainer, Name: "dev", Directory: "/workspace", User: "vscode"}).Wrap("C:\\root", "go", nil, "C:\\root", map[string]string{"K": "v"})
	if err != nil {
		t.Fatal(err)
	}
	if !containsPair(command.Arguments, "--user", "vscode") || !containsPair(command.Arguments, "-e", "K") {
		t.Fatalf("docker args = %v", command.Arguments)
	}
	// Dev container CLI path.
	dir := t.TempDir()
	if runtime.GOOS == "windows" {
		t.Setenv("PATHEXT", ".COM;.EXE;.BAT;.CMD")
		copySelfAs(t, dir, "devcontainer.exe")
		t.Setenv("PATH", dir)
		devTarget := Target{Kind: KindContainer, Name: "dev", Directory: "/workspace", DevContainerConfig: "/cfg/devcontainer.json"}
		cmd, err := devTarget.Wrap("C:\\root", "go", nil, "C:\\root", map[string]string{"K": "v"})
		if err != nil {
			t.Fatal(err)
		}
		joined := strings.Join(cmd.Arguments, " ")
		if !strings.Contains(joined, "exec --workspace-folder") || !strings.Contains(joined, "--config /cfg/devcontainer.json") || !strings.Contains(joined, "--remote-env K=v") {
			t.Fatalf("devcontainer args = %v", cmd.Arguments)
		}
	}
}

func containsPair(list []string, a, b string) bool {
	for i := 0; i+1 < len(list); i++ {
		if list[i] == a && list[i+1] == b {
			return true
		}
	}
	return false
}

func TestSubbRemoteDiscoverWithFakeTools(t *testing.T) {
	if runtime.GOOS != "windows" {
		t.Skip("fake exe discovery relies on Windows executable names")
	}
	t.Setenv("ADOMNIA_SUBB_REMOTE_FAKE", "1")
	dir := t.TempDir()
	copySelfAs(t, dir, "docker.exe")
	copySelfAs(t, dir, "wsl.exe")
	t.Setenv("PATH", dir+string(os.PathListSeparator)+os.Getenv("PATH"))
	t.Setenv("PATHEXT", ".COM;.EXE;.BAT;.CMD")

	t.Setenv("PATHEXT", ".COM;.EXE;.BAT;.CMD")
	// Restrict PATH to our fake dir only so wsl.exe/docker resolve to copies.
	t.Setenv("PATH", dir)
	home := t.TempDir()
	t.Setenv("USERPROFILE", home)
	t.Setenv("HOME", home)
	if err := os.MkdirAll(filepath.Join(home, ".ssh"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(home, ".ssh", "config"), []byte("Host gpu-box\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	targets := Discover(context.Background())
	counts := map[string]int{}
	for _, target := range targets {
		counts[target.Kind]++
	}
	if counts[KindWSL] != 2 || counts[KindSSH] != 1 || counts[KindContainer] != 2 {
		t.Fatalf("Discover targets = %+v counts=%v", targets, counts)
	}
	for _, target := range targets {
		if target.Kind == KindWSL && (target.Name == "docker-desktop" || strings.HasPrefix(strings.ToLower(target.Name), "docker-desktop")) {
			t.Fatalf("internal Docker distro leaked: %+v", target)
		}
	}
	distros := WSLDistributions(context.Background())
	if len(distros) != 2 || distros[0] != "Ubuntu" || distros[1] != "Debian" {
		t.Fatalf("WSLDistributions = %v", distros)
	}
	containers := Containers(context.Background())
	if len(containers) != 2 || containers[0] != "web" || containers[1] != "api" {
		t.Fatalf("Containers = %v", containers)
	}

	info, err := InspectContainer(context.Background(), "web", `C:\Projects\Orders\Sub`)
	if err != nil {
		t.Fatal(err)
	}
	if info.Name != "web" || info.Image != "nginx" || !info.Running || info.ProjectDirectory != "/deeper/Sub" {
		t.Fatalf("InspectContainer = %+v", info)
	}
	if len(info.Ports) != 2 || info.Ports[0].Port != "8443" || info.Ports[1].Port != "8080" {
		t.Fatalf("ports sorted = %+v", info.Ports)
	}
	t.Setenv("ADOMNIA_SUBB_REMOTE_INSPECT_BAD", "1")
	if _, err := InspectContainer(context.Background(), "web", `C:\Projects`); err == nil {
		t.Fatal("invalid inspect output must fail")
	}
}

func TestSubbRemoteFoldAndConcat(t *testing.T) {
	// indexFold behaves case-insensitively on Windows and literally elsewhere.
	got := indexFold("C:\\Root\\Sub", "c:\\root")
	if runtime.GOOS == "windows" {
		if got != 0 {
			t.Fatalf("indexFold windows = %d", got)
		}
	} else if got != -1 {
		t.Fatalf("indexFold posix = %d", got)
	}
	_ = exec.Command
}

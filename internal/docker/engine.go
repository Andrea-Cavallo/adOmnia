package docker

import (
	"context"
	"os/exec"
	"strings"
	"time"

	"github.com/Andrea-Cavallo/adOmnia/internal/procutil"
)

func runDockerCommand(ctx context.Context, dir string, args ...string) ([]byte, error) {
	cmd := procutil.CommandContext(ctx, "docker", args...)
	cmd.Dir = dir
	return cmd.CombinedOutput()
}

func ensureDockerReady() error {
	if _, err := exec.LookPath("docker"); err != nil {
		return DockerLabError{
			Code:    "docker_cli_missing",
			Message: "Docker CLI is not installed or is not available on PATH.",
			Details: err.Error(),
		}
	}

	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()

	if out, err := runDockerCommand(ctx, "", "compose", "version"); err != nil {
		return DockerLabError{
			Code:    "docker_compose_missing",
			Message: "Docker Compose is not available. Install Docker Compose v2 and retry.",
			Details: strings.TrimSpace(string(out)),
		}
	}

	if out, err := runDockerCommand(ctx, "", "info", "--format", "{{json .ServerVersion}}"); err != nil {
		if isDockerDaemonUnavailable(string(out), err) {
			return dockerDaemonError(string(out))
		}
		return DockerLabError{
			Code:    "docker_daemon_not_running",
			Message: "Docker daemon is not running. Start Docker Desktop and retry.",
			Details: strings.TrimSpace(string(out)),
		}
	}

	return nil
}

func dockerDaemonError(details string) DockerLabError {
	return DockerLabError{
		Code:    "docker_daemon_not_running",
		Message: "Docker Desktop is not running. Start Docker Desktop and retry.",
		Details: strings.TrimSpace(details),
	}
}

func isDockerDaemonUnavailable(output string, err error) bool {
	text := strings.ToLower(output)
	if err != nil {
		text += "\n" + strings.ToLower(err.Error())
	}
	return strings.Contains(text, "dockerdesktoplinuxengine") ||
		strings.Contains(text, "docker desktop is not running") ||
		strings.Contains(text, "daemon is not running") ||
		strings.Contains(text, "cannot connect to the docker daemon") ||
		strings.Contains(text, "error during connect") ||
		strings.Contains(text, "open //./pipe/docker")
}

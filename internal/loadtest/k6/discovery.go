package k6

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"regexp"
	"strings"
	"sync"
	"time"

	ideprocess "github.com/Andrea-Cavallo/adOmnia/internal/ide/process"
	"github.com/Andrea-Cavallo/adOmnia/internal/procutil"
)

const (
	versionTimeout        = 10 * time.Second
	versionWaitDelay      = time.Second
	maxVersionOutputBytes = 64 * 1024
)

var versionLine = regexp.MustCompile(`k6 (v\d+\.\d+\.\d+\S*)`)

// Discover resolves configured or PATH discovery and verifies the binary with a bounded
// "k6 version" probe. The caller must authorize process execution before calling it.
func Discover(ctx context.Context, configuredPath string) Info {
	if ctx == nil {
		return Info{Error: "k6 discovery needs a context"}
	}
	path, err := resolveBinaryPath(configuredPath)
	info := Info{Path: path}
	if err != nil {
		info.Error = err.Error()
		return info
	}
	version, err := readVersion(ctx, path)
	if err != nil {
		info.Error = err.Error()
		return info
	}
	info.Found = true
	info.Version = version
	return info
}

func resolveBinaryPath(configuredPath string) (string, error) {
	path := strings.TrimSpace(configuredPath)
	if path == "" {
		found, err := exec.LookPath("k6")
		if err != nil {
			return "", errors.New("k6 is not installed or not on the PATH")
		}
		return found, nil
	}
	if strings.ContainsRune(path, '\x00') {
		return path, errors.New("the k6 path contains a NUL byte")
	}
	info, err := os.Stat(path)
	if err != nil || info.IsDir() || !info.Mode().IsRegular() {
		return path, errors.New("there is no k6 program at this path")
	}
	return path, nil
}

func readVersion(ctx context.Context, path string) (string, error) {
	versionCtx, cancel := context.WithTimeout(ctx, versionTimeout)
	defer cancel()
	command := procutil.CommandContext(versionCtx, path, "version")
	command.Env = append(os.Environ(), "K6_NO_USAGE_REPORT=true")
	command.WaitDelay = versionWaitDelay
	procutil.ConfigureChild(command)
	command.Cancel = func() error { return ideprocess.TerminateTree(command) }
	output := &limitedBuffer{limit: maxVersionOutputBytes}
	command.Stdout = output
	command.Stderr = output
	if err := command.Run(); err != nil {
		if versionCtx.Err() != nil {
			return "", fmt.Errorf("k6 version check: %w", versionCtx.Err())
		}
		return "", fmt.Errorf("k6 version check failed: %w", err)
	}
	if output.Truncated() {
		return "", errors.New("k6 version output exceeded 64 KiB")
	}
	match := versionLine.FindStringSubmatch(output.String())
	if match == nil {
		return "", errors.New("this program does not look like k6")
	}
	return match[1], nil
}

type limitedBuffer struct {
	mu        sync.Mutex
	buffer    bytes.Buffer
	limit     int
	truncated bool
}

func (b *limitedBuffer) Write(data []byte) (int, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	remaining := b.limit - b.buffer.Len()
	if remaining > 0 {
		kept := min(len(data), remaining)
		_, _ = b.buffer.Write(data[:kept]) // bytes.Buffer writes never fail
	}
	if len(data) > remaining {
		b.truncated = true
	}
	return len(data), nil
}

func (b *limitedBuffer) String() string {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.buffer.String()
}

func (b *limitedBuffer) Truncated() bool {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.truncated
}

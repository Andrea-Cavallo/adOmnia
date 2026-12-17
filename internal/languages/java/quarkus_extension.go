package java

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"

	"github.com/Andrea-Cavallo/adOmnia/internal/procutil"
)

var extensionID = regexp.MustCompile(`^[a-zA-Z0-9][a-zA-Z0-9_.-]*(:[a-zA-Z0-9][a-zA-Z0-9_.-]*){0,2}$`)

// PreviewQuarkusExtension runs Maven on a disposable manifest. The caller owns
// authorization and applying the returned text to the original editor revision.
func PreviewQuarkusExtension(ctx context.Context, content, extension string, env []string) (string, error) {
	if len(extension) > 256 || !extensionID.MatchString(extension) {
		return "", fmt.Errorf("enter one extension name or Maven coordinate")
	}
	if !strings.Contains(content, "io.quarkus") {
		return "", fmt.Errorf("expected a Quarkus pom.xml")
	}
	if _, err := ParsePomDependencies([]byte(content)); err != nil {
		return "", err
	}
	dir, err := os.MkdirTemp("", "adomnia-quarkus-*")
	if err != nil {
		return "", err
	}
	defer os.RemoveAll(dir)
	path := filepath.Join(dir, "pom.xml")
	if err = os.WriteFile(path, []byte(content), 0600); err != nil {
		return "", err
	}
	cmd := procutil.CommandContext(ctx, "mvn", "-B", "-N", "-ntp", "quarkus:add-extension", "-Dextensions="+extension)
	cmd.Dir, cmd.Env = dir, env
	out, err := cmd.CombinedOutput()
	if ctx.Err() != nil {
		return "", ctx.Err()
	}
	if err != nil {
		message := string(out)
		if len(message) > 2000 {
			message = message[len(message)-2000:]
		}
		return "", fmt.Errorf("Maven preview failed: %w\n%s", err, message)
	}
	info, err := os.Lstat(path)
	if err != nil || !info.Mode().IsRegular() || info.Size() > maxManifestBytes {
		return "", fmt.Errorf("invalid Maven output")
	}
	data, err := readLimited(path)
	if err != nil {
		return "", err
	}
	if _, err = ParsePomDependencies(data); err != nil {
		return "", err
	}
	return string(data), nil
}

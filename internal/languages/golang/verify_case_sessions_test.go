package golang

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestVerificationsStopARunningFunction(t *testing.T) {
	marker := filepath.Join(t.TempDir(), "started")
	source := "package main\n\nimport \"os\"\n\nfunc main() {}\n\nfunc spin(path string) int {\n\t_ = os.WriteFile(path, nil, 0600)\n\tfor {\n\t}\n}\n"
	root := verifyProject(t, map[string]string{"main.go": source})
	command := verifyCommand(t, root, time.Minute)
	before := listFiles(t, root)
	request := VerifyRequest{RelativePath: "main.go", Line: 7, Arguments: []string{"`" + marker + "`"}, Expected: []string{"1"}}
	preview, err := PreviewVerification(root, request)
	if err != nil || preview.Blocked != "" {
		t.Fatal(err, preview.Blocked)
	}
	var verifications Verifications
	for _, stop := range []func(){func() { verifications.Stop("s") }, verifications.Shutdown} {
		_ = os.Remove(marker)
		ctx, end, err := verifications.Begin("s")
		if err != nil {
			t.Fatal(err)
		}
		if _, _, err := verifications.Begin("s"); err == nil {
			t.Fatal("two verifications at a time in one session")
		}
		results := make(chan VerifyResult, 1)
		go func() {
			defer end()
			result, _ := RunVerification(ctx, command, request, preview.Source)
			results <- result
		}()
		waitForFile(t, marker)
		stop()
		checkNothingLeft(t, root, before) // Stop returns when the process and its files are gone
		if result := <-results; result.Outcome != VerifyNotComparable || !strings.Contains(result.Error, "stopped before") {
			t.Fatalf("result = %+v", result)
		}
	}
	if _, _, err := verifications.Begin("s"); err == nil {
		t.Fatal("a verification started after the shutdown")
	}
}

func waitForFile(t *testing.T, path string) {
	t.Helper()
	ctx, cancel := context.WithTimeout(t.Context(), time.Minute)
	defer cancel()
	for {
		if _, err := os.Stat(path); err == nil {
			return
		}
		select {
		case <-ctx.Done():
			t.Fatal("the function did not start")
		case <-time.After(20 * time.Millisecond):
		}
	}
}

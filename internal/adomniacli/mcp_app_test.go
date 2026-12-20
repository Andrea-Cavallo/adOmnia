package adomniacli

import (
	"context"
	"testing"
	"time"

	"github.com/Andrea-Cavallo/adOmnia/internal/loadtest"
)

func TestDecodeAsConvertsBridgeReplies(t *testing.T) {
	status, err := decodeAs[appLoadTestStatus](map[string]any{"running": true})
	if err != nil || !status.Running {
		t.Fatalf("decode = %+v %v", status, err)
	}
	if _, err := decodeAs[appLoadTestStatus](make(chan int)); err == nil {
		t.Fatal("unsupported values must fail to decode")
	}
}

func TestAppCallAndDesktopRunningWithoutTheApp(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	if _, err := appCall(ctx, "app_status", nil); err == nil {
		t.Fatal("appCall must fail when the desktop bridge is not running")
	}
	previous := appOpen
	appOpen = desktopRunning
	t.Cleanup(func() { appOpen = previous })
	if desktopRunning() {
		t.Fatal("desktopRunning must be false without a local bridge")
	}
}

func TestAppOpenSeamCanBeReplaced(t *testing.T) {
	previous := appOpen
	appOpen = func() bool { return true }
	t.Cleanup(func() { appOpen = previous })
	if !appOpen() {
		t.Fatal("replaced appOpen")
	}
}

func TestAppStressRunnerFailsWithoutTheApp(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	_, err := appStressRunner(ctx, loadtest.Scenario{Name: "mcp-app-test"})
	if err == nil {
		t.Fatal("appStressRunner must fail without the desktop")
	}
}

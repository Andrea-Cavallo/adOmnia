package procutil

import (
	"context"
	"os"
	"testing"
	"time"
)

// TestMain doubles as the child process: with the env var set the test binary just sleeps.
func TestMain(m *testing.M) {
	if os.Getenv("PROCUTIL_SLEEP_CHILD") == "1" {
		time.Sleep(time.Minute)
		os.Exit(0)
	}
	os.Exit(m.Run())
}

func killSleepingChild(t *testing.T) {
	t.Helper()
	command := Command(os.Args[0], "-test.run=^$")
	command.Env = append(os.Environ(), "PROCUTIL_SLEEP_CHILD=1")
	ConfigureChild(command)
	if err := command.Start(); err != nil {
		t.Fatal(err)
	}
	done := make(chan error, 1)
	go func() { done <- command.Wait() }()
	if err := KillTree(command); err != nil {
		t.Fatalf("KillTree: %v", err)
	}
	select {
	case <-done:
	case <-time.After(30 * time.Second):
		t.Fatal("child still running after KillTree")
	}

}

func TestKillTreeStopsAConfiguredChild(t *testing.T) {
	killSleepingChild(t)
}

func TestKillTreeIgnoresAMissingProcess(t *testing.T) {
	if err := KillTree(nil); err != nil {
		t.Fatal(err)
	}
	if err := KillTree(Command("unused")); err != nil {
		t.Fatal(err)
	}
}

func TestCommandContextIsCancelled(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	command := CommandContext(ctx, os.Args[0], "-test.run=^$")
	command.Env = append(os.Environ(), "PROCUTIL_SLEEP_CHILD=1")
	if err := command.Start(); err != nil {
		t.Fatal(err)
	}
	cancel()
	if err := command.Wait(); err == nil {
		t.Fatal("cancelled command exited cleanly")
	}
}

package client

// P5.1: an update installs the new helper next to the old one, the old version is kept until
// unused, and "Remove inactive helpers" deletes exactly the inactive versions.

import (
	"strings"
	"testing"
)

func TestFixtureHelperUpdateKeptUntilUnused(t *testing.T) {
	key, helpers := fixture(t)
	// Start from a clean slate: leftover versions of older builds would make the removal count
	// ambiguous.
	dockerExec(t, targetA, "rm -rf ~/.adomnia-server")
	m := trusted(t, key, helpers, targetA)
	ctx := t.Context()
	id := m.Statuses()[0].ConnectionID
	platform := m.Statuses()[0].Platform
	bundle, err := helpers.For(platform.Arch)
	if err != nil {
		t.Fatal(err)
	}
	current := strings.TrimPrefix(bundle.InstallDir(), ".adomnia-server/")

	// The previous version of the desktop installed its own helper directory on this server.
	previous := bundle
	previous.Version = "0.0.0-previous"
	previousDir := strings.TrimPrefix(previous.InstallDir(), ".adomnia-server/")
	tr := &Transport{OpenSSH: mustOpenSSH(t), KnownHostsFile: m.KnownHostsFile}
	if err := tr.Install(ctx, targetA.with(key), previous); err != nil {
		t.Fatalf("install previous: %v", err)
	}
	defer dockerExec(t, targetA, "rm -rf ~/.adomnia-server/"+previousDir)
	listing := func() string {
		return dockerExec(t, targetA, "ls -1 ~/.adomnia-server | sort | tr '\\n' ' '")
	}
	if got := listing(); !strings.Contains(got, current) || !strings.Contains(got, previousDir) {
		t.Fatalf("installed versions = %q, want both %q and %q", got, current, previousDir)
	}

	// Reconnect: the running helper is the current bundle, the previous version stays on disk
	// (kept until unused) and is not reinstalled or removed by the update itself.
	if _, err := m.Reconnect(ctx, id); err != nil {
		t.Fatal(err)
	}
	if got := listing(); !strings.Contains(got, previousDir) {
		t.Fatalf("update removed the previous helper before it was unused: %q", got)
	}
	if status := m.Statuses()[0]; status.State != StateReady || !strings.Contains(status.Helper, bundle.Version) {
		t.Fatalf("status = %+v", status)
	}

	// Another computer still runs the previous version: it stays.
	run := "nohup sh -c 'sleep 30 | ~/.adomnia-server/" + previousDir + "/adomnia-remote' >/dev/null 2>&1 &"
	dockerExec(t, targetA, run+" sleep 1")
	if removed, err := m.RemoveInactiveHelpers(ctx, id); err != nil || len(removed) != 0 || !strings.Contains(listing(), previousDir) {
		t.Fatalf("a helper in use was removed: %v %v", removed, err)
	}
	dockerExec(t, targetA, "pkill -f '"+strings.Replace(previousDir, "0.0.0", "[0].0.0", 1)+"/adomnia-remote'; sleep 1")

	// Remove inactive helpers: exactly the previous version goes, the active one stays and the
	// connection keeps working.
	removed, err := m.RemoveInactiveHelpers(ctx, id)
	if err != nil {
		t.Fatal(err)
	}
	if len(removed) != 1 || removed[0] != previousDir {
		t.Fatalf("removed = %v, want [%s]", removed, previousDir)
	}
	if got := listing(); strings.Contains(got, previousDir) || !strings.Contains(got, current) {
		t.Fatalf("after removal = %q", got)
	}
	if _, err := m.Browse(ctx, id, "", 0, 10); err != nil {
		t.Fatalf("connection broken by the removal: %v", err)
	}

	// After disconnect the current bundle is still kept (it is what the next connect installs);
	// a second run removes nothing.
	m.Disconnect(id)
	if removed, err = m.RemoveInactiveHelpers(ctx, id); err != nil || len(removed) != 0 {
		t.Fatalf("second removal = %v, %v", removed, err)
	}
	if got := listing(); !strings.Contains(got, current) {
		t.Fatalf("current helper removed: %q", got)
	}
	t.Logf("P5.1 update ok: previous %s kept until unused, removed on command; current %s kept", previousDir, current)
}

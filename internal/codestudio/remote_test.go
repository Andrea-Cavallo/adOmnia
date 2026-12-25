package codestudio

import (
	"strings"
	"testing"

	"github.com/Andrea-Cavallo/adOmnia/internal/ide/remote"
)

// F-64cbbdf089: applyRemote deve passare request.Secrets a remote.Wrap, così le chiavi
// marcate secret dal caller vengono rifiutate sui target SSH anche quando il nome non
// attiva l'euristica di remote (MY_KEY non contiene segmenti TOKEN/PASSWORD/API_KEY).
func TestApplyRemoteRefusesCallerMarkedSecretsOnSSH(t *testing.T) {
	root := t.TempDir()
	session := Session{Project: Project{RealPath: root}}
	request := RunRequest{
		Remote:      &remote.Target{Kind: remote.KindSSH, Name: "build-host", Directory: "/home/me/project"},
		Environment: map[string]string{"MY_KEY": "s3cr3t-value"},
		Secrets:     []string{"MY_KEY"},
	}
	spec := CommandSpec{Executable: "go", Arguments: []string{"test", "./..."}, WorkingDirectory: root}

	_, err := applyRemote(session, request, spec)
	if err == nil {
		t.Fatal("applyRemote con chiave marcata secret dal caller su target SSH deve essere refusato")
	}
	if !strings.Contains(err.Error(), "MY_KEY") {
		t.Fatalf("l'errore deve nomenclare la chiave refusata, got: %v", err)
	}
}

// Senza Secrets esplicite il comportamento resta quello attuale: una chiave non secret-like
// passa, mentre l'euristica di remote continua a refusare i nomi secret-like (API_TOKEN).
func TestApplyRemoteKeepsHeuristicAndAllowsPlainKeysOnSSH(t *testing.T) {
	root := t.TempDir()
	session := Session{Project: Project{RealPath: root}}
	target := &remote.Target{Kind: remote.KindSSH, Name: "build-host", Directory: "/home/me/project"}
	spec := CommandSpec{Executable: "go", Arguments: []string{"test", "./..."}, WorkingDirectory: root}

	plain := RunRequest{Remote: target, Environment: map[string]string{"MY_KEY": "plain-value"}}
	got, err := applyRemote(session, plain, spec)
	if err != nil {
		t.Fatalf("applyRemote con chiave non secret: %v", err)
	}
	if got.Executable != "ssh" {
		t.Fatalf("atteso executable ssh, got %q", got.Executable)
	}

	heuristic := RunRequest{Remote: target, Environment: map[string]string{"API_TOKEN": "xyz"}}
	if _, err := applyRemote(session, heuristic, spec); err == nil {
		t.Fatal("l'euristica di remote deve continuare a refusare i nomi secret-like")
	}
}

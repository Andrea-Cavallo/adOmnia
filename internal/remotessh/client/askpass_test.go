package client

import (
	"bytes"
	"context"
	"os"
	"strings"
	"testing"
	"time"
)

// TestMain lets ssh run the test binary as the askpass program, like the desktop executable,
// and as the fake ssh/ssh-keygen/helper of the hermetic lifecycle tests (fakeshell_test.go).
// The fake check comes first: a fake ssh child inherits the askpass variables of its
// sign-in, but it never asks, so it must not be mistaken for the askpass program.
func TestMain(m *testing.M) {
	if os.Getenv("ADOMNIA_FAKE_SSH") != "" {
		os.Exit(runFakeSSH(os.Args[1:]))
	}
	if AskpassRequested() {
		os.Exit(RunAskpass(os.Args[1:], os.Stdout))
	}
	os.Exit(m.Run())
}

// askFrom runs the askpass side of one question in this process.
func askFrom(t *testing.T, env []string, question string) (string, int) {
	t.Helper()
	for _, entry := range env {
		if value, ok := strings.CutPrefix(entry, askpassEnv+"="); ok {
			t.Setenv(askpassEnv, value)
		}
	}
	var out bytes.Buffer
	code := RunAskpass([]string{question}, &out)
	return strings.TrimSuffix(out.String(), "\n"), code
}

func answering(answer func(Prompt) (string, bool)) (*Manager, *[]Prompt) {
	var asked []Prompt
	var m *Manager
	m = NewManager(nil, nil, func(name string, payload any) {
		if prompt, ok := payload.(Prompt); ok && name == "remote-ssh:prompt" {
			asked = append(asked, prompt)
			text, ok := answer(prompt)
			_ = m.AnswerPrompt(prompt.ID, text, ok) // the channel is buffered
		}
	})
	return m, &asked
}

func TestAskerReusesOnlyAnswersThatSignedIn(t *testing.T) {
	m, asked := answering(func(Prompt) (string, bool) { return "pä ss", true })
	a, err := m.newAsker("dev@h", func() {})
	if err != nil {
		t.Fatal(err)
	}
	defer a.close()
	const key, code = "Enter passphrase for key 'k': ", "(dev@h) Verification code: "

	env, done := a.command()
	for range 2 {
		if got, exit := askFrom(t, env, key); got != "pä ss" || exit != 0 {
			t.Fatalf("answer = %q, exit %d", got, exit)
		}
	}
	if len(*asked) != 2 || (*asked)[0].Retry || !(*asked)[1].Retry {
		t.Fatalf("asked = %+v", *asked)
	}
	askFrom(t, env, code)
	done(false) // refused: nothing is kept
	env, done = a.command()
	askFrom(t, env, key)
	askFrom(t, env, code)
	done(true)
	if len(*asked) != 5 {
		t.Fatalf("asked %d times, want 5", len(*asked))
	}
	stale := env
	env, done = a.command()
	defer done(true)
	if got, _ := askFrom(t, env, key); got != "pä ss" || len(*asked) != 5 {
		t.Fatalf("a working passphrase was asked again (%d)", len(*asked))
	}
	if askFrom(t, env, code); len(*asked) != 6 {
		t.Fatal("a one-time code was reused")
	}
	if got, exit := askFrom(t, stale, key); got != "" || exit == 0 {
		t.Fatal("the token of a finished command still works")
	}
}

func TestAskerRefusalEndsTheSignIn(t *testing.T) {
	for question, answer := range map[string]string{"dev@h's password: ": "", "Are you sure you want to continue connecting (yes/no/[fingerprint])? ": "no"} {
		m, asked := answering(func(p Prompt) (string, bool) { return answer, p.Kind == PromptConfirm })
		ctx, cancel := context.WithCancel(t.Context())
		a, err := m.newAsker("h", cancel)
		if err != nil {
			t.Fatal(err)
		}
		env, _ := a.command()
		if got, exit := askFrom(t, env, question); exit == 0 || got != "" || ctx.Err() == nil || len(*asked) != 1 {
			t.Errorf("%q: %q, exit %d, %v", question, got, exit, ctx.Err())
		}
		a.close()
	}
}

func TestAskerWithdrawsTheQuestionWhenSSHIsGone(t *testing.T) {
	events := make(chan string, 4)
	m := NewManager(nil, nil, func(name string, _ any) { events <- name })
	a, err := m.newAsker("h", func() {})
	if err != nil {
		t.Fatal(err)
	}
	defer a.close()
	env, _ := a.command()
	command := helperProcess(t, env, "dev@h's password: ")
	if got := <-events; got != "remote-ssh:prompt" {
		t.Fatal(got)
	}
	if !a.asking() {
		t.Error("not asking")
	}
	_ = command.Process.Kill()
	select {
	case got := <-events:
		if got != "remote-ssh:prompt-closed" {
			t.Fatal(got)
		}
	case <-time.After(10 * time.Second):
		t.Fatal("the question stayed open")
	}
}

func TestPromptTextFromTheServerIsCleaned(t *testing.T) {
	if got := printable("a\x1b[31mb\u202e\r\n" + strings.Repeat("x", 2000)); strings.ContainsAny(got, "\x1b\r\u202e") || len(got) > 1010 {
		t.Fatalf("%q", got[:20])
	}
	for version, want := range map[string]bool{"OpenSSH_for_Windows_8.1p1, LibreSSL": false, "OpenSSH_8.4p1": true, "OpenSSH_10.6p2, OpenSSL": true, "OpenSSH_for_Windows_9.5p2": true, "other": false} {
		if (OpenSSH{Version: version}).asksThroughProgram() != want {
			t.Error(version)
		}
	}
}

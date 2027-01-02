package client

import (
	"bufio"
	"cmp"
	"context"
	"crypto/rand"
	"encoding/json/v2"
	"fmt"
	"io"
	"maps"
	"net"
	"os"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"time"
	"unicode"

	"github.com/Andrea-Cavallo/adOmnia/internal/sshcore"
)

// ssh asks for a passphrase, a password or a yes/no by running SSH_ASKPASS, which is this same executable.
// That process sends the question to the desktop over loopback, with a token valid for one ssh command, and
// prints the answer on the pipe ssh reads. An answer is never in argv, in the environment, in a log, in a
// profile or in an event; a passphrase or password is kept in memory only until the sign-in ends.

// askpassEnv tells the executable that ssh started it: "<port>.<token>".
const askpassEnv = "ADOMNIA_ASKPASS"

// promptTimeout matches the default LoginGraceTime of sshd: later the server has already hung up.
const promptTimeout = 2 * time.Minute

const maxAskpassLine = 64 << 10

// Kinds of Prompt.
const (
	PromptSecret  = "secret"  // hidden text
	PromptConfirm = "confirm" // yes or no
	PromptNotice  = "notice"  // nothing to type: touch the security key
)

// Prompt is one question of ssh, emitted as "remote-ssh:prompt". It never carries an answer.
type Prompt struct {
	ID    string `json:"id"`
	Host  string `json:"host"`
	Kind  string `json:"kind"`
	Text  string `json:"text"`
	Retry bool   `json:"retry"` // the same command asked this already: the last answer was refused
}

type askpassQuestion struct {
	Token string `json:"token"`
	Text  string `json:"text"`
	Hint  string `json:"hint"`
}

type askpassAnswer struct {
	OK   bool   `json:"ok"`
	Text string `json:"text"`
}

// AskpassRequested reports whether ssh started this process to ask something.
func AskpassRequested() bool { return os.Getenv(askpassEnv) != "" }

// RunAskpass forwards the question of ssh to the desktop that started ssh and prints the answer.
func RunAskpass(args []string, out io.Writer) int {
	port, token, _ := strings.Cut(os.Getenv(askpassEnv), ".")
	conn, err := net.DialTimeout("tcp", net.JoinHostPort("127.0.0.1", port), 5*time.Second) // #nosec G704 -- loopback only: the askpass listener of the desktop that started ssh
	if err != nil {
		return 1
	}
	defer func() { _ = conn.Close() }() // the answer was read, or there is none
	question, err := json.Marshal(askpassQuestion{Token: token, Text: strings.Join(args, " "), Hint: os.Getenv("SSH_ASKPASS_PROMPT")})
	if err != nil {
		return 1
	}
	if _, err := conn.Write(append(question, '\n')); err != nil {
		return 1
	}
	var answer askpassAnswer
	if err := readLine(conn, &answer); err != nil || !answer.OK {
		return 1
	}
	if _, err := fmt.Fprintln(out, answer.Text); err != nil {
		return 1
	}
	return 0
}

func readLine(r io.Reader, target any) error {
	line, err := bufio.NewReader(io.LimitReader(r, maxAskpassLine)).ReadBytes('\n')
	if err != nil {
		return err
	}
	return json.Unmarshal(line, target)
}

// asker answers the questions of every ssh command of one sign-in.
type asker struct {
	manager  *Manager
	host     string
	abort    context.CancelFunc // a refused question ends the whole sign-in
	listener net.Listener
	program  string

	mu      sync.Mutex
	calls   map[string]*askerCall // by token
	proven  map[string]string     // question → answer of an ssh command that signed in
	waiting int
	expired bool
}

// askerCall is one ssh command. The ssh that ProxyJump starts for the bastion shares it.
type askerCall struct {
	asked   map[string]int
	answers map[string]string
}

func (m *Manager) newAsker(host string, abort context.CancelFunc) (*asker, error) {
	program, err := os.Executable()
	if err != nil {
		return nil, err
	}
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		return nil, err
	}
	a := &asker{manager: m, host: host, abort: abort, listener: listener, program: program, calls: map[string]*askerCall{}, proven: map[string]string{}}
	go func() {
		for {
			conn, err := listener.Accept()
			if err != nil {
				return // closed with the sign-in
			}
			go a.serve(conn)
		}
	}()
	return a, nil
}

func (a *asker) close() {
	_ = a.listener.Close()
	a.mu.Lock()
	defer a.mu.Unlock()
	clear(a.calls)
	clear(a.proven)
}

// command registers one ssh command: its environment, and what to call when it ends. signedIn makes its
// answers valid for the next commands, so the user types them once.
func (a *asker) command() (env []string, done func(signedIn bool)) {
	if a == nil {
		return nil, func(bool) {}
	}
	token := rand.Text()
	call := &askerCall{asked: map[string]int{}, answers: map[string]string{}}
	a.mu.Lock()
	a.calls[token] = call
	a.mu.Unlock()
	port := a.listener.Addr().(*net.TCPAddr).Port
	env = append(os.Environ(), "SSH_ASKPASS="+a.program, "SSH_ASKPASS_REQUIRE=force", askpassEnv+"="+strconv.Itoa(port)+"."+token)
	return env, func(signedIn bool) {
		a.mu.Lock()
		defer a.mu.Unlock()
		delete(a.calls, token)
		if signedIn {
			maps.Copy(a.proven, call.answers)
		}
	}
}

// asking reports whether the user is being asked something: the time does not count as a slow server.
func (a *asker) asking() bool {
	if a == nil {
		return false
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	return a.waiting > 0
}

func (a *asker) timedOut() bool {
	a.mu.Lock()
	defer a.mu.Unlock()
	return a.expired
}

func (a *asker) serve(conn net.Conn) {
	defer func() { _ = conn.Close() }()
	_ = conn.SetReadDeadline(time.Now().Add(10 * time.Second)) // a failure shows up in the read
	var question askpassQuestion
	if readLine(conn, &question) != nil {
		return
	}
	_ = conn.SetReadDeadline(time.Time{})
	a.mu.Lock()
	call := a.calls[question.Token]
	if call == nil {
		a.mu.Unlock()
		return
	}
	call.asked[question.Text]++
	times := call.asked[question.Text]
	answer, known := a.proven[question.Text]
	// Twice: the bastion and the server may use the same key. More means that it stopped working.
	known = known && times <= 2
	if !known {
		a.waiting++
	}
	a.mu.Unlock()
	reply := askpassAnswer{OK: true, Text: answer}
	if !known {
		reply = a.ask(conn, question, times > 1)
		a.mu.Lock()
		a.waiting--
		if reply.OK && reusable.MatchString(question.Text) {
			call.answers[question.Text] = reply.Text
		}
		a.mu.Unlock()
	}
	if data, err := json.Marshal(reply); err == nil {
		_, _ = conn.Write(append(data, '\n')) // ssh is gone if this fails
	}
}

// reusable are the questions with the same answer every time. One-time codes are asked again.
var reusable = regexp.MustCompile(`(?i)(passphrase for|password:\s*$)`)

func (a *asker) ask(conn net.Conn, question askpassQuestion, retry bool) askpassAnswer {
	gone := make(chan struct{})
	go func() {
		defer close(gone)
		_, _ = conn.Read(make([]byte, 1)) // ends when ssh stops the askpass process, or with this call
	}()
	prompt := Prompt{Host: a.host, Kind: promptKind(question), Text: question.Text, Retry: retry}
	answer, expired := a.manager.ask(prompt, gone)
	select {
	case <-gone:
		return askpassAnswer{}
	default:
	}
	if expired {
		a.mu.Lock()
		a.expired = true
		a.mu.Unlock()
	}
	if !answer.OK {
		a.abort()
	}
	return answer
}

// ask shows a question and waits for its answer, for its time limit, or for gone: nobody waits for it any more.
func (m *Manager) ask(prompt Prompt, gone <-chan struct{}) (answer askpassAnswer, expired bool) {
	prompt.ID, prompt.Text = newID(), printable(prompt.Text)
	answers := make(chan askpassAnswer, 1)
	m.mu.Lock()
	m.asks[prompt.ID] = openPrompt{prompt, answers}
	m.mu.Unlock()
	defer func() {
		m.mu.Lock()
		delete(m.asks, prompt.ID)
		m.mu.Unlock()
		m.emit("remote-ssh:prompt-closed", prompt.ID)
	}()
	m.emit("remote-ssh:prompt", prompt)
	select {
	case answer := <-answers:
		if prompt.Kind == PromptConfirm && answer.Text != "yes" {
			return askpassAnswer{}, false
		}
		return answer, false
	case <-gone:
		return askpassAnswer{}, false
	case <-time.After(promptTimeout):
		return askpassAnswer{}, true
	}
}

// Ask puts a question of sshcore in the same window as the ones of ssh.
func (m *Manager) Ask(ctx context.Context, q sshcore.Question) (string, bool) {
	prompt := Prompt{Host: q.Host, Kind: PromptSecret, Text: q.Text, Retry: q.Retry}
	if q.Confirm {
		prompt.Kind = PromptConfirm
	}
	answer, _ := m.ask(prompt, ctx.Done())
	return answer.Text, answer.OK
}

func promptKind(question askpassQuestion) string {
	switch {
	case question.Hint == "none":
		return PromptNotice
	case question.Hint == "confirm", strings.Contains(question.Text, "(yes/no"):
		return PromptConfirm
	}
	return PromptSecret
}

// printable cleans a question before it is shown: part of it may be written by the server.
func printable(text string) string {
	text = strings.Map(func(r rune) rune {
		if r != '\n' && !unicode.IsPrint(r) {
			return -1
		}
		return r
	}, strings.ToValidUTF8(text, ""))
	if runes := []rune(text); len(runes) > 1000 {
		text = string(runes[:1000]) + "…"
	}
	return strings.TrimSpace(text)
}

type openPrompt struct {
	prompt  Prompt
	answers chan askpassAnswer
}

// Prompts lists the open questions, for a window that missed their events.
func (m *Manager) Prompts() []Prompt {
	m.mu.Lock()
	defer m.mu.Unlock()
	prompts := make([]Prompt, 0, len(m.asks))
	for _, open := range m.asks {
		prompts = append(prompts, open.prompt)
	}
	return prompts
}

// AnswerPrompt answers a question of ssh. ok false refuses it and ends the sign-in.
func (m *Manager) AnswerPrompt(id, answer string, ok bool) error {
	m.mu.Lock()
	waiting := m.asks[id]
	delete(m.asks, id)
	m.mu.Unlock()
	if waiting.answers == nil {
		return &Error{Code: CodeAuth, Message: "This question of the server expired. Connect again."}
	}
	waiting.answers <- askpassAnswer{OK: ok, Text: answer}
	return nil
}

// signIn prepares a transport that can ask the user. finish must run when the ssh commands are over.
func (m *Manager) signIn(ctx context.Context, p Profile) (t *Transport, signed context.Context, finish func(), err error) {
	t, err = m.transport(ctx)
	if err != nil {
		return nil, nil, nil, err
	}
	signed, cancel := context.WithCancel(ctx)
	if !t.OpenSSH.asksThroughProgram() {
		return t, signed, cancel, nil // keys without passphrase and agent only
	}
	if t.asker, err = m.newAsker(p.Label(), cancel); err != nil {
		cancel()
		return nil, nil, nil, &Error{Code: CodeSSH, Message: "Cannot prepare the sign-in.", Detail: err.Error()}
	}
	return t, signed, func() { t.asker.close(); cancel() }, nil
}

var sshVersion = regexp.MustCompile(`OpenSSH_\D*(\d+)\.(\d+)`)

// asksThroughProgram: SSH_ASKPASS_REQUIRE exists since OpenSSH 8.4. An older ssh would wait on a console.
func (o OpenSSH) asksThroughProgram() bool {
	found := sshVersion.FindStringSubmatch(o.Version)
	if found == nil {
		return false
	}
	major, _ := strconv.Atoi(found[1]) // digits by the pattern
	minor, _ := strconv.Atoi(found[2])
	return cmp.Or(cmp.Compare(major, 8), cmp.Compare(minor, 4)) >= 0
}

// unanswered replaces the cancellation of a sign-in whose question got no answer.
func (t *Transport) unanswered(err error) error {
	if t.asker != nil && t.asker.timedOut() {
		return &Error{Code: CodeAuth, Message: "The sign-in stopped: its question got no answer within " + strconv.Itoa(int(promptTimeout.Minutes())) + " minutes."}
	}
	return err
}

package milk

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	jsonv1 "encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

//nolint:gocyclo // linear list of independent assertions
func TestMilkCovExtraInstaller(t *testing.T) {
	if v, ok := parseVersion("milk v1.2.3"); !ok || v != [3]int{1, 2, 3} {
		t.Fatalf("parseVersion = %v %v", v, ok)
	}
	if _, ok := parseVersion("no version"); ok {
		t.Fatal("parseVersion accepted garbage")
	}
	if versionAtLeast("bad", "0.4.0") || !versionAtLeast("0.4.0", "0.4.0") || versionAtLeast("0.3.9", "0.4.0") || !versionAtLeast("v0.5.0", "0.4.0") {
		t.Fatal("versionAtLeast mismatch")
	}
	if !newer("0.5.0", "0.4.9") || newer("0.4.0", "0.4.0") || newer("0.3.9", "0.4.0") {
		t.Fatal("newer mismatch")
	}
	if _, err := installedVersion(filepath.Join(t.TempDir(), "missing-binary")); err == nil {
		t.Fatal("installedVersion on missing binary succeeded")
	}
	if name := assetName(); !strings.HasPrefix(name, "milk-") {
		t.Fatalf("assetName = %q", name)
	}
	if path, err := DefaultInstallPath(); err == nil && path == "" {
		t.Fatal("empty default install path")
	}

	asset := "milk-test"
	releases := []release{
		{Tag: "v0.1.0", Assets: []releaseAsset{{Name: asset, URL: "u1"}, {Name: asset + ".sha256", URL: "s1"}}},
		{Tag: "v0.5.0", Draft: true, Assets: []releaseAsset{{Name: asset, URL: "u2"}, {Name: asset + ".sha256", URL: "s2"}}},
		{Tag: "v0.5.0", Assets: []releaseAsset{{Name: asset, URL: "u3"}}},
		{Tag: "v0.6.0", Assets: []releaseAsset{{Name: asset, URL: "u4"}, {Name: asset + ".sha256", URL: "s4"}}},
		{Tag: "v0.4.5", Assets: []releaseAsset{{Name: asset, URL: "u5"}, {Name: asset + ".sha256", URL: "s5"}}},
	}
	best, bin, sum, err := pickRelease(releases, asset)
	if err != nil || best.Tag != "v0.6.0" || bin.URL != "u4" || sum.URL != "s4" {
		t.Fatalf("pickRelease = %+v %+v %+v %v", best, bin, sum, err)
	}
	if _, _, _, err := pickRelease([]release{{Tag: "v0.4.0"}}, asset); err == nil {
		t.Fatal("pickRelease without assets succeeded")
	}

	// getBody / getSmall error paths.
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/ok":
			_, _ = w.Write([]byte("data"))
		case "/notfound":
			w.WriteHeader(http.StatusNotFound)
		case "/big":
			_, _ = w.Write(bytes.Repeat([]byte("x"), maxMetadataSize+10))
		}
	}))
	defer srv.Close()
	client := srv.Client()
	if _, err := getSmall(context.Background(), client, srv.URL+"/ok"); err != nil {
		t.Fatal(err)
	}
	if _, err := getBody(context.Background(), client, "://bad"); err == nil {
		t.Fatal("bad url accepted")
	}
	if _, err := getBody(context.Background(), client, srv.URL+"/notfound"); err == nil || !strings.Contains(err.Error(), "404") {
		t.Fatalf("notfound error = %v", err)
	}
	if b, err := getSmall(context.Background(), client, srv.URL+"/big"); err != nil || len(b) != maxMetadataSize {
		t.Fatalf("getSmall big = %d %v", len(b), err)
	}

	// installRelease against a fake release server.
	originalAPI := releasesAPI
	t.Cleanup(func() { releasesAPI = originalAPI })
	binary := []byte("#!/bin/milk\n")
	hash := ""
	{
		sum := sha256Sum(binary)
		hash = sum
	}
	var checksumBody = hash + "  milk\n"
	serveReleases := func(body string) *httptest.Server {
		return httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			switch r.URL.Path {
			case "/releases":
				_, _ = w.Write([]byte(body))
			case "/checksum":
				_, _ = w.Write([]byte(checksumBody))
			case "/binary":
				_, _ = w.Write(binary)
			case "/fail":
				w.WriteHeader(http.StatusInternalServerError)
			}
		}))
	}
	makeReleaseJSON := func(serverURL string) string {
		return `[{"tag_name":"v0.5.0","assets":[{"name":"` + assetName() + `","browser_download_url":"` + serverURL + `/binary","size":` + itoa(len(binary)) + `},{"name":"` + assetName() + `.sha256","browser_download_url":"` + serverURL + `/checksum"}]}]`
	}
	installSrv := httptest.NewServer(nil)
	installSrv.Config.Handler = http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/releases":
			_, _ = w.Write([]byte(makeReleaseJSON(installSrv.URL)))
		case "/checksum":
			_, _ = w.Write([]byte(checksumBody))
		case "/binary":
			_, _ = w.Write(binary)
		case "/badchecksum":
			_, _ = w.Write([]byte("short"))
		case "/nothex":
			_, _ = w.Write([]byte(strings.Repeat("z", 65) + "  milk\n"))
		}
	})
	defer installSrv.Close()
	_ = serveReleases
	_ = client
	_ = srv

	dest := filepath.Join(t.TempDir(), "bin", "milk")
	releasesAPI = installSrv.URL + "/releases"
	var messages []string
	tag, err := installRelease(context.Background(), installSrv.Client(), dest, func(m string) { messages = append(messages, m) })
	if err != nil || tag != "v0.5.0" {
		t.Fatalf("installRelease = %q %v", tag, err)
	}
	if data, err := os.ReadFile(dest); err != nil || string(data) != string(binary) {
		t.Fatalf("installed binary = %q %v", data, err)
	}
	if len(messages) < 2 {
		t.Fatalf("progress messages = %v", messages)
	}

	releasesAPI = installSrv.URL + "/fail"
	if _, err := installRelease(context.Background(), installSrv.Client(), dest, func(string) {}); err == nil {
		t.Fatal("release list failure ignored")
	}
	badCases := map[string]string{
		"cannot read milk releases": "/releases-bad-json",
		"checksum":                  "/releases-bad-checksum",
	}
	_ = badCases
	// invalid JSON releases
	badJSONSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte("{bad"))
	}))
	defer badJSONSrv.Close()
	releasesAPI = badJSONSrv.URL
	if _, err := installRelease(context.Background(), badJSONSrv.Client(), dest, func(string) {}); err == nil || !strings.Contains(err.Error(), "cannot read milk releases") {
		t.Fatalf("bad json error = %v", err)
	}
	// no suitable release
	emptySrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(`[]`))
	}))
	defer emptySrv.Close()
	releasesAPI = emptySrv.URL
	if _, err := installRelease(context.Background(), emptySrv.Client(), dest, func(string) {}); err == nil {
		t.Fatal("empty releases accepted")
	}
	// bad published checksum
	badSumServer := httptest.NewServer(nil)
	badSumServer.Config.Handler = http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/releases" {
			_, _ = w.Write([]byte(makeReleaseJSON(badSumServer.URL)))
			return
		}
		_, _ = w.Write([]byte("short"))
	})
	defer badSumServer.Close()
	releasesAPI = badSumServer.URL + "/releases"
	if _, err := installRelease(context.Background(), badSumServer.Client(), dest, func(string) {}); err == nil || !strings.Contains(err.Error(), "not a SHA-256") {
		t.Fatalf("bad checksum error = %v", err)
	}
	// checksum mismatch
	mismatchServer := httptest.NewServer(nil)
	mismatchServer.Config.Handler = http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/releases" {
			_, _ = w.Write([]byte(makeReleaseJSON(mismatchServer.URL)))
			return
		}
		if r.URL.Path == "/checksum" {
			_, _ = w.Write([]byte(strings.Repeat("0", 64) + "  milk\n"))
			return
		}
		_, _ = w.Write(binary)
	})
	defer mismatchServer.Close()
	releasesAPI = mismatchServer.URL + "/releases"
	if _, err := installRelease(context.Background(), mismatchServer.Client(), dest, func(string) {}); err == nil || !strings.Contains(err.Error(), "checksum mismatch") {
		t.Fatalf("mismatch error = %v", err)
	}
	// binary download error
	dlErrServer := httptest.NewServer(nil)
	dlErrServer.Config.Handler = http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/releases":
			_, _ = w.Write([]byte(makeReleaseJSON(dlErrServer.URL)))
		case "/checksum":
			_, _ = w.Write([]byte(checksumBody))
		default:
			w.WriteHeader(http.StatusBadGateway)
		}
	})
	defer dlErrServer.Close()
	releasesAPI = dlErrServer.URL + "/releases"
	if _, err := installRelease(context.Background(), dlErrServer.Client(), dest, func(string) {}); err == nil || !strings.Contains(err.Error(), "cannot download milk") {
		t.Fatalf("download error = %v", err)
	}
	// destination folder cannot be created (a file in the way)
	blocked := filepath.Join(t.TempDir(), "file")
	_ = os.WriteFile(blocked, []byte("x"), 0o644)
	releasesAPI = installSrv.URL + "/releases"
	if _, err := installRelease(context.Background(), installSrv.Client(), filepath.Join(blocked, "milk"), func(string) {}); err == nil {
		t.Fatal("destination under file accepted")
	}
	// progressWriter percent reporting.
	var percents []int
	pw := &progressWriter{total: 100, report: func(p int) { percents = append(percents, p) }}
	_, _ = pw.Write(make([]byte, 50))
	_, _ = pw.Write(make([]byte, 50))
	if len(percents) != 2 || percents[0] != 50 || percents[1] != 100 {
		t.Fatalf("percents = %v", percents)
	}
	var unused []int
	pw2 := &progressWriter{total: 0, report: func(p int) { unused = append(unused, p) }}
	_, _ = pw2.Write([]byte("abc"))
	if len(unused) != 0 {
		t.Fatal("zero total reported progress")
	}
}

func itoa(n int) string {
	if n == 0 {
		return "0"
	}
	var digits []byte
	for n > 0 {
		digits = append([]byte{byte('0' + n%10)}, digits...)
		n /= 10
	}
	return string(digits)
}

func sha256Sum(data []byte) string {
	sum := sha256.Sum256(data)
	return hex.EncodeToString(sum[:])
}

func TestMilkCovExtraSettings(t *testing.T) {
	if turnTimeout(0) != DefaultTurnTimeout || turnTimeout(-3) != DefaultTurnTimeout {
		t.Fatal("turnTimeout default mismatch")
	}
	if got := turnTimeout(200); got != 120*time.Minute {
		t.Fatalf("turnTimeout cap = %v", got)
	}
	if got := turnTimeout(5); got != 5*time.Minute {
		t.Fatalf("turnTimeout 5 = %v", got)
	}
	bad := []Settings{
		{TurnTimeoutMinutes: -1},
		{BinaryPath: "relative/milk"},
		{Env: map[string]string{"": "v"}},
		{Env: map[string]string{"A=B": "v"}},
		{Env: map[string]string{"A": "bad\nvalue"}},
		{ExtraArgs: []string{"  "}},
		{ExtraArgs: []string{"a\x00b"}},
		{PermissionRules: map[string]string{"bogus": "allow"}},
		{PermissionRules: map[string]string{"read": "maybe"}},
		{Env: func() map[string]string {
			m := map[string]string{}
			for i := range 65 {
				m["K"+itoa(i)] = "v"
			}
			return m
		}()},
		{ExtraArgs: make([]string, 33)},
	}
	for i, s := range bad {
		if _, err := s.Validate(); err == nil {
			t.Errorf("bad settings %d validated", i)
		}
	}
	valid, err := Settings{TurnTimeoutMinutes: 200, BinaryPath: " " + filepath.Join(t.TempDir(), "milk") + " ", Env: map[string]string{" A ": "1"}, ExtraArgs: []string{" --x ", "y"}, PermissionRules: map[string]string{"read": "allow"}}.Validate()
	if err != nil || valid.TurnTimeoutMinutes != 120 || valid.Env["A"] != "1" || valid.ExtraArgs[0] != "--x" {
		t.Fatalf("valid settings = %+v %v", valid, err)
	}
	dir := t.TempDir()
	store := NewSettingsStore(dir)
	if got := store.Load(); got.Enabled {
		t.Fatalf("missing file load = %+v", got)
	}
	if _, err := store.Save(Settings{TurnTimeoutMinutes: -1}); err == nil {
		t.Fatal("invalid save accepted")
	}
	if _, err := store.Save(Settings{Enabled: true, ExtraArgs: []string{"--a"}}); err != nil {
		t.Fatal(err)
	}
	if got := store.Load(); !got.Enabled || len(got.ExtraArgs) != 1 {
		t.Fatalf("roundtrip load = %+v", got)
	}
	_ = os.WriteFile(filepath.Join(dir, settingsFileName), []byte("{bad"), 0o600)
	if got := store.Load(); got.Enabled {
		t.Fatalf("corrupt file load = %+v", got)
	}
	_ = os.WriteFile(filepath.Join(dir, settingsFileName), []byte(`{"binaryPath":"relative"}`), 0o600)
	if got := store.Load(); got.BinaryPath != "" {
		t.Fatalf("invalid file load = %+v", got)
	}
	// Save failure: parent path is a file.
	blocked := filepath.Join(t.TempDir(), "file")
	_ = os.WriteFile(blocked, []byte("x"), 0o644)
	if _, err := NewSettingsStoreFile(filepath.Join(blocked, "sub"), "s.json").Save(Settings{}); err == nil {
		t.Fatal("save under file succeeded")
	}
	// Rename failure: target is an existing directory.
	dirTarget := t.TempDir()
	_ = os.MkdirAll(filepath.Join(dirTarget, "s.json"), 0o755)
	if _, err := NewSettingsStoreFile(dirTarget, "s.json").Save(Settings{}); err == nil {
		t.Fatal("save over directory succeeded")
	}
}

//nolint:gocyclo // linear list of independent assertions
func TestMilkCovExtraAgents(t *testing.T) {
	if got := credentialVariable(map[string]any{"token_cmd": "printf %s \"$MY_KEY\""}); got != "MY_KEY" {
		t.Fatalf("sh credential = %q", got)
	}
	if got := credentialVariable(map[string]any{"token_cmd": "echo %CMD_KEY%"}); got != "CMD_KEY" {
		t.Fatalf("cmd credential = %q", got)
	}
	if got := credentialVariable(map[string]any{"token_cmd": `printf %s "${BRACED_KEY}"`}); got != "BRACED_KEY" {
		t.Fatalf("braced credential = %q", got)
	}
	if got := credentialVariable(map[string]any{}); got != "" {
		t.Fatalf("no credential = %q", got)
	}
	if got := credentialVariable(map[string]any{"token_cmd": "cat file"}); got != "" {
		t.Fatalf("no variable credential = %q", got)
	}
	t.Setenv("MILK_COV_SET", "1")
	t.Setenv("MILK_COV_MISSING", "")
	statuses := agentStatuses(map[string]any{"agents": []any{
		"not-a-map",
		map[string]any{"model": "m"},
		map[string]any{"name": "ok", "model": "m", "token_cmd": "echo $MILK_COV_SET"},
		map[string]any{"name": "missing", "token_cmd": "echo $MILK_COV_MISSING"},
	}})
	if len(statuses) != 2 || !statuses[0].Usable || statuses[1].Usable || statuses[1].MissingEnvVar != "MILK_COV_MISSING" {
		t.Fatalf("agentStatuses = %+v", statuses)
	}
	if !strings.Contains(missingKeyMessage(statuses[1]), "MILK_COV_MISSING") {
		t.Fatal("missingKeyMessage lacks variable")
	}
	var p Provider
	for _, candidate := range Providers {
		if candidate.ID == "gemini" {
			p = candidate
		}
	}
	t.Setenv("GEMINI_API_KEY", "")
	t.Setenv("GOOGLE_API_KEY", "yes")
	if name, ok := p.envVar(); !ok || name != "GOOGLE_API_KEY" {
		t.Fatalf("envVar = %q %v", name, ok)
	}
	t.Setenv("GOOGLE_API_KEY", "")
	if name, ok := p.envVar(); ok || name != "GEMINI_API_KEY" {
		t.Fatalf("envVar fallback = %q %v", name, ok)
	}
	if cmd := tokenCommand("K"); !strings.Contains(cmd, "K") {
		t.Fatalf("tokenCommand = %q", cmd)
	}
	for _, tc := range []struct {
		in   string
		want bool
	}{{"1", true}, {"true", true}, {"yes", true}, {"0", false}, {"false", false}, {"", false}, {"  FALSE ", false}} {
		if got := truthyEnvironment(tc.in); got != tc.want {
			t.Errorf("truthyEnvironment(%q) = %v", tc.in, got)
		}
	}
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	path, err := ConfigPath()
	if err != nil {
		t.Fatal(err)
	}
	if config, err := readConfig(path); err != nil || len(config) != 0 {
		t.Fatalf("missing config = %+v %v", config, err)
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte("{bad"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := readConfig(path); err == nil {
		t.Fatal("bad config accepted")
	}
	// Agents detects warnings and providers.
	configJSON := `{"agent":"missing","escalation_agent":"ok","agents":[{"name":"missing","model":"m","token_cmd":"echo $MILK_COV_MISSING"},{"name":"ok","model":"m2","token_cmd":"echo $MILK_COV_SET"},{"name":"gemini","model":"g"}]}`
	if err := os.WriteFile(path, []byte(configJSON), 0o600); err != nil {
		t.Fatal(err)
	}
	t.Setenv("CLAUDE_CODE_USE_BEDROCK", "1")
	t.Setenv("GROQ_API_KEY", "secret")
	info, err := Agents()
	if err != nil {
		t.Fatal(err)
	}
	if info.Primary != "missing" || info.Escalation != "ok" || len(info.Agents) != 3 {
		t.Fatalf("Agents info = %+v", info)
	}
	joined := strings.Join(info.Warnings, " | ")
	if !strings.Contains(joined, "Bedrock") || !strings.Contains(joined, "primary agent missing") {
		t.Fatalf("warnings = %v", info.Warnings)
	}
	foundGroq := false
	for _, provider := range info.Providers {
		if provider.ID == "groq" && provider.Detected && !provider.Configured {
			foundGroq = true
		}
		if provider.ID == "gemini" && !provider.Configured {
			t.Errorf("gemini should be configured: %+v", provider)
		}
	}
	if !foundGroq {
		t.Fatal("groq provider not detected")
	}
	// Agents readConfig error.
	_ = os.Remove(path)
	if err := os.MkdirAll(path, 0o700); err != nil {
		t.Fatal(err)
	}
	if _, err := Agents(); err == nil {
		t.Fatal("Agents on directory config succeeded")
	}
	_ = os.RemoveAll(path)

	// UseProvider validation.
	if _, err := UseProvider("nope", "primary"); err == nil {
		t.Fatal("unknown provider accepted")
	}
	if _, err := UseProvider("gemini", "nope"); err == nil {
		t.Fatal("unknown role accepted")
	}
	t.Setenv("GEMINI_API_KEY", "")
	t.Setenv("GOOGLE_API_KEY", "")
	t.Setenv("GOOGLE_GENERATIVE_AI_API_KEY", "")
	if _, err := UseProvider("gemini", "primary"); err == nil {
		t.Fatal("missing key accepted")
	}
	t.Setenv("GOOGLE_API_KEY", "k")
	changed, err := UseProvider("gemini", "primary")
	if err != nil || !changed {
		t.Fatalf("UseProvider = %v %v", changed, err)
	}
	changed, err = UseProvider("gemini", "primary")
	if err != nil || changed {
		t.Fatalf("second UseProvider = %v %v", changed, err)
	}
	config, _ := readConfig(path)
	entry := agentEntry(config, "gemini")
	if entry == nil || entry["chat_path"] != "/chat/completions" {
		t.Fatalf("gemini agent = %+v", entry)
	}
	if names := agentNames(config); !names["gemini"] {
		t.Fatalf("agentNames = %v", names)
	}
	// Repair an existing agent whose token_cmd reads a missing variable.
	config["agents"] = append(config["agents"].([]any), map[string]any{"name": "groq", "token_cmd": "echo $UNSET_GROQ_VAR"})
	_ = writeConfig(path, config)
	t.Setenv("GROQ_API_KEY", "k2")
	changed, err = UseProvider("groq", "escalation")
	if err != nil || !changed {
		t.Fatalf("repair UseProvider = %v %v", changed, err)
	}
	config, _ = readConfig(path)
	if config["escalation_agent"] != "groq" || !strings.Contains(agentEntry(config, "groq")["token_cmd"].(string), "GROQ_API_KEY") {
		t.Fatalf("repaired config = %+v", config)
	}
	// writeConfig failures.
	blocked := filepath.Join(t.TempDir(), "file")
	_ = os.WriteFile(blocked, []byte("x"), 0o644)
	if err := writeConfig(filepath.Join(blocked, "sub", "config.json"), map[string]any{}); err == nil {
		t.Fatal("writeConfig under file succeeded")
	}
	dirTarget := t.TempDir()
	_ = os.MkdirAll(filepath.Join(dirTarget, "config.json"), 0o755)
	if err := writeConfig(filepath.Join(dirTarget, "config.json"), map[string]any{}); err == nil {
		t.Fatal("writeConfig over directory succeeded")
	}
	// selectConfiguredAgent missing key error message.
	config = map[string]any{"agent": "other", "agents": []any{map[string]any{"name": "noKey", "token_cmd": "echo $MILK_COV_MISSING"}}}
	_ = writeConfig(path, config)
	if _, err := selectConfiguredAgent("noKey"); err == nil || !strings.Contains(err.Error(), "Set the variable") {
		t.Fatalf("select missing key error = %v", err)
	}
	// configuredAgentControl error when config is a directory.
	_ = os.RemoveAll(path)
	_ = os.MkdirAll(path, 0o700)
	if _, err := configuredAgentControl(); err == nil {
		t.Fatal("configuredAgentControl on directory config succeeded")
	}
}

//nolint:gocyclo // linear list of independent assertions
func TestMilkCovExtraConnAndHandler(t *testing.T) {
	if got := (&rpcError{Code: 1, Message: "m"}).Error(); got != "agent error 1: m" {
		t.Fatalf("rpcError = %q", got)
	}
	// Closed conn rejects Call.
	closed := NewConn(strings.NewReader(""), io.Discard, nil)
	closed.shutdown(nil)
	closed.shutdown(errors.New("again"))
	if err := closed.Call(context.Background(), "x", nil, nil); !errors.Is(err, ErrClosed) {
		t.Fatalf("closed call err = %v", err)
	}
	if closed.Err() != nil {
		t.Fatalf("nil shutdown err = %v", closed.Err())
	}
	// Error shutdown captures the cause (unless EOF).
	bad := NewConn(strings.NewReader(""), io.Discard, nil)
	bad.shutdown(errors.New("boom"))
	if bad.Err() == nil || bad.Err().Error() != "boom" {
		t.Fatalf("shutdown cause = %v", bad.Err())
	}
	eof := NewConn(strings.NewReader(""), io.Discard, nil)
	eof.shutdown(io.EOF)
	if eof.Err() != nil {
		t.Fatalf("EOF should not be recorded: %v", eof.Err())
	}
	// resolve error response and invalid result.
	pair := newConnPair(t, &handler{})
	go func() {
		wire := pair.readClientLine(t)
		writeLine(t, pair.agentToClient, map[string]any{"jsonrpc": "2.0", "id": jsonv1.RawMessage(wire["id"]), "error": map[string]any{"code": -1, "message": "nope"}})
		wire = pair.readClientLine(t)
		writeLine(t, pair.agentToClient, map[string]any{"jsonrpc": "2.0", "id": jsonv1.RawMessage(wire["id"]), "result": "not-an-object"})
		wire = pair.readClientLine(t)
		writeLine(t, pair.agentToClient, map[string]any{"jsonrpc": "2.0", "id": jsonv1.RawMessage(wire["id"]), "result": nil})
	}()
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	if err := pair.conn.Call(ctx, "a", map[string]any{}, nil); err == nil || !strings.Contains(err.Error(), "agent error") {
		t.Fatalf("error response = %v", err)
	}
	var out struct {
		X int `json:"x"`
	}
	if err := pair.conn.Call(ctx, "b", map[string]any{}, &out); err == nil || !strings.Contains(err.Error(), "invalid b response") {
		t.Fatalf("invalid response = %v", err)
	}
	if err := pair.conn.Call(ctx, "c", map[string]any{}, &out); err != nil {
		t.Fatalf("null result = %v", err)
	}
	// write failures -> ErrClosed.
	for _, tc := range []struct {
		name string
		w    io.Writer
	}{
		{"first write", &failWriter{failAfter: 0}},
		{"newline write", &failWriter{failAfter: 1}},
	} {
		c := NewConn(strings.NewReader(""), tc.w, nil)
		if err := c.Notify("x", map[string]any{}); !errors.Is(err, ErrClosed) {
			t.Errorf("%s err = %v", tc.name, err)
		}
	}
	// Marshal failure in write.
	c2 := NewConn(strings.NewReader(""), io.Discard, nil)
	if err := c2.Notify("x", map[string]any{"bad": make(chan int)}); err == nil || !strings.Contains(err.Error(), "serialize") {
		t.Fatalf("marshal error = %v", err)
	}
	// Call timeout forgets pending.
	hang := NewConn(strings.NewReader(""), io.Discard, nil)
	tctx, tcancel := context.WithTimeout(context.Background(), 10*time.Millisecond)
	defer tcancel()
	if err := hang.Call(tctx, "x", nil, nil); !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("call timeout = %v", err)
	}
	// answer with handler error and nil handler (method not found).
	h := &recordingHandler{requestErr: errors.New("handler failed")}
	ap := newConnPair(t, h)
	writeLine(t, ap.agentToClient, map[string]any{"jsonrpc": "2.0", "id": "9", "method": "m", "params": map[string]any{}})
	reply := ap.readClientLine(t)
	if !strings.Contains(string(reply["error"]), "handler failed") {
		t.Fatalf("answer error = %s", reply["error"])
	}
	np := newConnPair(t, nil)
	writeLine(t, np.agentToClient, map[string]any{"jsonrpc": "2.0", "id": "9", "method": "m"})
	reply = np.readClientLine(t)
	if !strings.Contains(string(reply["error"]), "method not found") {
		t.Fatalf("no handler answer = %s", reply["error"])
	}
	// Run ignores bad json and empty lines, invokes notification handler.
	rh := &recordingHandler{}
	in := strings.NewReader("\n{bad\n" + `{"jsonrpc":"2.0","method":"note"}` + "\n")
	rc := NewConn(in, io.Discard, rh)
	rc.Run()
	if got := rh.received(); len(got) != 1 || got[0] != "note" {
		t.Fatalf("notifications = %v", got)
	}

	// summarizeRaw variants.
	if summarizeRaw(nil) != "" || summarizeRaw(jsonv1.RawMessage(`{bad`)) != "{bad" {
		t.Fatal("summarizeRaw basic mismatch")
	}
	if got := summarizeRaw(jsonv1.RawMessage(`"text"`)); got != "text" {
		t.Fatalf("summarizeRaw string = %q", got)
	}
	if got := summarizeRaw(jsonv1.RawMessage(`{"a":1}`)); got != `{"a":1}` {
		t.Fatalf("summarizeRaw object = %q", got)
	}
	// Binary permission ids prefer the *_once variant, falling back to *_always.
	options := []PermissionOption{{OptionID: "a1", Kind: "allow_once"}, {OptionID: "a2", Kind: "allow_always"}, {OptionID: "d1", Kind: "reject_once"}, {OptionID: "d2", Kind: "reject_always"}}
	if allow := binaryOptionID(options, true); allow != "a1" {
		t.Fatalf("allow id = %q", allow)
	}
	if deny := binaryOptionID(options, false); deny != "d1" {
		t.Fatalf("deny id = %q", deny)
	}
	onlyAlways := []PermissionOption{{OptionID: "a2", Kind: "allow_always"}, {OptionID: "d2", Kind: "reject_always"}}
	if allow := binaryOptionID(onlyAlways, true); allow != "a2" {
		t.Fatalf("always fallback allow id = %q", allow)
	}
	if deny := binaryOptionID(onlyAlways, false); deny != "d2" {
		t.Fatalf("always fallback deny id = %q", deny)
	}
	if got := permissionResponse("yes")["outcome"].(map[string]any)["outcome"]; got != "selected" {
		t.Fatalf("permissionResponse = %v", got)
	}

	// Handler notifications with manager state.
	m := NewManager(NewSettingsStore(t.TempDir()))
	m.SetEmitter(func(string, any) {})
	hnd := &handler{manager: m}
	// Invalid JSON notifications are ignored.
	hnd.HandleNotification("session/update", jsonv1.RawMessage(`{bad`))
	hnd.HandleNotification("session/update", jsonv1.RawMessage(`{"sessionId":"s","update":{bad}}`))
	hnd.HandleNotification("_milk/route", jsonv1.RawMessage(`{bad`))
	hnd.HandleNotification("_milk/warning", jsonv1.RawMessage(`{bad`))
	hnd.HandleNotification("_auth/status_update", jsonv1.RawMessage(`{bad`))
	hnd.HandleNotification("unknown", jsonv1.RawMessage(`{}`))
	// Usage status update.
	m.status.Model = "same"
	hnd.HandleNotification("session/update", jsonv1.RawMessage(`{"sessionId":"s","update":{"sessionUpdate":"usage_update","_meta":{"_claude/model":"same"}}}`))
	if m.Status().Model != "same" {
		t.Fatal("same model changed")
	}
	hnd.HandleNotification("session/update", jsonv1.RawMessage(`{"sessionId":"s","update":{"sessionUpdate":"usage_update","_meta":{"_claude/model":"new-model"}}}`))
	if m.Status().Model != "new-model" {
		t.Fatalf("model = %q", m.Status().Model)
	}
	hnd.HandleNotification("session/update", jsonv1.RawMessage(`{"sessionId":"s","update":{"sessionUpdate":"usage_update"}}`))
	// Auth status.
	hnd.HandleNotification("_auth/status_update", jsonv1.RawMessage(`{"authStatus":{"label":""}}`))
	hnd.HandleNotification("_auth/status_update", jsonv1.RawMessage(`{"authStatus":{"label":"Pro"}}`))
	if m.Status().Backend != "Pro" {
		t.Fatalf("backend = %q", m.Status().Backend)
	}
	hnd.HandleNotification("_auth/status_update", jsonv1.RawMessage(`{"authStatus":{"label":"API","detail":"key"}}`))
	if m.Status().Backend != "API · key" {
		t.Fatalf("backend detail = %q", m.Status().Backend)
	}
	// Config option update: unknown session / scoped session ignored; known chat stored.
	m.rootBySession["s1"] = "/root"
	m.scopeBySession["s1"] = ""
	m.rootBySession["s2"] = "/root"
	m.scopeBySession["s2"] = "task"
	hnd.HandleNotification("session/update", jsonv1.RawMessage(`{"sessionId":"s1","update":{"sessionUpdate":"config_option_update","configOptions":[{"id":"m","currentValue":"v"}]}}`))
	if len(m.controls["/root"]) != 1 || m.controls["/root"][0].CurrentValue != "v" {
		t.Fatalf("controls = %+v", m.controls["/root"])
	}
	hnd.HandleNotification("session/update", jsonv1.RawMessage(`{"sessionId":"s2","update":{"sessionUpdate":"config_option_update","configOptions":[{"id":"m","currentValue":"scoped"}]}}`))
	if m.controls["/root"][0].CurrentValue != "v" {
		t.Fatal("scoped session overwrote chat controls")
	}
	hnd.HandleNotification("session/update", jsonv1.RawMessage(`{"sessionId":"s1","update":{"sessionUpdate":"config_option_update","configOptions":"bad"}}`))
	// Commands.
	hnd.HandleNotification("session/update", jsonv1.RawMessage(`{"sessionId":"s1","update":{"sessionUpdate":"available_commands_update","availableCommands":"bad"}}`))
	hnd.HandleNotification("session/update", jsonv1.RawMessage(`{"sessionId":"s1","update":{"sessionUpdate":"available_commands_update","availableCommands":[{"name":"/","description":"empty"},{"name":"/run","description":"run it","input":{"hint":"arg"}}]}}`))
	if commands := m.commands["/root"]; len(commands) != 1 || commands[0].Name != "run" || commands[0].Hint != "arg" {
		t.Fatalf("commands = %+v", m.commands["/root"])
	}
	hnd.HandleNotification("session/update", jsonv1.RawMessage(`{"sessionId":"s2","update":{"sessionUpdate":"available_commands_update","availableCommands":[{"name":"/x"}]}}`))
	if len(m.commands["/root"]) != 1 {
		t.Fatal("scoped commands stored")
	}
	hnd.HandleNotification("session/update", jsonv1.RawMessage(`{"sessionId":"unknown","update":{"sessionUpdate":"available_commands_update","availableCommands":[{"name":"/x"}]}}`))
	// Turns and ambient flows.
	m.turns["s1"] = "tok"
	hnd.HandleNotification("session/update", jsonv1.RawMessage(`{"sessionId":"s1","update":{"sessionUpdate":"plan","entries":[{"content":"a","status":"pending"}]}}`))
	hnd.HandleNotification("session/update", jsonv1.RawMessage(`{"sessionId":"s1","update":{"sessionUpdate":"plan_update","plan":{"entries":[{"content":"b","status":"done"}]}}}`))
	hnd.HandleNotification("session/update", jsonv1.RawMessage(`{"sessionId":"s1","update":{"sessionUpdate":"plan","entries":"bad"}}`))
	hnd.HandleNotification("session/update", jsonv1.RawMessage(`{"sessionId":"s1","update":{"sessionUpdate":"state_update","state":"bad-json"}}`))
	hnd.HandleNotification("session/update", jsonv1.RawMessage(`{"sessionId":"s1","update":{"sessionUpdate":"state_update","state":"running","_meta":{"milk/route":{"agent":"a","target":"t","reason":"r"}}}}`))
	hnd.HandleNotification("session/update", jsonv1.RawMessage(`{"sessionId":"s1","update":{"sessionUpdate":"state_update","state":"idle","stopReason":"done"}}`))
	hnd.HandleNotification("session/update", jsonv1.RawMessage(`{"sessionId":"s1","update":{"sessionUpdate":"agent_message_chunk","content":"bad"}}`))
	hnd.HandleNotification("session/update", jsonv1.RawMessage(`{"sessionId":"s1","update":{"sessionUpdate":"agent_message_chunk","content":{"type":"text","text":""}}}`))
	hnd.HandleNotification("session/update", jsonv1.RawMessage(`{"sessionId":"s1","update":{"sessionUpdate":"agent_msg_bad"}}`))
	hnd.HandleNotification("session/update", jsonv1.RawMessage(`{"sessionId":"s1","update":{"sessionUpdate":"agent_message_chunk","content":{"type":"text","text":"hi"}}}`))
	hnd.HandleNotification("session/update", jsonv1.RawMessage(`{"sessionId":"s1","update":{"sessionUpdate":"agent_thought_chunk","content":{"type":"text","text":"think"}}}`))
	hnd.HandleNotification("session/update", jsonv1.RawMessage(`{"sessionId":"s1","update":{"sessionUpdate":"tool_call","toolCallId":"t1","name":"name","status":"pending","rawOutput":"ok"}}`))
	hnd.HandleNotification("session/update", jsonv1.RawMessage(`{"sessionId":"s1","update":{"sessionUpdate":"tool_call_update","toolCallId":"t1","title":"Title"}}`))
	hnd.HandleNotification("session/update", jsonv1.RawMessage(`{"sessionId":"s1","update":{"sessionUpdate":"tool_call","toolCallId":1}}`))
	hnd.HandleNotification("session/update", jsonv1.RawMessage(`{"sessionId":"s1","update":{"sessionUpdate":"tool_call_content_chunk","toolCallId":"t1","content":{"content":{"text":"out"}}}}`))
	hnd.HandleNotification("session/update", jsonv1.RawMessage(`{"sessionId":"s1","update":{"sessionUpdate":"tool_call_content_chunk","toolCallId":"t1"}}`))
	hnd.HandleNotification("session/update", jsonv1.RawMessage(`{"sessionId":"s1","update":{"sessionUpdate":"tool_call_content_chunk","toolCallId":1}}`))
	// Ambient turn: running without token, then idle drops it.
	m.turns = map[string]string{}
	hnd.HandleNotification("session/update", jsonv1.RawMessage(`{"sessionId":"s1","update":{"sessionUpdate":"state_update","state":"running"}}`))
	if m.ambient["s1"] == "" {
		t.Fatal("ambient token not created")
	}
	hnd.HandleNotification("session/update", jsonv1.RawMessage(`{"sessionId":"s1","update":{"sessionUpdate":"state_update","state":"idle"}}`))
	if m.ambient["s1"] != "" {
		t.Fatal("ambient token not cleared")
	}
	// Route and warning need a sole token.
	m.turns = map[string]string{"s1": "tok"}
	hnd.HandleNotification("_milk/route", jsonv1.RawMessage(`{"agent":"a","target":"t","reason":"r"}`))
	hnd.HandleNotification("_milk/warning", jsonv1.RawMessage(`{"message":"careful"}`))
	m.turns = map[string]string{}
	hnd.HandleNotification("_milk/route", jsonv1.RawMessage(`{"agent":"a"}`))
	hnd.HandleNotification("_milk/warning", jsonv1.RawMessage(`{"message":"ignored"}`))
	if m.soleToken() != "" {
		t.Fatal("soleToken with no turns must be empty")
	}
	m.turns = map[string]string{"a": "1", "b": "2"}
	if m.soleToken() != "" {
		t.Fatal("soleToken with two turns must be empty")
	}
	m.turns = map[string]string{}
	m.ambient = map[string]string{"s": "bg"}
	if m.soleToken() != "bg" {
		t.Fatal("soleToken must return ambient token")
	}
	if got := m.beginAmbient("s"); got != "bg" {
		t.Fatalf("beginAmbient reused = %q", got)
	}
}

type failWriter struct {
	failAfter int
	writes    int
}

func (w *failWriter) Write(p []byte) (int, error) {
	if w.writes >= w.failAfter {
		return 0, errors.New("write failed")
	}
	w.writes++
	return len(p), nil
}

//nolint:gocyclo // linear list of independent assertions
func TestMilkCovExtraSessionControlsImagesAndPermissions(t *testing.T) {
	// promptBlocks limit branches.
	m := NewManager(NewSettingsStore(t.TempDir()))
	if _, _, err := m.promptBlocks(PromptRequest{Message: "x", Images: make([]ImageAttachment, 5)}); err == nil || !strings.Contains(err.Error(), "at most four") {
		t.Fatalf("too many images = %v", err)
	}
	if _, _, err := m.promptBlocks(PromptRequest{Message: "x", Images: []ImageAttachment{{Name: "big.png", MimeType: "image/png", Data: strings.Repeat("A", 6*1024*1024+1)}}}); err == nil || !strings.Contains(err.Error(), "4 MiB") {
		t.Fatalf("too long base64 = %v", err)
	}
	if _, _, err := m.promptBlocks(PromptRequest{Message: "x", Images: []ImageAttachment{{Name: "bad.png", MimeType: "image/png", Data: "!!!"}}}); err == nil || !strings.Contains(err.Error(), "invalid or oversized") {
		t.Fatalf("bad base64 = %v", err)
	}
	// Build valid PNG bytes of 3 MiB each to exceed total 8 MiB.
	pngPrefix := []byte{137, 80, 78, 71, 13, 10, 26, 10}
	big := append(append([]byte{}, pngPrefix...), bytes.Repeat([]byte{0}, 3*1024*1024)...)
	bigData := base64.StdEncoding.EncodeToString(big)
	img := ImageAttachment{Name: "a.png", MimeType: "image/png", Data: bigData}
	if _, _, err := m.promptBlocks(PromptRequest{Message: "x", Images: []ImageAttachment{img, img, img}}); err == nil || !strings.Contains(err.Error(), "8 MiB") {
		t.Fatalf("total too big = %v", err)
	}
	// Attachment directory failures.
	originalRoot := attachmentRoot
	t.Cleanup(func() { attachmentRoot = originalRoot })
	file := filepath.Join(t.TempDir(), "file")
	_ = os.WriteFile(file, []byte("x"), 0o644)
	attachmentRoot = func() string { return filepath.Join(file, "sub") }
	small := ImageAttachment{Name: "../weird name!?.png", MimeType: "image/png", Data: base64.StdEncoding.EncodeToString(pngPrefix)}
	if _, _, err := m.promptBlocks(PromptRequest{Message: "x", Images: []ImageAttachment{small}}); err == nil || !strings.Contains(err.Error(), "cannot prepare") {
		t.Fatalf("attachment dir error = %v", err)
	}
	attachmentRoot = func() string { return t.TempDir() }
	if _, _, err := m.promptBlocks(PromptRequest{Message: "x", Images: []ImageAttachment{small}}); err != nil {
		t.Fatalf("sandboxed attachment failed: %v", err)
	}
	if got := safeAttachmentName("!!!"); got != "image" {
		t.Fatalf("safeAttachmentName empty = %q", got)
	}
	if got := safeAttachmentName(strings.Repeat("a", 100)); len(got) != 60 {
		t.Fatalf("safeAttachmentName trunc = %d", len(got))
	}
	if got := safeAttachmentName("a..b_c-d"); got != "a..b_c-d" {
		t.Fatalf("safeAttachmentName kept = %q", got)
	}
	for mime, want := range map[string]string{"image/png": ".png", "image/jpeg": ".jpg", "image/gif": ".gif", "image/webp": ".webp", "text/plain": ""} {
		if got := extensionForMIME(mime); got != want {
			t.Errorf("extensionForMIME(%q) = %q", mime, got)
		}
	}
	if got := prefixPaths([]string{"a", "b"}); len(got) != 2 || got[0] != "@a" {
		t.Fatalf("prefixPaths = %v", got)
	}
	if got := RedactPromptText("  secret sk-12345678901234567890  "); strings.Contains(got, "sk-1234567890") {
		t.Fatalf("RedactPromptText = %q", got)
	}

	// controlHasValue nested and empty.
	if !controlHasValue([]ControlValue{{Name: "g", Options: []ControlValue{{Value: "x"}}}}, "x") {
		t.Fatal("nested value not found")
	}
	if controlHasValue([]ControlValue{{Value: ""}}, "") {
		t.Fatal("empty value should not count")
	}
	// SessionControls error paths.
	if _, err := m.SessionControls(""); err == nil || !strings.Contains(err.Error(), "start the agent") {
		t.Fatalf("not ready controls = %v", err)
	}
	m.status.State = StateReady
	if _, err := m.SessionControls("  "); err == nil || !strings.Contains(err.Error(), "open a project first") {
		t.Fatalf("empty root controls = %v", err)
	}
	// sessionFor with no connection -> error.
	if _, err := m.SessionControls(t.TempDir()); err == nil || !errors.Is(err, ErrClosed) {
		t.Fatalf("no conn controls = %v", err)
	}
	// SetSessionControl unknown control and invalid value.
	m.sessions["/p"] = "s1"
	m.controls["/p"] = []SessionControl{{ID: "think", Type: "boolean"}, {ID: "mode", Type: "select", Options: []ControlValue{{Value: "a"}}}}
	if _, err := m.SetSessionControl(context.Background(), "/p", "missing", "x"); err == nil || !strings.Contains(err.Error(), "does not offer") {
		t.Fatalf("unknown control = %v", err)
	}
	if _, err := m.SetSessionControl(context.Background(), "/p", "think", "not-bool"); err == nil || !strings.Contains(err.Error(), "choose a value") {
		t.Fatalf("bad bool = %v", err)
	}
	if _, err := m.SetSessionControl(context.Background(), "/p", "mode", "b"); err == nil {
		t.Fatal("unadvertised value accepted")
	}
	if _, err := m.SetSessionControl(context.Background(), "/p", "think", true); err == nil || !errors.Is(err, ErrClosed) {
		t.Fatalf("no conn set = %v", err)
	}
	// _legacy_model uses session/set_model with v1 protocol.
	m2 := NewManager(NewSettingsStore(t.TempDir()))
	m2.agent.Protocol = 1
	m2.controls["/p"] = []SessionControl{{ID: "_legacy_model", Type: "select", Options: []ControlValue{{Value: "m2"}}}}
	m2.sessions["/p"] = "s1"
	pair := newConnPair(t, &handler{manager: m2})
	m2.current = &process{conn: pair.conn}
	m2.status.State = StateReady
	request := make(chan map[string]any, 1)
	go func() {
		wire := pair.readClientLine(t)
		var params map[string]any
		_ = jsonv1.Unmarshal(wire["params"], &params)
		var method string
		_ = jsonv1.Unmarshal(wire["method"], &method)
		params["method"] = method
		request <- params
		writeLine(t, pair.agentToClient, map[string]any{"jsonrpc": "2.0", "id": jsonv1.RawMessage(wire["id"]), "result": map[string]any{"configOptions": []map[string]any{{"id": "_legacy_model", "currentValue": "m2"}}}})
	}()
	res, err := m2.SetSessionControl(context.Background(), "/p", "_legacy_model", "m2")
	if err != nil {
		t.Fatal(err)
	}
	params := <-request
	if params["method"] != "session/set_model" || params["modelId"] != "m2" {
		t.Fatalf("legacy params = %+v", params)
	}
	if len(res.Controls) != 1 || res.Controls[0].CurrentValue != "m2" {
		t.Fatalf("controls = %+v", res.Controls)
	}

	// Project permissions store.
	store := NewProjectPermissionStore(filepath.Join(t.TempDir(), "data"))
	if got := store.Rules(""); got != nil {
		t.Fatalf("empty root rules = %v", got)
	}
	if _, err := store.Save("  ", nil); err == nil {
		t.Fatal("save empty root accepted")
	}
	if _, err := store.Save(t.TempDir(), map[string]string{"read": "bogus"}); err == nil {
		t.Fatal("invalid save accepted")
	}
	root := t.TempDir()
	if _, err := store.Save(root, map[string]string{"read": "allow", "write": "deny"}); err != nil {
		t.Fatal(err)
	}
	if rules := store.Rules(root); rules["read"] != "allow" || rules["write"] != "deny" {
		t.Fatalf("rules = %v", rules)
	}
	if _, err := store.Save(root, map[string]string{}); err != nil {
		t.Fatal(err)
	}
	if rules := store.Rules(root); rules != nil {
		t.Fatalf("rules after clear = %v", rules)
	}
	if err := store.Forget(root); err != nil {
		t.Fatal(err)
	}
	if err := store.Forget(root); err != nil {
		t.Fatal(err)
	}
	// Invalid entry in file falls back to delete on load.
	if _, err := store.Save(root, map[string]string{"read": "allow"}); err != nil {
		t.Fatal(err)
	}
	data, _ := os.ReadFile(store.path)
	_ = os.WriteFile(store.path, bytes.Replace(data, []byte(`"allow"`), []byte(`"bogus"`), 1), 0o600)
	if rules := store.Rules(root); rules != nil {
		t.Fatalf("invalid stored rules loaded = %v", rules)
	}
	// write errors.
	blocked := filepath.Join(t.TempDir(), "file")
	_ = os.WriteFile(blocked, []byte("x"), 0o644)
	if _, err := NewProjectPermissionStore(filepath.Join(blocked, "sub")).Save(root, map[string]string{"read": "allow"}); err == nil {
		t.Fatal("write under file succeeded")
	}
	// mainWorktree variants.
	noGit := t.TempDir()
	if got := mainWorktree(noGit); got != noGit {
		t.Fatalf("mainWorktree no .git = %q", got)
	}
	notGitdir := t.TempDir()
	_ = os.WriteFile(filepath.Join(notGitdir, ".git"), []byte("garbage"), 0o644)
	if got := mainWorktree(notGitdir); got != notGitdir {
		t.Fatalf("mainWorktree garbage = %q", got)
	}
	weird := t.TempDir()
	_ = os.WriteFile(filepath.Join(weird, ".git"), []byte("gitdir: /tmp/not-a-repo/x"), 0o644)
	if got := mainWorktree(weird); got != weird {
		t.Fatalf("mainWorktree weird = %q", got)
	}
	// Valid linked worktree with absolute and relative gitdir. Real git also writes the
	// back-pointer <main>/.git/worktrees/<name>/gitdir -> <wt>/.git, which mainWorktree requires.
	main := t.TempDir()
	wt := filepath.Join(t.TempDir(), "wt")
	_ = os.MkdirAll(filepath.Join(main, ".git", "worktrees", "wt"), 0o755)
	_ = os.MkdirAll(wt, 0o755)
	_ = os.WriteFile(filepath.Join(wt, ".git"), []byte("gitdir: "+filepath.Join(main, ".git", "worktrees", "wt")+"\n"), 0o644)
	_ = os.WriteFile(filepath.Join(main, ".git", "worktrees", "wt", "gitdir"), []byte(filepath.Join(wt, ".git")+"\n"), 0o644)
	if got := mainWorktree(wt); !strings.EqualFold(filepath.Clean(got), filepath.Clean(main)) {
		t.Fatalf("mainWorktree abs = %q want %q", got, main)
	}
	_ = os.WriteFile(filepath.Join(wt, ".git"), []byte("gitdir: ../../.git/worktrees/wt\n"), 0o644)
	// relative path resolution: build proper relative link
	relMain := t.TempDir()
	relWT := filepath.Join(relMain, "sub", "wt")
	_ = os.MkdirAll(filepath.Join(relMain, ".git", "worktrees", "wt"), 0o755)
	_ = os.MkdirAll(relWT, 0o755)
	_ = os.WriteFile(filepath.Join(relWT, ".git"), []byte("gitdir: ../../.git/worktrees/wt\n"), 0o644)
	_ = os.WriteFile(filepath.Join(relMain, ".git", "worktrees", "wt", "gitdir"), []byte(filepath.Join(relWT, ".git")+"\n"), 0o644)
	if got := mainWorktree(relWT); !strings.EqualFold(filepath.Clean(got), filepath.Clean(relMain)) {
		t.Fatalf("mainWorktree rel = %q want %q", got, relMain)
	}
	// combinePermission truth table.
	cases := [][3]string{{RuleDeny, RuleDeny, RuleDeny}, {RuleDeny, RuleAsk, RuleDeny}, {RuleAsk, RuleDeny, RuleDeny}, {RuleAllow, RuleDeny, RuleDeny}, {RuleAsk, RuleAllow, RuleAllow}, {RuleAsk, RuleAsk, RuleAsk}}
	for _, tc := range cases {
		if got := combinePermission(tc[0], tc[1]); got != tc[2] {
			t.Errorf("combinePermission(%q,%q) = %q want %q", tc[0], tc[1], got, tc[2])
		}
	}
}

func TestRPCErrorProviderHint(t *testing.T) {
	for message, want := range map[string]string{
		`402: {"message":"Insufficient Balance","type":"insufficient_balance_error"}`: "HTTP 402",
		`401: unauthorized`: "HTTP 401",
		`429: too many`:     "HTTP 429",
		`boom`:              "agent error -32603: boom",
	} {
		if got := (&rpcError{Code: -32603, Message: message}).Error(); !strings.Contains(got, want) {
			t.Errorf("%q -> %q, want %q", message, got, want)
		}
	}
}

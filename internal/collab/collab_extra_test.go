package collab

import (
	jsonv1 "encoding/json"
	"encoding/json/v2"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/Andrea-Cavallo/adOmnia/internal/storage"
	"github.com/gorilla/websocket"
)

func extraPeer(role Role, joined time.Time) *peer {
	return &peer{send: make(chan Event, sendQueue), done: make(chan struct{}), participant: Participant{ID: "p", Role: role, JoinedAt: joined}}
}

func extraHostManager(rec *recorder) *Manager {
	emit := func(Event) {}
	if rec != nil {
		emit = rec.emit
	}
	m := NewManager(emit)
	m.mu.Lock()
	m.mode = ModeHost
	m.sessionID = "sess"
	m.self = Participant{ID: "host", Name: "Host", Role: RoleController, Host: true}
	m.invites = map[string]pendingInvite{}
	m.peers = map[string]*peer{}
	m.resumes = map[string]resumeTicket{}
	m.seq = 0
	m.mu.Unlock()
	return m
}

func TestExtraManagerHostInviteAndNames(t *testing.T) {
	m := NewManager(nil)
	if _, err := m.Host("", 0, "x"); err == nil {
		t.Fatal("empty ip accepted")
	}
	if _, err := m.Host("not-an-ip", 0, "x"); err == nil {
		t.Fatal("invalid ip accepted")
	}
	if _, err := m.Host("0.0.0.0", 0, "x"); err == nil {
		t.Fatal("unspecified ip accepted")
	}
	if _, err := m.Host("127.0.0.1", -1, "x"); err == nil || !strings.Contains(err.Error(), "porta") {
		t.Fatalf("negative port err = %v", err)
	}
	if _, err := m.Host("127.0.0.1", 70000, "x"); err == nil {
		t.Fatal("too large port accepted")
	}
	if _, err := m.CreateInvite(RoleEditor, time.Minute); !errors.Is(err, errNotHost) {
		t.Fatalf("invite while idle err = %v", err)
	}

	st, err := m.Host("127.0.0.1", 0, " Alice\x00 ")
	if err != nil {
		t.Fatal(err)
	}
	defer m.Stop()
	if st.Mode != ModeHost || st.PendingInvite != 0 || st.Participants[0].Name != "Alice" {
		t.Fatalf("host status = %+v", st)
	}
	if _, err := m.Host("127.0.0.1", 0, "Bob"); !errors.Is(err, errBusy) {
		t.Fatalf("second host err = %v", err)
	}
	if _, err := m.CreateInvite(Role("bogus"), time.Second); err == nil {
		t.Fatal("invalid invite role accepted")
	}
	inv, err := m.CreateInvite(RoleEditor, 0)
	if err != nil {
		t.Fatal(err)
	}
	if time.Until(inv.ExpiresAt) < 14*time.Minute || time.Until(inv.ExpiresAt) > 16*time.Minute {
		t.Fatalf("default ttl = %v", time.Until(inv.ExpiresAt))
	}
	inv2, err := m.CreateInvite(RoleViewer, 72*time.Hour)
	if err != nil {
		t.Fatal(err)
	}
	if time.Until(inv2.ExpiresAt) > 24*time.Hour+time.Minute {
		t.Fatalf("ttl not clamped: %v", time.Until(inv2.ExpiresAt))
	}
	if st := m.Status(); st.PendingInvite != 2 {
		t.Fatalf("pending invites = %d", st.PendingInvite)
	}
	// cleanName behavior
	cases := map[string]string{
		"":                      "Anonimo",
		"   ":                   "Anonimo",
		"\x00\x01":              "Anonimo",
		" a\tb ":                "ab",
		"Alice":                 "Alice",
		strings.Repeat("é", 70): strings.Repeat("é", maxNameLength),
	}
	for in, want := range cases {
		if got := cleanName(in); got != want {
			t.Fatalf("cleanName(%q) = %q want %q", in, got, want)
		}
	}
}

func TestExtraInviteParsingAndLocalAddresses(t *testing.T) {
	for _, code := range []string{"", "not-a-url", "adomnia-collab://127.0.0.1/t?t=x", "adomnia-collab://127.0.0.1:1?t=short&fp=short"} {
		if _, err := parseInvite(code); err == nil {
			t.Fatalf("accepted invalid invite %q", code)
		}
	}
	token := strings.Repeat("a", 64)
	fp := strings.Repeat("A", 64)
	code := formatInvite("127.0.0.1:1234", token, fp)
	inv, err := parseInvite("  " + code + "  ")
	if err != nil {
		t.Fatal(err)
	}
	if inv.Address != "127.0.0.1:1234" || inv.Token != token || inv.Fingerprint != strings.ToLower(fp) {
		t.Fatalf("parsed invite = %+v", inv)
	}
	_ = LocalAddresses()
}

func TestExtraShareSanitization(t *testing.T) {
	// invalid source id
	if _, err := sanitizeShare(Share{Kind: ShareRequest, SourceID: "x", Data: jsonv1.RawMessage(`{}`)}); err == nil {
		t.Fatal("source id accepted for non collection")
	}
	if _, err := sanitizeShare(Share{Kind: ShareCollection, SourceID: strings.Repeat("x", 129), Data: jsonv1.RawMessage(`{}`)}); err == nil {
		t.Fatal("long source id accepted")
	}
	if _, err := sanitizeShare(Share{Kind: ShareCollection, SourceID: "a\nb", Data: jsonv1.RawMessage(`{}`)}); err == nil {
		t.Fatal("source id with newline accepted")
	}
	if _, err := sanitizeShare(Share{Kind: "bogus", Data: jsonv1.RawMessage(`{}`)}); err == nil {
		t.Fatal("invalid kind accepted")
	}
	if _, err := sanitizeShare(Share{Kind: ShareRequest, Data: nil}); err == nil {
		t.Fatal("empty data accepted")
	}
	if _, err := sanitizeShare(Share{Kind: ShareRequest, Data: make([]byte, maxMessageBytes+1)}); err == nil {
		t.Fatal("oversized data accepted")
	}
	if _, err := sanitizeShare(Share{Kind: ShareRequest, Data: jsonv1.RawMessage(`{}`), SecretVariables: []string{"x"}}); err == nil {
		t.Fatal("secret vars accepted for non environment")
	}
	if _, err := sanitizeShare(Share{Kind: ShareEnvironments, Data: jsonv1.RawMessage(`not json`)}); err == nil {
		t.Fatal("invalid environments JSON accepted")
	}
	if _, err := sanitizeShare(Share{Kind: ShareRequest, Data: jsonv1.RawMessage(`{"a":`)}); err == nil {
		t.Fatal("invalid JSON data accepted")
	}
	// valid with empty title -> Anonimo eventually, id assigned, revision set
	share, err := PreviewShare(ShareRequest, "   ", jsonv1.RawMessage(`{"url":"/x"}`))
	if err != nil {
		t.Fatal(err)
	}
	if share.ID == "" || share.Title != "Anonimo" || share.Revision == "" {
		t.Fatalf("share = %+v", share)
	}
	// environments: private excluded, selected secret restored, vault refs excluded, duplicate ids rejected
	envs := jsonv1.RawMessage(`[
		{"id":"e1","name":"dev","private":true,"variables":[{"id":"hidden","value":"x"}]},
		{"id":"e2","name":"pub","variables":[
			{"id":"selected","key":"token","type":"secret","value":"chosen-secret"},
			{"id":"other","key":"apiKey","type":"secret","value":"other-secret"},
			{"id":"vaultref","key":"v","type":"secret","value":"vault:path#key"},
			{"key":"noid","value":"v"}
		]},
		{"id":"e3","name":"odd","variables":["not-a-map"]}
	]`)
	share, err = PreviewShareWithSecrets(ShareEnvironments, "Envs", envs, []string{"selected", "vaultref"})
	if err != nil {
		t.Fatal(err)
	}
	body := string(share.Data)
	if strings.Contains(body, "hidden") || strings.Contains(body, "other-secret") || strings.Contains(body, "vault:path") {
		t.Fatalf("leaked env content: %s", body)
	}
	if !strings.Contains(body, "chosen-secret") {
		t.Fatalf("selected secret not restored: %s", body)
	}
	// path for selected must not remain redacted
	for _, p := range share.Redacted {
		if strings.HasSuffix(p, "value") && strings.Contains(p, "[0]") && strings.Contains(p, "variables[0]") {
			// selected is variables[0] in e2 which is index 0 after private drop
			t.Fatalf("selected variable still redacted: %v", share.Redacted)
		}
	}
	// environmentPayload validation errors
	if _, _, err := environmentPayload(envs, make([]string, 65)); err == nil {
		t.Fatal("too many selected accepted")
	}
	if _, _, err := environmentPayload(jsonv1.RawMessage(`null`), nil); err == nil {
		t.Fatal("null envs accepted")
	}
	if _, _, err := environmentPayload(envs, []string{""}); err == nil {
		t.Fatal("empty selected id accepted")
	}
	dup := jsonv1.RawMessage(`[{"variables":[{"id":"a","value":"1"}]},{"variables":[{"id":"a","value":"2"}]}]`)
	if _, _, err := environmentPayload(dup, nil); err == nil || !strings.Contains(err.Error(), "duplicato") {
		t.Fatalf("duplicate id err = %v", err)
	}
	// restoreSelectedVariables invalid JSON path
	if out, red := restoreSelectedVariables(jsonv1.RawMessage(`bad`), map[string]string{"a": "v"}, []string{"x"}); string(out) != "bad" || len(red) != 1 {
		t.Fatalf("restore invalid = %s %v", out, red)
	}
	// restore skips non-map rows and removes value path
	data := jsonv1.RawMessage(`[{"variables":["skip",{"id":"a","value":"<redacted>"}]}]`)
	out, red := restoreSelectedVariables(data, map[string]string{"a": "plain"}, []string{"$[0].variables[1].value", "$[0].variables[1].key", "other"})
	if !strings.Contains(string(out), "plain") || len(red) != 2 || red[0] != "$[0].variables[1].key" || red[1] != "other" {
		t.Fatalf("restore result = %s %v", out, red)
	}
}

func TestExtraManagerIdleAndSyntheticShare(t *testing.T) {
	m := NewManager(nil)
	if _, err := m.Share(ShareRequest, "x", jsonv1.RawMessage(`{}`)); err == nil || !strings.Contains(err.Error(), "nessuna sessione") {
		t.Fatalf("idle share err = %v", err)
	}
	if _, err := m.SyncCollection("", "x", jsonv1.RawMessage(`{}`)); err == nil {
		t.Fatal("empty sync source accepted")
	}
	if _, err := m.SyncCollection("src", "x", jsonv1.RawMessage(`{"bad":`)); err == nil {
		t.Fatal("invalid sync data accepted")
	}
	if _, err := m.SyncCollection("src", "x", jsonv1.RawMessage(`{}`)); err == nil || !strings.Contains(err.Error(), "nessuna sessione") {
		t.Fatalf("idle sync err = %v", err)
	}
	if err := m.SetRole("x", RoleEditor); err == nil || !strings.Contains(err.Error(), "host") {
		t.Fatalf("idle setrole err = %v", err)
	}
	if err := m.Revoke("x"); err == nil || !strings.Contains(err.Error(), "host") {
		t.Fatalf("idle revoke err = %v", err)
	}
	m.Stop() // idle stop no panic
	// NewManager(nil) emit default is safe
	m2 := NewManager(nil)
	m2.emit(Event{})
	// marshalJSON/mustJSON error fallback
	if _, err := marshalJSON(func() {}); err == nil {
		t.Fatal("marshalJSON of func should error")
	}
	if got := string(mustJSON(func() {})); got != `"payload non serializzabile"` {
		t.Fatalf("mustJSON fallback = %s", got)
	}

	// synthetic host share to two peers
	rec := &recorder{}
	host := extraHostManager(rec)
	editor := extraPeer(RoleEditor, time.Now())
	editor.participant.ID = "editor"
	viewer := extraPeer(RoleViewer, time.Now())
	viewer.participant.ID = "viewer"
	host.peers["editor"] = editor
	host.peers["viewer"] = viewer
	if msg := host.relayShare("unknown", mustJSON(Share{Kind: ShareRequest, Data: jsonv1.RawMessage(`{}`)})); msg == "" {
		t.Fatal("unknown sender accepted")
	}
	if msg := host.relayShare("viewer", mustJSON(Share{Kind: ShareRequest, Data: jsonv1.RawMessage(`{}`)})); msg == "" {
		t.Fatal("viewer share accepted")
	}
	if msg := host.relayShare("editor", jsonv1.RawMessage(`not json`)); msg == "" {
		t.Fatal("invalid share JSON accepted")
	}
	if msg := host.relayShare("editor", mustJSON(Share{Kind: "bad", Data: jsonv1.RawMessage(`{}`)})); msg == "" {
		t.Fatal("invalid share kind accepted")
	}
	if msg := host.relayShare("editor", mustJSON(Share{Kind: ShareRequest, Data: jsonv1.RawMessage(`{"x":1}`)})); msg != "" {
		t.Fatalf("valid relay failed: %q", msg)
	}
	select {
	case e := <-viewer.send:
		if e.Type != EventShare || e.From != "editor" {
			t.Fatalf("relayed event = %+v", e)
		}
	default:
		t.Fatal("viewer did not receive share")
	}
	waitForEvent := func(ch chan Event) Event {
		select {
		case e := <-ch:
			return e
		case <-time.After(time.Second):
			t.Fatal("no event")
			return Event{}
		}
	}
	_ = waitForEvent
	// host publish to peers
	if _, err := host.Share(ShareRequest, "host share", jsonv1.RawMessage(`{"a":1}`)); err != nil {
		t.Fatal(err)
	}
	_ = waitForEvent(viewer.send)
	// SetRole updates resumes and broadcasts
	host.resumes["tok"] = resumeTicket{participant: Participant{ID: "editor", Role: RoleEditor}, expires: time.Now().Add(time.Hour)}
	if err := host.SetRole("editor", RoleViewer); err != nil {
		t.Fatal(err)
	}
	if host.peers["editor"].participant.Role != RoleViewer || host.resumes["tok"].participant.Role != RoleViewer {
		t.Fatal("role not propagated")
	}
	if err := host.SetRole("editor", Role("bad")); err == nil {
		t.Fatal("invalid role accepted by host")
	}
	if err := host.SetRole("nope", RoleEditor); err == nil {
		t.Fatal("unknown participant accepted")
	}
	// Revoke unknown and resume-only
	if err := host.Revoke("nope"); err == nil {
		t.Fatal("revoke unknown accepted")
	}
	// dropPeer expected mismatch / nil
	host.dropPeer("editor", extraPeer(RoleEditor, time.Now()))
	if host.peers["editor"] == nil {
		t.Fatal("dropPeer removed peer on mismatch")
	}
	host.dropPeer("missing")
	if err := host.Revoke("editor"); err != nil {
		t.Fatal(err)
	}
	// resume-only participant: remove from peers but keep resume
	host.peers = map[string]*peer{}
	host.resumes["tok"] = resumeTicket{participant: Participant{ID: "ghost", Role: RoleEditor}, expires: time.Now().Add(time.Hour)}
	if err := host.Revoke("ghost"); err != nil {
		t.Fatal(err)
	}
	if len(host.resumes) != 0 {
		t.Fatal("resume-only participant not revoked")
	}

	// guest branches
	g := NewManager(nil)
	g.mode = ModeGuest
	g.self = Participant{ID: "g", Role: RoleViewer}
	if _, err := g.Share(ShareRequest, "x", jsonv1.RawMessage(`{}`)); err == nil {
		t.Fatal("viewer guest share accepted")
	}
	g.self.Role = RoleEditor
	g.host = nil
	if _, err := g.Share(ShareRequest, "x", jsonv1.RawMessage(`{}`)); err == nil || !strings.Contains(err.Error(), "connessione") {
		t.Fatalf("guest without host err = %v", err)
	}
	closedHost := extraPeer(RoleController, time.Now())
	closedHost.close()
	g.host = closedHost
	if _, err := g.Share(ShareRequest, "x", jsonv1.RawMessage(`{}`)); err == nil || !strings.Contains(err.Error(), "connessione") {
		t.Fatalf("guest closed host err = %v", err)
	}
}

func TestExtraPeerEnqueueBranches(t *testing.T) {
	p := &peer{send: make(chan Event, 1), done: make(chan struct{})}
	if !p.enqueue(Event{Type: "a"}) {
		t.Fatal("first enqueue should succeed")
	}
	if p.enqueue(Event{Type: "b"}) {
		t.Fatal("overflow enqueue should fail")
	}
	select {
	case <-p.done:
	default:
		t.Fatal("overflow should close peer")
	}
	if p.enqueue(Event{Type: "d"}) {
		t.Fatal("enqueue on closed peer should fail")
	}
	p.close() // idempotent
}

func TestExtraAdmitBranches(t *testing.T) {
	rec := &recorder{}
	m := NewManager(rec.emit)
	// not host
	if _, reason := m.admit(hello{}, "1.2.3.4", extraPeer(RoleViewer, time.Now())); reason != "sessione chiusa" {
		t.Fatalf("not host reason = %q", reason)
	}
	host := extraHostManager(rec)
	// invalid token
	if _, reason := host.admit(hello{Token: "bad"}, "1.2.3.4", extraPeer(RoleViewer, time.Now())); reason == "" {
		t.Fatal("invalid token admitted")
	}
	// expired invite
	host.invites["tok-expired"] = pendingInvite{role: RoleEditor, expires: time.Now().Add(-time.Second)}
	if _, reason := host.admit(hello{Token: "tok-expired", Name: "A"}, "1.2.3.4", extraPeer(RoleEditor, time.Now())); reason != "invito scaduto" {
		t.Fatalf("expired reason = %q", reason)
	}
	if _, ok := host.invites["tok-expired"]; ok {
		t.Fatal("expired invite not removed")
	}
	// session full
	host.peers = map[string]*peer{}
	for i := range maxParticipants - 1 {
		host.peers[string(rune('a'+i))] = extraPeer(RoleViewer, time.Now())
	}
	host.invites["tok-full"] = pendingInvite{role: RoleViewer, expires: time.Now().Add(time.Minute)}
	if _, reason := host.admit(hello{Token: "tok-full", Name: "A"}, "1.2.3.4", extraPeer(RoleViewer, time.Now())); reason != "sessione piena" {
		t.Fatalf("full reason = %q", reason)
	}
	// resume tickets limit reached
	host.peers = map[string]*peer{}
	host.resumes = map[string]resumeTicket{}
	for i := range maxParticipants - 1 {
		host.resumes[string(rune('a'+i))] = resumeTicket{participant: Participant{ID: string(rune('a' + i))}, expires: time.Now().Add(time.Hour)}
	}
	host.invites["tok-resumes"] = pendingInvite{role: RoleViewer, expires: time.Now().Add(time.Minute)}
	if _, reason := host.admit(hello{Token: "tok-resumes", Name: "A"}, "1.2.3.4", extraPeer(RoleViewer, time.Now())); reason == "" || !strings.Contains(reason, "troppi partecipanti") {
		t.Fatalf("resumes full reason = %q", reason)
	}
	// successful admit
	host.resumes = map[string]resumeTicket{}
	host.invites = map[string]pendingInvite{"good": {role: RoleEditor, expires: time.Now().Add(time.Minute)}}
	p := extraPeer(RoleEditor, time.Now())
	participant, reason := host.admit(hello{Token: "good", Name: " Bob "}, "1.2.3.4", p)
	if reason != "" || participant.Name != "Bob" || participant.Role != RoleEditor {
		t.Fatalf("admit success = %+v %q", participant, reason)
	}
	if _, ok := host.invites["good"]; ok {
		t.Fatal("invite not consumed")
	}
	if host.peers[participant.ID] != p || len(host.resumes) != 1 {
		t.Fatal("participant or resume not registered")
	}
	select {
	case e := <-p.send:
		if e.Type != EventWelcome {
			t.Fatalf("first event = %+v", e)
		}
	default:
		t.Fatal("welcome not enqueued")
	}
	_ = rec
	// admit with resume token (delegates to admitResumeLocked)
	var resumeTok string
	for token := range host.resumes {
		resumeTok = token
	}
	p2 := extraPeer(RoleEditor, time.Now())
	if participant2, reason := host.admit(hello{Resume: resumeTok}, "5.6.7.8", p2); reason != "" || participant2.ID != participant.ID {
		t.Fatalf("resume admit = %+v %q", participant2, reason)
	}
}

func TestExtraNextLockedReplayTrimmingAndParticipants(t *testing.T) {
	m := extraHostManager(nil)
	for i := range 40 {
		e := m.nextLocked(Event{Type: EventShare, Payload: jsonv1.RawMessage(`{"x":1}`)})
		if e.Seq != uint64(i+1) {
			t.Fatalf("seq = %d", e.Seq)
		}
	}
	m.mu.Lock()
	if len(m.replay) != 32 || m.replayFloor == 0 || m.replayBytes == 0 {
		t.Fatalf("replay not trimmed: len=%d floor=%d bytes=%d", len(m.replay), m.replayFloor, m.replayBytes)
	}
	m.mu.Unlock()
	// participants sorted by JoinedAt
	m.peers = map[string]*peer{
		"late":  {participant: Participant{ID: "late", JoinedAt: time.Now().Add(time.Minute)}},
		"early": {participant: Participant{ID: "early", JoinedAt: time.Now()}},
	}
	list := m.participantsLocked()
	if len(list) != 3 || list[1].ID != "early" || list[2].ID != "late" {
		t.Fatalf("participants order = %+v", list)
	}
	// status includes project and disconnected states
	m.mu.Lock()
	m.recoveryPending = true
	m.mu.Unlock()
	if st := m.Status(); !st.Disconnected || !st.RecoveryPending {
		t.Fatalf("status recovery flags = %+v", st)
	}
	m.mu.Lock()
	m.recoveryPending = false
	m.mode = ModeGuest
	m.host = nil
	m.resumeToken = "tok"
	m.participants = []Participant{{ID: "a"}}
	m.guestDocuments = []string{"d"}
	m.mu.Unlock()
	if st := m.Status(); !st.Disconnected || len(st.Documents) != 1 || len(st.Participants) != 1 {
		t.Fatalf("guest disconnected status = %+v", st)
	}
	// checkpoint nextLocked replay payload over maxReplayBytes edge (large payload)
	m2 := extraHostManager(nil)
	big := make(jsonv1.RawMessage, maxReplayBytes+1)
	for i := range big {
		big[i] = 'x'
	}
	e := m2.nextLocked(Event{Type: EventShare, Payload: big})
	m2.mu.Lock()
	if len(m2.replay) != 0 || m2.replayFloor != e.Seq {
		t.Fatalf("oversize replay not dropped: %+v floor=%d", m2.replay, m2.replayFloor)
	}
	m2.mu.Unlock()
}

func TestExtraJoinAndHandlerErrors(t *testing.T) {
	// Join invalid invite
	if _, err := NewManager(nil).Join("bad", "x"); err == nil {
		t.Fatal("invalid invite join accepted")
	}
	// Join busy when hosting
	host, _ := startHost(t)
	inv, err := host.CreateInvite(RoleViewer, time.Minute)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := host.Join(inv.Code, "x"); !errors.Is(err, errBusy) {
		t.Fatalf("join busy err = %v", err)
	}
	// Join to unreachable host resets idle
	badCode := formatInvite("127.0.0.1:1", strings.Repeat("a", 64), strings.Repeat("0", 64))
	m := NewManager(nil)
	if _, err := m.Join(badCode, "Guest"); err == nil || !strings.Contains(err.Error(), "impossibile raggiungere") {
		t.Fatalf("unreachable join err = %v", err)
	}
	if st := m.Status(); st.Mode != ModeIdle {
		t.Fatalf("failed join did not reset: %+v", st)
	}
	// handleJoin rate-limited using synthetic guard
	m2 := NewManager(nil)
	for range guardFreeAttempts + 2 {
		m2.guard.fail("192.168.1.50")
	}
	req := httptest.NewRequest(http.MethodGet, wsPath, nil)
	req.RemoteAddr = "192.168.1.50:12345"
	rec := httptest.NewRecorder()
	m2.handleJoin(rec, req)
	if rec.Code != http.StatusTooManyRequests {
		t.Fatalf("rate limited status = %d", rec.Code)
	}
	// handleJoin invalid upgrade request (not websocket) hits upgrade error path
	req2 := httptest.NewRequest(http.MethodGet, wsPath, nil)
	req2.RemoteAddr = "192.168.1.51:12345"
	rec2 := httptest.NewRecorder()
	m2.handleJoin(rec2, req2)
	if rec2.Code == http.StatusTooManyRequests || rec2.Code == 0 {
		t.Fatalf("non-websocket status = %d", rec2.Code)
	}
	// malformed hello over real websocket through host listener closes connection
	wsURL := "wss://" + host.Status().Address + wsPath
	dialer := websocket.Dialer{TLSClientConfig: pinnedTLS(host.Status().Fingerprint), HandshakeTimeout: handshakeTimeout}
	conn, _, err := dialer.Dial(wsURL, nil)
	if err != nil {
		t.Fatal(err)
	}
	_ = conn.WriteJSON(Event{Type: "not-hello", Payload: jsonv1.RawMessage(`{}`)})
	_ = conn.SetReadDeadline(time.Now().Add(time.Second))
	var e Event
	if err := conn.ReadJSON(&e); err == nil {
		// host closes after invalid hello; reading should fail or EOF
		t.Fatalf("expected closed connection, got %+v", e)
	}
	_ = conn.Close()
	// origin header rejected by CheckOrigin: handler closes without upgrading
	// dial with invite to get welcome then send unsupported message
	inv2, err := host.CreateInvite(RoleEditor, time.Minute)
	if err != nil {
		t.Fatal(err)
	}
	parsed, err := parseInvite(inv2.Code)
	if err != nil {
		t.Fatal(err)
	}
	dialer2 := websocket.Dialer{TLSClientConfig: pinnedTLS(parsed.Fingerprint), HandshakeTimeout: handshakeTimeout}
	conn2, _, err := dialer2.Dial("wss://"+parsed.Address+wsPath, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer conn2.Close()
	if err := conn2.WriteJSON(Event{Type: EventHello, Payload: mustJSON(hello{Token: parsed.Token, Name: "Raw"})}); err != nil {
		t.Fatal(err)
	}
	if err := conn2.ReadJSON(&e); err != nil || e.Type != EventWelcome {
		t.Fatalf("welcome = %+v err=%v", e, err)
	}
	// send unsupported type -> error event
	if err := conn2.WriteJSON(Event{Type: "bogus"}); err != nil {
		t.Fatal(err)
	}
	for {
		if err := conn2.ReadJSON(&e); err != nil {
			break
		}
		if e.Type == EventError {
			break
		}
	}
	if e.Type != EventError {
		t.Fatalf("expected error event for unsupported type, got %+v", e)
	}
	// send document message with invalid payload -> error event
	if err := conn2.WriteJSON(Event{Type: EventDocument, Payload: jsonv1.RawMessage(`{"id":"nope","action":"update","data":"AQ=="}`)}); err != nil {
		t.Fatal(err)
	}
	_ = conn2.SetReadDeadline(time.Now().Add(2 * time.Second))
	for {
		if err := conn2.ReadJSON(&e); err != nil {
			break
		}
		if e.Type == EventError {
			break
		}
	}
	if e.Type != EventError {
		t.Fatalf("expected error for unknown doc, got %+v", e)
	}
	// send project request with empty id is ignored (no response/error), valid request gets response
	// Just exercise invalid project request path (ignored)
	_ = conn2.WriteJSON(Event{Type: eventProjectRequest, Payload: jsonv1.RawMessage(`{}`)})
	_ = conn2.Close()
}

func TestExtraValidateProjectAndReadProject(t *testing.T) {
	root := t.TempDir()
	if err := os.WriteFile(filepath.Join(root, "ok.txt"), []byte("hello"), 0o600); err != nil {
		t.Fatal(err)
	}
	info := ProjectInfo{ID: "pid", Name: "root"}
	host := extraHostManager(nil)
	if err := host.ValidateProjectDocument("ok.txt", "x"); err == nil || !strings.Contains(err.Error(), "host") {
		t.Fatalf("non-shared validate err = %v", err)
	}
	host.project = &sharedProject{info: info, root: root}
	host.projectInfo = &info
	if err := host.ValidateProjectDocument("ok.txt", "text"); err != nil {
		t.Fatalf("valid doc err = %v", err)
	}
	if err := host.ValidateProjectDocument("missing.txt", "text"); err == nil {
		t.Fatal("missing path accepted")
	}
	if err := host.ValidateProjectDocument("ok.txt", "bad\xff"); err == nil {
		t.Fatal("invalid UTF-8 accepted")
	}
	if err := host.ValidateProjectDocument("ok.txt", strings.Repeat("x", maxDocumentUpdate+1)); err == nil {
		t.Fatal("oversized content accepted")
	}
	if err := host.ValidateProjectDocument("ok.txt", `password = "longsecret"`); err == nil {
		t.Fatal("credential content accepted")
	}

	// readProject nil/mismatch
	if r := readProject(nil, projectRequest{ID: "1"}); r.Error == "" {
		t.Fatal("nil project should error")
	}
	p := &sharedProject{info: info, root: root}
	if r := readProject(p, projectRequest{ID: "1", ProjectID: "wrong"}); r.Error == "" {
		t.Fatal("wrong project id should error")
	}
	// projectPath rejections
	badPaths := []string{"", filepath.Join(root, "ok.txt"), "C:/x", "../x", "a\x00b", ".env", ".env.local", ".ssh/config", ".aws/creds", "node_modules/x", "a/b.pem", "a/b.json", "id_rsa", "id_ed25519", "credentials", "credentials.json", ".adomnia/x"}
	for _, path := range badPaths {
		if _, err := projectPath(root, path); err == nil {
			t.Fatalf("projectPath accepted %q", path)
		}
	}
	if _, err := projectPath(root, "missing.txt"); err == nil {
		t.Fatal("projectPath accepted missing file")
	}
	// private directory and symlink inside tree skipped
	if err := os.MkdirAll(filepath.Join(root, "node_modules"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, "node_modules", "x.js"), []byte("x"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(root, "sub"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, "sub", "f.txt"), []byte("ok"), 0o600); err != nil {
		t.Fatal(err)
	}
	// oversized file read
	if err := os.WriteFile(filepath.Join(root, "big.txt"), []byte(strings.Repeat("x", maxDocumentUpdate+1)), 0o600); err != nil {
		t.Fatal(err)
	}
	// binary file
	if err := os.WriteFile(filepath.Join(root, "bin.dat"), []byte("a\x00b"), 0o600); err != nil {
		t.Fatal(err)
	}
	// invalid utf8
	if err := os.WriteFile(filepath.Join(root, "badutf.txt"), []byte{0xff, 0xfe}, 0o600); err != nil {
		t.Fatal(err)
	}
	// credentials file
	if err := os.WriteFile(filepath.Join(root, "cred.txt"), []byte(`password = "verysecret"`), 0o600); err != nil {
		t.Fatal(err)
	}
	// tree listing
	tree := readProject(p, projectRequest{ID: "t", ProjectID: info.ID, Tree: true})
	if tree.Error != "" || len(tree.Entries) == 0 {
		t.Fatalf("tree = %+v", tree)
	}
	for _, e := range tree.Entries {
		if strings.Contains(e.Path, "node_modules") {
			t.Fatalf("private dir leaked: %+v", e)
		}
	}
	// tree error when root gone
	gone := &sharedProject{info: ProjectInfo{ID: "g"}, root: filepath.Join(t.TempDir(), "missing")}
	if r := readProject(gone, projectRequest{ID: "t", ProjectID: "g", Tree: true}); r.Error == "" {
		t.Fatal("missing root tree should error")
	}
	// errors per file
	for _, path := range []string{"missing.txt", "sub", "big.txt", "bin.dat", "badutf.txt", "cred.txt"} {
		r := readProject(p, projectRequest{ID: "e", ProjectID: info.ID, Path: path})
		if r.Error == "" {
			t.Fatalf("readProject(%q) should error", path)
		}
	}
	// success on nested file
	if r := readProject(p, projectRequest{ID: "ok", ProjectID: info.ID, Path: "sub/f.txt"}); r.Error != "" || r.File.Content != "ok" || r.File.Path != "sub/f.txt" {
		t.Fatalf("readProject success = %+v", r)
	}
}

func TestExtraProjectShareErrorsAndQueries(t *testing.T) {
	m := NewManager(nil)
	if _, err := m.ShareProject(filepath.Join(t.TempDir(), "missing")); err == nil {
		t.Fatal("missing project accepted")
	}
	file := filepath.Join(t.TempDir(), "f")
	if err := os.WriteFile(file, []byte("x"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := m.ShareProject(file); err == nil || !strings.Contains(err.Error(), "non valido") {
		t.Fatalf("file project err = %v", err)
	}
	root := t.TempDir()
	if _, err := m.ShareProject(root); err == nil || !strings.Contains(err.Error(), "host") {
		t.Fatalf("non-host share project err = %v", err)
	}
	host := extraHostManager(nil)
	info, err := host.ShareProject(root, "session-source")
	if err != nil {
		t.Fatal(err)
	}
	if info.SourceSessionID != "session-source" {
		t.Fatalf("source session = %q", info.SourceSessionID)
	}
	if _, err := host.ShareProject(root); err == nil || !strings.Contains(err.Error(), "chiudi la sessione") {
		t.Fatalf("second share err = %v", err)
	}
	// projectQuery host success/error
	if _, err := host.ProjectTree(); err != nil {
		t.Fatalf("host tree err = %v", err)
	}
	if _, err := host.ReadProjectFile("missing"); err == nil {
		t.Fatal("host missing file should error")
	}
	// idle manager project query -> no shared project
	idle := NewManager(nil)
	if _, err := idle.ProjectTree(); err == nil || !strings.Contains(err.Error(), "nessun progetto") {
		t.Fatalf("idle tree err = %v", err)
	}
	// idle with projectInfo but not host/guest -> connection unavailable
	idle.projectInfo = &info
	if _, err := idle.ProjectTree(); err == nil || !strings.Contains(err.Error(), "connessione") {
		t.Fatalf("idle with project err = %v", err)
	}
	// guest pending limit
	g := NewManager(nil)
	g.mode = ModeGuest
	g.projectInfo = &info
	g.host = extraPeer(RoleController, time.Now())
	g.pendingProjects = map[string]chan projectResponse{}
	for i := range 16 {
		g.pendingProjects[strings.Repeat("k", i+1)] = make(chan projectResponse, 1)
	}
	if _, err := g.ProjectTree(); err == nil || !strings.Contains(err.Error(), "troppe letture") {
		t.Fatalf("pending limit err = %v", err)
	}
	// guest with closed host connection
	g.pendingProjects = nil
	closedPeer := extraPeer(RoleController, time.Now())
	closedPeer.close()
	g.host = closedPeer
	if _, err := g.ProjectTree(); err == nil || !strings.Contains(err.Error(), "connessione persa") {
		t.Fatalf("closed host query err = %v", err)
	}
	// guest response success and error via pending channel
	for _, respErr := range []string{"", "boom"} {
		g2 := NewManager(nil)
		g2.mode = ModeGuest
		g2.projectInfo = &info
		hostPeer := extraPeer(RoleController, time.Now())
		g2.host = hostPeer
		done := make(chan struct {
			tree []ProjectEntry
			err  error
		}, 1)
		go func() {
			tree, err := g2.ProjectTree()
			done <- struct {
				tree []ProjectEntry
				err  error
			}{tree, err}
		}()
		// wait for request enqueue and pending entry
		var req projectRequest
		select {
		case e := <-hostPeer.send:
			if err := json.Unmarshal(e.Payload, &req); err != nil {
				t.Fatal(err)
			}
		case <-time.After(2 * time.Second):
			t.Fatal("no project request received")
		}
		g2.mu.Lock()
		ch := g2.pendingProjects[req.ID]
		g2.mu.Unlock()
		if ch == nil {
			t.Fatal("pending project request missing")
		}
		ch <- projectResponse{ID: req.ID, Entries: []ProjectEntry{{Path: "a"}}, Error: respErr}
		got := <-done
		if respErr != "" {
			if got.err == nil || !strings.Contains(got.err.Error(), respErr) {
				t.Fatalf("expected error %q, got %v", respErr, got.err)
			}
		} else if got.err != nil || len(got.tree) != 1 {
			t.Fatalf("guest tree response = %+v %v", got.tree, got.err)
		}
	}
	// guest peer done closes -> sessione chiusa
	g3 := NewManager(nil)
	g3.mode = ModeGuest
	g3.projectInfo = &info
	deadPeer := extraPeer(RoleController, time.Now())
	deadPeer.close()
	g3.host = deadPeer
	// enqueue would fail closed -> connessione persa; use open peer then close after enqueue
	openPeer := extraPeer(RoleController, time.Now())
	g3.host = openPeer
	done3 := make(chan error, 1)
	go func() {
		_, err := g3.ProjectTree()
		done3 <- err
	}()
	<-openPeer.send
	openPeer.close()
	if err := <-done3; err == nil || !strings.Contains(err.Error(), "sessione chiusa") {
		t.Fatalf("closed during query err = %v", err)
	}
}

func TestExtraServeProjectAndProjectPathErrors(t *testing.T) {
	root := t.TempDir()
	if err := os.WriteFile(filepath.Join(root, "a.txt"), []byte("content"), 0o600); err != nil {
		t.Fatal(err)
	}
	info := ProjectInfo{ID: "pid"}
	host := extraHostManager(nil)
	host.project = &sharedProject{info: info, root: root}
	host.projectInfo = &info
	// invalid requests ignored (no panic, no enqueue)
	for _, payload := range []string{`not json`, `{}`, `{"id":"` + strings.Repeat("i", 129) + `"}`, `{"id":"x","path":"` + strings.Repeat("p", 4097) + `"}`} {
		host.serveProject("unknown", jsonv1.RawMessage(payload))
	}
	// unknown peer ignored
	host.serveProject("nope", mustJSON(projectRequest{ID: "1", ProjectID: "pid", Path: "a.txt"}))
	// valid peer gets response
	p := extraPeer(RoleViewer, time.Now())
	host.peers["p1"] = p
	host.serveProject("p1", mustJSON(projectRequest{ID: "1", ProjectID: "pid", Path: "a.txt"}))
	select {
	case e := <-p.send:
		if e.Type != eventProjectResponse {
			t.Fatalf("response type = %q", e.Type)
		}
	default:
		t.Fatal("no project response enqueued")
	}
	// serveProject with no shared project -> response error
	p2 := extraPeer(RoleViewer, time.Now())
	host.peers["p2"] = p2
	host.project = nil
	host.serveProject("p2", mustJSON(projectRequest{ID: "2", ProjectID: "pid", Path: "a.txt"}))
	select {
	case e := <-p2.send:
		var r projectResponse
		_ = json.Unmarshal(e.Payload, &r)
		if r.Error == "" {
			t.Fatal("expected project error")
		}
	default:
		t.Fatal("no error response enqueued")
	}
	// synthetic guest/peer with nil conn enqueue works, no panic
	// projectPath through EnsureWithin with path containing ".." already rejected; symlink check with existing file inside root succeeds
	got, err := projectPath(root, "a.txt")
	if err != nil || !strings.HasSuffix(filepath.ToSlash(got), "a.txt") {
		t.Fatalf("projectPath valid = %q err=%v", got, err)
	}
	// hasProjectCredentials edge cases
	if !hasProjectCredentials("a.txt", []byte("-----BEGIN RSA PRIVATE KEY-----")) {
		t.Fatal("private key pattern not detected")
	}
	// Malformed structured files are not inspectable: fail-closed, they are refused as potential credentials.
	if !hasProjectCredentials("a.json", []byte("{not json")) {
		t.Fatal("invalid json must be refused fail-closed")
	}
	if !hasProjectCredentials("a.yaml", []byte(": bad: [")) {
		t.Fatal("invalid yaml must be refused fail-closed")
	}
	if !hasProjectCredentials("a.yaml", []byte("token: supersecret\n")) {
		t.Fatal("yaml credential not detected")
	}
	if hasProjectCredentials("a.txt", []byte("hello")) {
		t.Fatal("plain text should not be credential")
	}
	if !hasProjectCredentials("a.json", []byte(`{"nested":{"password":"longsecret"}}`)) {
		t.Fatal("nested json credential not detected")
	}
	// The native separator is accepted and the match ignores case.
	if !privateProjectPath(filepath.Join("dir", ".ENV")) || !privateProjectPath("dir/SECRET.PEM") || privateProjectPath("dir/readme.md") {
		t.Fatal("privateProjectPath mismatch")
	}
}

func TestExtraDashboardPointerBranches(t *testing.T) {
	// ensure errRateLimited and errors are usable
	if errRateLimited == nil || errNotHost == nil || errBusy == nil {
		t.Fatal("sentinel errors nil")
	}
	_ = errors.New
	_ = storage.DB
}

package collab

import (
	"encoding/base64"
	jsonv1 "encoding/json"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/Andrea-Cavallo/adOmnia/internal/storage"
	"github.com/Andrea-Cavallo/adOmnia/internal/vault"
)

type extraFailStore struct {
	readFn   func(string) (string, bool, error)
	writeFn  func(string, string) error
	saveFn   func(string, any) error
	loadFn   func(string, any) (bool, error)
	clearFn  func() error
	readData map[string]string
}

func (s *extraFailStore) read(key string) (string, bool, error) {
	if s.readFn != nil {
		return s.readFn(key)
	}
	v, ok := s.readData[key]
	return v, ok, nil
}
func (s *extraFailStore) write(key, value string) error {
	if s.writeFn != nil {
		return s.writeFn(key, value)
	}
	if s.readData == nil {
		s.readData = map[string]string{}
	}
	s.readData[key] = value
	return nil
}
func (s *extraFailStore) saveJSON(key string, value any) error {
	if s.saveFn != nil {
		return s.saveFn(key, value)
	}
	return nil
}
func (s *extraFailStore) loadJSON(key string, target any) (bool, error) {
	if s.loadFn != nil {
		return s.loadFn(key, target)
	}
	return false, nil
}
func (s *extraFailStore) clear() error {
	if s.clearFn != nil {
		return s.clearFn()
	}
	s.readData = nil
	return nil
}

func TestExtraRecoveryStoreNilAndFakeBranches(t *testing.T) {
	m := NewManager(nil)
	// nil store branches
	m.checkpointSession()
	m.checkpointReplay()
	m.checkpointDocument("doc")
	m.scheduleDocumentCheckpoint("doc")
	m.clearRecovery()
	if err := m.SaveInbox("x"); err == nil {
		t.Fatal("inbox without session accepted")
	}
	m.mode = ModeHost
	if err := m.SaveInbox("x"); err != nil {
		t.Fatalf("inbox with nil store should succeed: %v", err)
	}
	if inbox, err := m.Inbox(); err != nil || inbox != "[]" {
		t.Fatalf("nil inbox = %q err=%v", inbox, err)
	}
	if err := m.SaveDocumentBaseline("doc", base64.StdEncoding.EncodeToString([]byte("x"))); err == nil {
		t.Fatal("baseline on host accepted")
	}
	m.mode = ModeGuest
	if err := m.SaveDocumentBaseline("doc", base64.StdEncoding.EncodeToString([]byte("x"))); err != nil {
		t.Fatalf("baseline nil store should succeed: %v", err)
	}
	if data, err := m.DocumentBaseline("doc"); err != nil || data != "" {
		t.Fatalf("nil baseline = %q err=%v", data, err)
	}
	if err := m.DeleteDocumentBaseline("doc"); err != nil {
		t.Fatalf("delete nil store err=%v", err)
	}
	// validation errors for baseline
	if err := m.SaveDocumentBaseline("", "AQ=="); err == nil {
		t.Fatal("empty baseline id accepted")
	}
	if err := m.SaveDocumentBaseline("doc", "not-base64"); err == nil {
		t.Fatal("invalid baseline base64 accepted")
	}
	if err := m.SaveDocumentBaseline("doc", ""); err == nil {
		t.Fatal("empty baseline accepted")
	}
	oversized := make([]byte, base64.StdEncoding.EncodedLen(maxDocumentHistory+1))
	for i := range oversized {
		oversized[i] = 'A'
	}
	if err := m.SaveDocumentBaseline("doc", string(oversized)); err == nil {
		t.Fatal("oversized baseline accepted")
	}
	if _, err := m.DocumentBaseline(""); err == nil {
		t.Fatal("invalid baseline id read accepted")
	}
	if err := m.DeleteDocumentBaseline("bad\nid"); err == nil {
		t.Fatal("invalid baseline id delete accepted")
	}
	// reportRecovery
	m.reportRecovery(nil)
	m.mu.Lock()
	before := m.recoveryError
	m.mu.Unlock()
	m.reportRecovery(errors.New("boom"))
	m.mu.Lock()
	if m.recoveryError == before || !strings.Contains(m.recoveryError, "boom") {
		t.Fatalf("recoveryError = %q", m.recoveryError)
	}
	m.mu.Unlock()

	// fake store error propagation
	boom := errors.New("boom")
	m.store = &extraFailStore{
		writeFn: func(string, string) error { return boom },
		readFn:  func(string) (string, bool, error) { return "", false, boom },
		saveFn:  func(string, any) error { return boom },
		clearFn: func() error { return boom },
	}
	if err := m.SaveInbox("x"); !errors.Is(err, boom) {
		t.Fatalf("save inbox err = %v", err)
	}
	if _, err := m.Inbox(); !errors.Is(err, boom) {
		t.Fatalf("inbox err = %v", err)
	}
	if err := m.SaveDocumentBaseline("doc", base64.StdEncoding.EncodeToString([]byte("x"))); !errors.Is(err, boom) {
		t.Fatalf("save baseline err = %v", err)
	}
	if _, err := m.DocumentBaseline("doc"); !errors.Is(err, boom) {
		t.Fatalf("read baseline err = %v", err)
	}
	m.clearRecovery()
	m.mu.Lock()
	if !strings.Contains(m.recoveryError, "boom") {
		t.Fatalf("clear recovery error = %q", m.recoveryError)
	}
	m.mu.Unlock()
	// fake store with values
	fs := &extraFailStore{readData: map[string]string{recoveryInboxKey: "inbox-data", recoveryBaselineKey + "doc": "baseline-data"}}
	m.store = fs
	if inbox, err := m.Inbox(); err != nil || inbox != "inbox-data" {
		t.Fatalf("inbox value = %q err=%v", inbox, err)
	}
	if base, err := m.DocumentBaseline("doc"); err != nil || base != "baseline-data" {
		t.Fatalf("baseline value = %q err=%v", base, err)
	}
	// inbox missing key returns []
	m.store = &extraFailStore{}
	if inbox, err := m.Inbox(); err != nil || inbox != "[]" {
		t.Fatalf("missing inbox = %q err=%v", inbox, err)
	}
	// document baseline missing key returns empty
	if base, err := m.DocumentBaseline("missing"); err != nil || base != "" {
		t.Fatalf("missing baseline = %q err=%v", base, err)
	}
	// too large inbox
	m.mode = ModeHost
	big := strings.Repeat("x", maxRecoveryAuxiliary+1)
	if err := m.SaveInbox(big); err == nil {
		t.Fatal("oversized inbox accepted")
	}
}

func TestExtraBoltRecoveryStoreAndDocCheckpoints(t *testing.T) {
	openRecoveryStorage(t)
	store := boltRecoveryStore{}
	if _, found, err := store.read("missing"); err != nil || found {
		t.Fatalf("missing read found=%v err=%v", found, err)
	}
	if err := store.write("k", "v"); err != nil {
		t.Fatal(err)
	}
	if v, found, err := store.read("k"); err != nil || !found || v != "v" {
		t.Fatalf("read k = %q %v %v", v, found, err)
	}
	if err := store.saveJSON("j", map[string]string{"a": "b"}); err != nil {
		t.Fatal(err)
	}
	var target map[string]string
	if found, err := store.loadJSON("j", &target); err != nil || !found || target["a"] != "b" {
		t.Fatalf("loadJSON = %v err=%v", found, err)
	}
	if err := store.saveJSON("bad", func() {}); err == nil {
		t.Fatal("saveJSON func should error")
	}
	// invalid encrypted JSON payload -> loadJSON decode error and read error for corrupted ciphertext
	sealed, _, err := vault.Seal("not json")
	if err != nil {
		t.Fatal(err)
	}
	if err := storage.Put("collab", "badjson", []byte(sealed)); err != nil {
		t.Fatal(err)
	}
	if found, err := store.loadJSON("badjson", &target); !found || err == nil {
		t.Fatalf("bad json load = found:%v err:%v", found, err)
	}
	if err := storage.Put("collab", "corrupt", []byte("vault:legacy-invalid")); err != nil {
		t.Fatal(err)
	}
	if _, _, err := store.read("corrupt"); err == nil {
		t.Fatal("corrupt sealed value should error")
	}
	// loadJSON surfaces read error
	if found, err := store.loadJSON("corrupt", &target); err == nil {
		t.Fatalf("loadJSON corrupt = found:%v err:%v", found, err)
	}
	// clear removes all collab keys
	if err := store.clear(); err != nil {
		t.Fatal(err)
	}

	extraBoltRecoveryStoreAndDocCheckpointsPart2(t)
}

// extraBoltRecoveryStoreAndDocCheckpointsPart2 continues TestExtraBoltRecoveryStoreAndDocCheckpoints with the same fixtures.
func extraBoltRecoveryStoreAndDocCheckpointsPart2(t *testing.T) {
	t.Helper()
	keys, err := storage.List("collab", "")
	if err != nil || len(keys) != 0 {
		t.Fatalf("after clear keys=%v err=%v", keys, err)
	}

	// persistent manager inbox/baseline flows
	pm := NewPersistentManager(nil)
	pm.mode = ModeHost
	if err := pm.SaveInbox("pending"); err != nil {
		t.Fatal(err)
	}
	if data, err := pm.Inbox(); err != nil || data != "pending" {
		t.Fatalf("inbox = %q err=%v", data, err)
	}
	pm.mode = ModeGuest
	b64 := base64.StdEncoding.EncodeToString([]byte("state"))
	if err := pm.SaveDocumentBaseline("doc:1", b64); err != nil {
		t.Fatal(err)
	}
	if data, err := pm.DocumentBaseline("doc:1"); err != nil || data != b64 {
		t.Fatalf("baseline = %q err=%v", data, err)
	}
	if err := pm.DeleteDocumentBaseline("doc:1"); err != nil {
		t.Fatal(err)
	}
	if data, err := pm.DocumentBaseline("doc:1"); err != nil || data != "" {
		t.Fatalf("deleted baseline = %q err=%v", data, err)
	}

	// document checkpoints scheduling/flush
	m := NewPersistentManager(nil)
	m.mode = ModeHost
	m.sessionID = "s"
	m.documents = map[string]*documentRoom{"d1": {updates: []string{"AQ=="}, bytes: 1}}
	m.scheduleDocumentCheckpoint("d1")
	m.mu.Lock()
	if !m.pendingDocs["d1"] || m.docFlush == nil {
		t.Fatalf("pending/flush not armed: %+v", m.pendingDocs)
	}
	m.mu.Unlock()
	m.stopDocumentCheckpoints()
	var stored storedDocument
	if found, err := m.store.loadJSON(recoveryDocumentKey+"d1", &stored); err != nil || !found || stored.ID != "d1" {
		t.Fatalf("checkpoint stored = %+v found=%v err=%v", stored, found, err)
	}
	// checkpointDocumentNow removes pending
	m.scheduleDocumentCheckpoint("d1")
	m.checkpointDocumentNow("d1")
	m.mu.Lock()
	if m.pendingDocs["d1"] {
		t.Fatal("checkpointDocumentNow did not clear pending")
	}
	m.mu.Unlock()
	// checkpointDocument for unknown doc calls storage delete (no error expected)
	m.checkpointDocument("missing-doc")
	// checkpointSession persists snapshot when mode host
	m.checkpointSession()
	var snap recoverySession
	if found, err := m.store.loadJSON(recoverySessionKey, &snap); err != nil || !found || snap.SessionID != "s" {
		t.Fatalf("session snapshot = %+v found=%v err=%v", snap, found, err)
	}
	// checkpointReplay persists replay
	m.replay = []Event{{Type: EventShare, Seq: 1}}
	m.checkpointReplay()
	var replay []Event
	if found, err := m.store.loadJSON(recoveryReplayKey, &replay); err != nil || !found || len(replay) != 1 {
		t.Fatalf("replay snapshot = %+v found=%v err=%v", replay, found, err)
	}
	// clearRecovery clears storage
	m.clearRecovery()
	keys, _ = storage.List("collab", "")
	if len(keys) != 0 {
		t.Fatalf("clearRecovery left keys: %v", keys)
	}
	// snapshotLocked includes project root, replay latest, resumes
	pm2 := NewPersistentManager(nil)
	pm2.mode = ModeHost
	pm2.project = &sharedProject{root: "/tmp/proj", info: ProjectInfo{ID: "p"}}
	pm2.projectInfo = &pm2.project.info
	pm2.replay = []Event{{Type: EventShare, Seq: 5}, {Type: EventShare, Seq: 9}}
	pm2.resumes = map[string]resumeTicket{"tk": {participant: Participant{ID: "x"}, expires: time.Now()}}
	pm2.mu.Lock()
	snap = pm2.snapshotLocked()
	pm2.mu.Unlock()
	if snap.ProjectRoot != "/tmp/proj" || snap.ReplayLatest != 9 || len(snap.Resumes) != 1 || snap.Project == nil {
		t.Fatalf("snapshotLocked = %+v", snap)
	}
}

func TestExtraDocumentUpdatesAndRelayBranches(t *testing.T) {
	host := extraHostManager(nil)
	host.documents = map[string]*documentRoom{"d": {updates: []string{"AQ=="}, bytes: 1}}
	if _, err := host.DocumentUpdates(""); err == nil {
		t.Fatal("invalid id accepted")
	}
	if msg, err := host.DocumentUpdates("d"); err != nil || len(msg.Updates) != 1 || msg.Action != "sync" {
		t.Fatalf("updates = %+v err=%v", msg, err)
	}
	if _, err := host.DocumentUpdates("missing"); err == nil {
		t.Fatal("missing doc updates accepted")
	}
	guest := NewManager(nil)
	guest.mode = ModeGuest
	if _, err := guest.DocumentUpdates("d"); err == nil {
		t.Fatal("guest got updates")
	}
	// OpenDocument mode non-host / id invalid / too many docs
	if err := guest.OpenDocument("d", "AQ=="); err == nil {
		t.Fatal("guest opened doc")
	}
	if err := host.OpenDocument("bad\nid", "AQ=="); err == nil {
		t.Fatal("invalid doc id accepted")
	}
	many := extraHostManager(nil)
	many.documents = map[string]*documentRoom{}
	for i := range maxSharedDocuments {
		many.documents[strings.Repeat("x", i+1)] = &documentRoom{}
	}
	if err := many.OpenDocument("new", "AQ=="); err == nil {
		t.Fatal("too many docs accepted")
	}
	// relayDocument branches
	if msg := host.relayDocument("host", jsonv1Raw(`not json`)); msg == "" {
		t.Fatal("invalid payload accepted")
	}
	if msg := host.relayDocument("host", jsonv1Raw(`{"id":"d","action":"bogus"}`)); msg == "" {
		t.Fatal("unknown action accepted")
	}
	if msg := host.relayDocument("host", jsonv1Raw(`{"id":"d","action":"sync","data":"AQ=="}`)); msg == "" {
		t.Fatal("sync with data accepted")
	}
	if msg := host.relayDocument("host", jsonv1Raw(`{"id":"d","action":"sync","updates":["AQ=="]}`)); msg == "" {
		t.Fatal("sync with updates accepted")
	}
	if msg := host.relayDocument("host", jsonv1Raw(`{"id":"d","action":"sync"}`)); msg != "" {
		t.Fatalf("host sync relay failed: %q", msg)
	}
	select {
	case e := <-recorderFrom(host).send:
		t.Fatalf("unexpected event on host peer? %+v", e)
	default:
	}
	// peer unknown
	if msg := host.relayDocument("ghost", jsonv1Raw(`{"id":"d","action":"sync"}`)); msg == "" {
		t.Fatal("unknown participant accepted")
	}
	// closed session
	host.mode = ModeIdle
	if msg := host.relayDocument("host", jsonv1Raw(`{"id":"d","action":"sync"}`)); msg == "" {
		t.Fatal("idle relay accepted")
	}
	// guest Document with nil host, viewer update, idle
	g := NewManager(nil)
	g.mode = ModeIdle
	if err := g.Document(DocumentMessage{ID: "d", Action: "sync"}); err == nil {
		t.Fatal("idle document accepted")
	}
	g.mode = ModeGuest
	g.host = nil
	if err := g.Document(DocumentMessage{ID: "d", Action: "sync"}); err == nil {
		t.Fatal("guest without host accepted")
	}
	g.self.Role = RoleViewer
	if err := g.Document(DocumentMessage{ID: "d", Action: "update", Data: "AQ=="}); err == nil {
		t.Fatal("viewer update accepted")
	}
	// guest update accepted enqueues event to host peer
	gp := extraPeer(RoleController, time.Now())
	g.host = gp
	if err := g.Document(DocumentMessage{ID: "d", Action: "awareness", Data: "AQ=="}); err != nil {
		t.Fatal(err)
	}
	select {
	case e := <-gp.send:
		if e.Type != EventDocument {
			t.Fatalf("guest doc event = %+v", e)
		}
	default:
		t.Fatal("guest doc not enqueued")
	}
	// relay close by non-host rejected, awareness and close by host
	rec2 := &recorder{}
	editor := extraPeer(RoleEditor, time.Now())
	host2 := extraHostManager(rec2)
	host2.documents = map[string]*documentRoom{"d": {updates: []string{"AQ=="}, bytes: 1}}
	host2.peers["editor"] = editor
	if msg := host2.relayDocument("editor", jsonv1Raw(`{"id":"d","action":"close"}`)); msg == "" {
		t.Fatal("guest close accepted")
	}
	if msg := host2.relayDocument("editor", jsonv1Raw(`{"id":"d","action":"awareness","data":"AQ=="}`)); msg != "" {
		t.Fatalf("awareness relay failed: %q", msg)
	}
	rec2.mu.Lock()
	emitted := len(rec2.events)
	rec2.mu.Unlock()
	if emitted == 0 {
		t.Fatal("non-host relay didn't emit event")
	}
	if msg := host2.relayDocument("host", jsonv1Raw(`{"id":"d","action":"close"}`)); msg != "" {
		t.Fatalf("host close failed: %q", msg)
	}
	if _, exists := host2.documents["d"]; exists {
		t.Fatal("closed doc still present")
	}
	// peer with nil conn should not panic when relayDocument ignores host? handled
	_ = guest
}

func jsonv1Raw(s string) jsonv1.RawMessage { return jsonv1.RawMessage(s) }
func recorderFrom(m *Manager) *peer {
	for _, p := range m.peers {
		return p
	}
	return &peer{send: make(chan Event, 1)}
}

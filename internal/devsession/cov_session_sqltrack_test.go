package devsession

import (
	"strings"
	"testing"
	"time"
)

func TestCovSessionCleanSQLTrimsAndCapsInput(t *testing.T) {
	if got := cleanSQL("\x00\n  SELECT 1  "); got != "SELECT 1" {
		t.Fatalf("cleanSQL trimmed value = %q", got)
	}
	if got := cleanSQL(" \n\t"); got != "" {
		t.Fatalf("cleanSQL blank value = %q", got)
	}
	if got := cleanSQL(strings.Repeat("x", 4001)); len(got) != 4000 {
		t.Fatalf("cleanSQL long value length = %d", len(got))
	}
}

func TestCovSessionCommandRowsHandlesTagsAndMalformedValues(t *testing.T) {
	tests := []struct {
		tag  string
		want int64
	}{
		{tag: "SELECT 3", want: 3},
		{tag: "INSERT 0 1", want: 1},
		{tag: "UPDATE 2", want: 2},
		{tag: "DELETE 4", want: 4},
		{tag: "MOVE 5", want: 5},
		{tag: "FETCH 6", want: 6},
		{tag: "COPY 7", want: 7},
		{tag: "MERGE 8", want: 8},
		{tag: "BEGIN", want: -1},
		{tag: "SELECT nope", want: -1},
		{tag: "SHOW 1", want: -1},
		{tag: "", want: -1},
	}
	for _, test := range tests {
		if got := commandRows(test.tag); got != test.want {
			t.Errorf("commandRows(%q) = %d, want %d", test.tag, got, test.want)
		}
	}
}

func TestCovSessionPostgresParserIgnoresMalformedMessages(t *testing.T) {
	tracker, _, recorded := newTestTracker()
	tracker.pgClientMessage('P', []byte("missing-terminator"))
	tracker.pgClientMessage('B', []byte("missing-terminator"))
	tracker.pgClientMessage('E', []byte("unknown\x00"))
	tracker.pgServerMessage('C', []byte("SELECT 1\x00"))
	tracker.pgServerMessage('Z', nil)
	if len(*recorded) != 0 {
		t.Fatalf("malformed messages recorded statements: %+v", *recorded)
	}
	if _, ok := tracker.front(); ok {
		t.Fatal("malformed execute left a pending statement")
	}
}

func TestCovSessionPostgresErrorFieldsTolerateTruncation(t *testing.T) {
	message, code := pgError([]byte("SERROR\x00C23505\x00Mduplicate key\x00Xignored\x00\x00"))
	if message != "duplicate key" || code != "23505" {
		t.Fatalf("pgError = %q, %q", message, code)
	}
	if message, code := pgError([]byte("Munterminated")); message != "" || code != "" {
		t.Fatalf("truncated pgError = %q, %q", message, code)
	}
	if message, code := pgError([]byte("Mmessage\x00C")); message != "message" || code != "" {
		t.Fatalf("partial pgError = %q, %q", message, code)
	}
}

func TestCovSessionTransactionStateGuardsRepeatedTransitions(t *testing.T) {
	tracker, clock, recorded := newTestTracker()
	tracker.transactionState('I')
	tracker.transactionState('T')
	clock.advance(time.Second)
	tracker.transactionState('T')
	tracker.transactionState('E')
	clock.advance(time.Second)
	tracker.transactionState('I')
	tracker.transactionState('I')
	if len(*recorded) != 1 {
		t.Fatalf("transactions recorded = %+v", *recorded)
	}
	transaction := (*recorded)[0]
	if transaction.Kind != "transaction" || transaction.Duration != 2*time.Second || transaction.Error == "" || !transaction.Completed {
		t.Fatalf("transaction transition result = %+v", transaction)
	}
}

func TestCovSessionTrackerFlushSkipsNonStatementsAndCapsPending(t *testing.T) {
	tracker, _, recorded := newTestTracker()
	tracker.pop(1, "", "")
	if _, ok := tracker.front(); ok {
		t.Fatal("empty tracker has a front statement")
	}
	tracker.push(pendingStatement{skip: true})
	tracker.push(pendingStatement{prepare: true})
	tracker.push(pendingStatement{})
	tracker.flush()
	if len(*recorded) != 0 {
		t.Fatalf("non-statements were recorded: %+v", *recorded)
	}
	for i := 0; i < 1025; i++ {
		tracker.push(pendingStatement{sql: "SELECT 1"})
	}
	if got := len(tracker.pending); got != 1024 {
		t.Fatalf("pending statement cap = %d, want 1024", got)
	}
	tracker.record = nil
	tracker.flush()
}

func TestCovSessionMySQLLengthEncodedAdditionalVectors(t *testing.T) {
	tests := []struct {
		in    []byte
		value uint64
		size  int
	}{
		{in: []byte{0xfd, 1, 2}, value: 0, size: 0},
		{in: []byte{0xff}, value: 0, size: 0},
		{in: []byte{0}, value: 0, size: 1},
		{in: []byte{0xfc, 0, 1}, value: 256, size: 3},
		{in: []byte{0xfd, 1, 2, 3, 4}, value: 0x030201, size: 4},
	}
	for _, test := range tests {
		if value, size := lengthEncoded(test.in); value != test.value || size != test.size {
			t.Errorf("lengthEncoded(%v) = %d, %d; want %d, %d", test.in, value, size, test.value, test.size)
		}
	}
}

func TestCovSessionMySQLErrorVariants(t *testing.T) {
	if message, code := mysqlError([]byte{0xff, 1}); message != "error" || code != "" {
		t.Fatalf("short mysqlError = %q, %q", message, code)
	}
	if message, code := mysqlError([]byte{0xff, 0x7a, 0x04, 'p', 'l', 'a', 'i', 'n'}); message != "plain" || code != "1146" {
		t.Fatalf("plain mysqlError = %q, %q", message, code)
	}
	if message, code := mysqlError([]byte{0xff, 0x7a, 0x04, '#', '4', '2', 'S', '0', '2'}); message != "" || code != "1146" {
		t.Fatalf("short SQLSTATE mysqlError = %q, %q", message, code)
	}
}

func TestCovSessionMySQLResponseRejectsInvalidResultSets(t *testing.T) {
	tracker, _, recorded := newTestTracker()
	responses := &mysqlResponses{tracker: tracker}
	responses.packet(nil)
	responses.definitions(0)
	if len(responses.phases) != 0 {
		t.Fatalf("empty definitions created phases: %+v", responses.phases)
	}
	tracker.mysqlCommand(append([]byte{mysqlComQuery}, "SELECT 1"...))
	responses.packet([]byte{0xfc, 0x01})
	responses.packet([]byte{0xfc, 0x01, 0x10})
	if len(responses.phases) != 0 {
		t.Fatalf("invalid result set created phases: %+v", responses.phases)
	}
	tracker.flush()
	if len(*recorded) != 1 || (*recorded)[0].Completed {
		t.Fatalf("invalid result set flush = %+v", *recorded)
	}
}

func TestCovSessionMySQLLocalInfileContinuesToOK(t *testing.T) {
	tracker, _, recorded := newTestTracker()
	responses := &mysqlResponses{tracker: tracker}
	tracker.mysqlCommand(append([]byte{mysqlComQuery}, "SELECT * FROM files"...))
	responses.packet([]byte{0xfb})
	responses.packet([]byte{0x00, 2, 0})
	if len(*recorded) != 1 || (*recorded)[0].Rows != 2 || !(*recorded)[0].Completed {
		t.Fatalf("LOCAL INFILE result = %+v", *recorded)
	}
}

func TestCovSessionMySQLRowErrorCompletesStatement(t *testing.T) {
	tracker, _, recorded := newTestTracker()
	responses := &mysqlResponses{tracker: tracker}
	eof := []byte{0xfe, 0, 0, 2, 0}
	tracker.mysqlCommand(append([]byte{mysqlComQuery}, "SELECT * FROM users"...))
	responses.packet([]byte{1})
	responses.packet([]byte("column"))
	responses.packet(eof)
	responses.packet(append([]byte{0xff, 0x7a, 0x04, '#', '4', '2', 'S', '0', '2'}, "row failed"...))
	if len(*recorded) != 1 || (*recorded)[0].Error != "row failed" || (*recorded)[0].Code != "1146" || (*recorded)[0].Rows != -1 {
		t.Fatalf("row error result = %+v", *recorded)
	}
}

func TestCovSessionMySQLUnknownPrepareAndNoResponseCommands(t *testing.T) {
	tracker, _, recorded := newTestTracker()
	responses := &mysqlResponses{tracker: tracker}
	tracker.mysqlCommand([]byte{mysqlComStmtExecute, 1, 2})
	tracker.mysqlCommand([]byte{mysqlComStmtExecute, 1, 2, 3, 4})
	responses.packet([]byte{0x00, 0})
	tracker.mysqlCommand([]byte{mysqlComStmtClose})
	tracker.mysqlCommand([]byte{mysqlComStmtSendLong})
	tracker.mysqlCommand([]byte{mysqlComQuit})
	tracker.flush()
	if len(*recorded) != 0 {
		t.Fatalf("unknown or no-response commands recorded statements: %+v", *recorded)
	}
}

func TestCovSessionMySQLCapabilitiesRequireBothPeers(t *testing.T) {
	serverOnly, _, _ := newTestTracker()
	serverOnly.mysqlCapabilities(mysqlDeprecateEOF, 0)
	if serverOnly.deprecateEOF() {
		t.Fatal("server capability alone enabled deprecated EOF")
	}
	clientOnly, _, _ := newTestTracker()
	clientOnly.mysqlCapabilities(0, mysqlDeprecateEOF)
	if clientOnly.deprecateEOF() {
		t.Fatal("client capability alone enabled deprecated EOF")
	}
	both, _, _ := newTestTracker()
	both.mysqlCapabilities(mysqlDeprecateEOF, mysqlDeprecateEOF)
	if !both.deprecateEOF() {
		t.Fatal("both capabilities did not enable deprecated EOF")
	}
}

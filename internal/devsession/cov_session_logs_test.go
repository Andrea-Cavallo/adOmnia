package devsession

import (
	"fmt"
	"strings"
	"testing"
	"time"
)

func TestCovSessionNormalizeLevelVariants(t *testing.T) {
	tests := []struct {
		level string
		want  string
	}{
		{level: "panic", want: "error"},
		{level: "FATAL", want: "error"},
		{level: "err", want: "error"},
		{level: "dpanic", want: "error"},
		{level: "warning", want: "warn"},
		{level: "WaRn", want: "warn"},
		{level: "notice", want: "info"},
		{level: "INFO", want: "info"},
		{level: "trace", want: "debug"},
		{level: "DEBUG", want: "debug"},
		{level: "VERBOSE", want: "verbose"},
	}
	for _, test := range tests {
		if got := normalizeLevel(test.level); got != test.want {
			t.Errorf("normalizeLevel(%q) = %q, want %q", test.level, got, test.want)
		}
	}
}

func TestCovSessionLogLevelReadsStructuredAndPlainLines(t *testing.T) {
	tests := []struct {
		line string
		want string
	}{
		{line: `{"level":"INFO"}`, want: "info"},
		{line: `{"lvl":"warning"}`, want: "warn"},
		{line: `{"severity":"notice"}`, want: "info"},
		{line: `{"level":"dpanic"}`, want: "error"},
		{line: `{"level":42}`, want: ""},
		{line: `{"level":`, want: ""},
		{line: "panic: boom", want: "error"},
		{line: "goroutine 1 [running]:", want: "error"},
		{line: "2026/11/02 WARN slow request", want: "warn"},
		{line: "plain line", want: ""},
	}
	for _, test := range tests {
		if got := logLevel(test.line); got != test.want {
			t.Errorf("logLevel(%q) = %q, want %q", test.line, got, test.want)
		}
	}
}

func TestCovSessionSQLFromLogReadsStructuredFields(t *testing.T) {
	tests := []struct {
		line string
		want string
	}{
		{line: `{"sql":"SELECT * FROM users"}`, want: "SELECT * FROM users"},
		{line: `{"query":"INSERT INTO users VALUES (1)"}`, want: "INSERT INTO users VALUES (1)"},
		{line: `{"statement":"UPDATE users SET active = true"}`, want: "UPDATE users SET active = true"},
		{line: `{"stmt":"DELETE FROM users WHERE id = 1"}`, want: "DELETE FROM users WHERE id = 1"},
		{line: `{"sql":"","query":"SELECT * FROM users"}`, want: "SELECT * FROM users"},
		{line: `{"sql":42}`, want: ""},
		{line: `{"sql":`, want: ""},
		{line: "SELECT * FROM users WHERE id = 1", want: "SELECT * FROM users WHERE id = 1"},
		{line: "no query here", want: ""},
	}
	for _, test := range tests {
		if got := sqlFromLog(test.line); got != test.want {
			t.Errorf("sqlFromLog(%q) = %q, want %q", test.line, got, test.want)
		}
	}
	long := "SELECT * FROM users WHERE note = '" + strings.Repeat("x", 2100) + "'"
	if got := sqlFromLog(long); len(got) != 2000 || !strings.HasPrefix(got, "SELECT * FROM users") {
		t.Fatalf("long SQL was not truncated safely: len=%d", len(got))
	}
}

func TestCovSessionOutputGuardsBlankAndLongLines(t *testing.T) {
	manager, _ := covSessionManager(Hooks{})
	id := covSessionStartRun(t, manager, "r", 8080)
	manager.Output("run", "missing", "stdout", "ignored\n")
	manager.Output("run", "r", "stdout", "")
	manager.Output("run", "r", "stdout", "\n \r\n")
	if got := manager.Logs(id, "", 0); len(got) != 0 {
		t.Fatalf("blank or unknown output produced logs: %+v", got)
	}

	manager.Output("run", "r", "stdout", strings.Repeat("x", maxLogLineBytes+20))
	logs := manager.Logs(id, "", 0)
	if len(logs) != 1 || len(logs[0].Text) != maxLogLineBytes {
		t.Fatalf("long line was not capped: %+v", logs)
	}
	manager.RunFinished("r", "")
	manager.Output("run", "r", "stdout", "after end\n")
	if got := manager.Logs(id, "", 0); len(got) != 1 {
		t.Fatalf("ended session accepted output: %+v", got)
	}
}

func TestCovSessionLogRetentionKeepsNewestLines(t *testing.T) {
	manager, _ := covSessionManager(Hooks{})
	id := covSessionStartRun(t, manager, "r", 8080)
	lines := make([]string, maxLogLines+5)
	for i := range lines {
		lines[i] = fmt.Sprintf("line-%d", i)
	}
	manager.Output("run", "r", "stdout", strings.Join(lines, "\n")+"\n")
	logs := manager.Logs(id, "", 0)
	if len(logs) != maxLogLines || logs[0].Text != "line-5" || logs[len(logs)-1].Text != fmt.Sprintf("line-%d", maxLogLines+4) {
		t.Fatalf("retained logs have wrong bounds: len=%d first=%+v last=%+v", len(logs), logs[0], logs[len(logs)-1])
	}
}

func TestCovSessionQueryAndMessageRetentionKeepsNewestItems(t *testing.T) {
	manager, _ := covSessionManager(Hooks{})
	id := covSessionStartRun(t, manager, "r", 8080)
	lines := make([]string, maxQueries+3)
	for i := range lines {
		lines[i] = fmt.Sprintf("SELECT * FROM users WHERE id = %d", i)
	}
	manager.Output("run", "r", "stdout", strings.Join(lines, "\n")+"\n")
	queries := manager.Queries("")
	if len(queries) != maxQueries || queries[0].SQL != "SELECT * FROM users WHERE id = 3" {
		t.Fatalf("retained queries have wrong bounds: len=%d first=%+v", len(queries), queries[0])
	}

	for i := 0; i < maxMessages+3; i++ {
		manager.RecordMessage(Message{SessionID: id, Broker: "kafka", Topic: "events", Offset: int64(i)})
	}
	messages := manager.Messages("")
	if len(messages) != maxMessages || messages[0].Offset != 3 || messages[len(messages)-1].Offset != maxMessages+2 {
		t.Fatalf("retained messages have wrong bounds: len=%d first=%+v last=%+v", len(messages), messages[0], messages[len(messages)-1])
	}
}

func TestCovSessionLogsFilterSortsAndLimits(t *testing.T) {
	manager, _ := covSessionManager(Hooks{})
	id := covSessionStartRun(t, manager, "r", 8080)
	run, err := manager.Begin(BeginRequest{SessionID: id, Method: "GET", URL: "http://localhost:8080/"})
	if err != nil {
		t.Fatal(err)
	}
	manager.Output("run", "r", "stdout", "first "+run.CorrelationID+"\nsecond "+run.CorrelationID+"\nthird "+run.CorrelationID+"\n")
	logs := manager.Logs(id, run.ID, 2)
	if len(logs) != 2 || !strings.HasPrefix(logs[0].Text, "second ") || !strings.HasPrefix(logs[1].Text, "third ") || logs[0].Seq >= logs[1].Seq {
		t.Fatalf("filtered logs = %+v", logs)
	}
	if got := manager.Logs(id, "unknown", 0); len(got) != 0 {
		t.Fatalf("unknown run filter returned %+v", got)
	}
	if got := manager.Logs(id, "", 1); len(got) != 1 || !strings.HasPrefix(got[0].Text, "third ") {
		t.Fatalf("limited session logs = %+v", got)
	}
}

func TestCovSessionRecordStatementDefaultsIncompleteTelemetry(t *testing.T) {
	current := time.Date(2026, 11, 2, 12, 0, 0, 0, time.UTC)
	manager, _ := covSessionManager(Hooks{})
	manager.now = func() time.Time { return current }
	id := covSessionStartRun(t, manager, "r", 8080)
	manager.RecordStatement(id, "postgres://db", Statement{SQL: "SELECT 1", Kind: "statement", Rows: -1})
	queries := manager.Queries("")
	if len(queries) != 1 {
		t.Fatalf("queries = %+v", queries)
	}
	query := queries[0]
	if !query.At.Equal(current) || !query.Incomplete || query.DurationMs != nil || query.Rows != nil || query.Source != "proxy" {
		t.Fatalf("incomplete statement defaults = %+v", query)
	}
}

func TestCovSessionRecordMessageDefaultsTimeAndLowercaseHeader(t *testing.T) {
	current := time.Date(2026, 11, 2, 12, 0, 0, 0, time.UTC)
	manager, _ := covSessionManager(Hooks{})
	manager.now = func() time.Time { return current }
	id := covSessionStartRun(t, manager, "r", 8080)
	run, err := manager.Begin(BeginRequest{SessionID: id, Method: "GET", URL: "http://localhost:8080/"})
	if err != nil {
		t.Fatal(err)
	}
	manager.RecordMessage(Message{SessionID: id, Broker: "kafka", Topic: "events", Headers: map[string]string{
		strings.ToLower(CorrelationHeader): run.CorrelationID,
	}})
	messages := manager.Messages(run.ID)
	if len(messages) != 1 || !messages[0].At.Equal(current) || messages[0].ID == "" || messages[0].Match != MatchID {
		t.Fatalf("message defaults = %+v", messages)
	}
}

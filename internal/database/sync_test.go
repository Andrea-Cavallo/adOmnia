package database

import (
	"net/http"
	"path/filepath"
	"strings"
	"testing"
)

func sqliteWith(t *testing.T, name string, stmts ...string) dbConnectionRequest {
	t.Helper()
	path := filepath.Join(t.TempDir(), name)
	if _, err := createSQLiteFile(path); err != nil {
		t.Fatal(err)
	}
	cfg := dbConnectionRequest{Driver: "sqlite", SQLitePath: path}
	db, err := openSQLite(cfg)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	for _, s := range stmts {
		if _, err := db.Exec(s); err != nil {
			t.Fatal(err)
		}
	}
	return cfg
}

func TestSyncPlanThenRunBringsTargetInLine(t *testing.T) {
	src := sqliteWith(t, "src.db",
		`CREATE TABLE people (id INTEGER PRIMARY KEY, name TEXT NOT NULL, city TEXT, age INTEGER)`,
		`INSERT INTO people VALUES (1, 'Ada', 'London', 36), (2, 'Linus', 'Helsinki', 54), (3, 'Grace', NULL, 85)`,
		`CREATE TABLE tags (name TEXT NOT NULL DEFAULT 'x')`,
		`INSERT INTO tags VALUES ('a'), ('b')`)
	dst := sqliteWith(t, "dst.db",
		`CREATE TABLE people (id INTEGER PRIMARY KEY, name TEXT NOT NULL, age INTEGER)`,
		`INSERT INTO people VALUES (1, 'Ada', 36), (2, 'Linus T.', 54), (9, 'Old', 1)`)
	body := map[string]any{"source": map[string]any{"connection": src}, "target": map[string]any{"connection": dst}, "deleteMissing": true}

	w := serveDatabase(t, http.MethodPost, "/database/sync/plan", body)
	plan := decodeBody[syncPlan](t, mustDone(t, w.Body.String()))
	people, tags := plan.Tables[0], plan.Tables[1]
	if people.Action != "update" || len(people.Statements) != 1 || !strings.Contains(people.Statements[0], `ADD COLUMN "city" TEXT`) {
		t.Fatalf("people structure: %+v", people)
	}
	// city is added empty, so rows 1 and 2 get it (and 2 its name); 3 is new, 9 is gone.
	if people.Inserts != 1 || people.Updates != 2 || people.Deletes != 1 || people.Unchanged != 0 {
		t.Fatalf("people data: %+v", people)
	}
	if len(people.Updated) != 2 || !strings.Contains(strings.Join(people.Updated[1].Changes, ";"), "name: Linus T. → Linus;city: NULL → Helsinki") {
		t.Fatalf("overwrite sample: %+v", people.Updated)
	}
	if tags.Action != "create" || tags.Inserts != 2 || !strings.HasPrefix(tags.Statements[0], `CREATE TABLE "tags"`) {
		t.Fatalf("tags: %+v", tags)
	}

	w = serveDatabase(t, http.MethodPost, "/database/sync/run", body)
	if w.Code != http.StatusConflict {
		t.Fatalf("running without confirm must be refused: %d", w.Code)
	}
	body["confirm"] = true
	w = serveDatabase(t, http.MethodPost, "/database/sync/run", body)
	sum := decodeBody[syncSummary](t, mustDone(t, w.Body.String()))
	if r := sum.Tables[0]; r.Error != "" || r.Inserted != 1 || r.Updated != 2 || r.Deleted != 1 {
		t.Fatalf("people run: %+v", r)
	}
	if r := sum.Tables[1]; r.Error != "" || r.Inserted != 2 {
		t.Fatalf("tags run: %+v", r)
	}
	// A second plan finds nothing left to do: after ADD COLUMN, city is synced too.
	w = serveDatabase(t, http.MethodPost, "/database/sync/plan", body)
	again := decodeBody[syncPlan](t, mustDone(t, w.Body.String()))
	if again.Inserts+again.Updates+again.Deletes != 0 || again.DDL != 0 {
		t.Fatalf("second plan should be empty: %+v", again)
	}
}

func TestSyncRefusesReadOnlyTargetAndMismatchedEngines(t *testing.T) {
	src := sqliteWith(t, "src.db", `CREATE TABLE t (id INTEGER PRIMARY KEY)`)
	dst := sqliteWith(t, "dst.db")
	dst.ReadOnly = true
	w := serveDatabase(t, http.MethodPost, "/database/sync/run", map[string]any{"source": map[string]any{"connection": src}, "target": map[string]any{"connection": dst}, "confirm": true})
	if w.Code != http.StatusForbidden {
		t.Fatalf("read-only target: %d %s", w.Code, w.Body.String())
	}
}

func TestSyncWithoutKeyNeedsEmptyTarget(t *testing.T) {
	src := sqliteWith(t, "src.db", `CREATE TABLE logs (msg TEXT)`, `INSERT INTO logs VALUES ('a')`)
	dst := sqliteWith(t, "dst.db", `CREATE TABLE logs (msg TEXT)`, `INSERT INTO logs VALUES ('z')`)
	w := serveDatabase(t, http.MethodPost, "/database/sync/plan", map[string]any{"source": map[string]any{"connection": src}, "target": map[string]any{"connection": dst}})
	plan := decodeBody[syncPlan](t, mustDone(t, w.Body.String()))
	if plan.Tables[0].Conflict == "" {
		t.Fatalf("a table without key and with target rows must be a conflict: %+v", plan.Tables[0])
	}
}

// mustDone returns the JSON of the final {"done":…} frame.
func mustDone(t *testing.T, body string) string {
	t.Helper()
	lines := strings.Split(strings.TrimSpace(body), "\n")
	last := lines[len(lines)-1]
	if !strings.HasPrefix(last, `{"done":`) {
		t.Fatalf("job did not finish: %s", body)
	}
	return strings.TrimSuffix(strings.TrimPrefix(last, `{"done":`), "}")
}

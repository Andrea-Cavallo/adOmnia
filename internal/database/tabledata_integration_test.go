package database

import (
	"fmt"
	"net/http"
	"os"
	"strings"
	"testing"
)

// Opt-in, against disposable servers:
//
//	ADOMNIA_TEST_POSTGRES_EDIT_DSN=postgres://tms:tms@127.0.0.1:5432/tms?sslmode=disable
//	ADOMNIA_TEST_ORACLE_DSN=oracle://app:app@127.0.0.1:1521/FREEPDB1
//
// Each run creates and drops its own table.
func TestTableEditingOnRealServers(t *testing.T) {
	servers := map[string]string{"postgres": os.Getenv("ADOMNIA_TEST_POSTGRES_EDIT_DSN"), "oracle": os.Getenv("ADOMNIA_TEST_ORACLE_DSN")}
	for driver, dsn := range servers {
		t.Run(driver, func(t *testing.T) {
			if dsn == "" {
				t.Skip("server not configured")
			}
			cfg := dbConnectionRequest{Driver: driver, DSN: dsn}
			db, _, err := openDatabase(cfg)
			if err != nil {
				t.Fatal(err)
			}
			defer db.Close()
			table, create := "adomnia_edit_it", `CREATE TABLE adomnia_edit_it (id INTEGER PRIMARY KEY, name VARCHAR(40) NOT NULL, born DATE, score NUMERIC(8,2), active INTEGER)`
			if driver == "oracle" {
				table = "ADOMNIA_EDIT_IT"
			}
			_, _ = db.Exec("DROP TABLE " + table)
			if _, err := db.Exec(create); err != nil {
				t.Fatal(err)
			}
			defer func() { _, _ = db.Exec("DROP TABLE " + table) }()
			if _, err := db.Exec(`INSERT INTO adomnia_edit_it (id, name, score, active) VALUES (1, 'Ada', 10.5, 1)`); err != nil {
				t.Fatal(err)
			}
			info := decodeBody[tableInfo](t, serveDatabase(t, http.MethodPost, "/database/table-info", map[string]any{"connection": cfg, "table": table}).Body.String())
			if !info.Editable || len(info.PrimaryKey) != 1 {
				t.Fatalf("info: %+v", info)
			}
			col := func(name string) string { return info.Columns[indexOf(info, name)].Name }
			changes := []rowChange{
				{Op: "update", Key: map[string]any{col("id"): 1.0}, Original: map[string]any{col("name"): "Ada"}, Values: map[string]any{col("name"): "Ada L.", col("born"): "1815-12-10T00:00:00Z", col("score"): "99.25"}},
				{Op: "insert", Values: map[string]any{col("id"): "2", col("name"): "Grace", col("active"): "0"}},
			}
			w := serveDatabase(t, http.MethodPost, "/database/apply", map[string]any{"connection": cfg, "table": table, "changes": changes})
			if w.Code != 200 {
				t.Fatalf("apply HTTP %d: %s", w.Code, w.Body.String())
			}
			w = serveDatabase(t, http.MethodPost, "/database/browse", map[string]any{"connection": cfg, "table": table,
				"filters": []columnFilter{{Column: col("name"), Op: "contains", Value: "ada"}}, "sort": []columnSort{{Column: col("id"), Desc: true}}, "limit": 10})
			res := decodeBody[browseResponse](t, w.Body.String())
			if w.Code != 200 || len(res.Rows) != 1 {
				t.Fatalf("browse HTTP %d: %s", w.Code, w.Body.String())
			}
			if got := res.Rows[0][col("score")]; !strings.HasPrefix(fmt.Sprint(got), "99.25") {
				t.Fatalf("score %v (%T)", got, got)
			}
			w = serveDatabase(t, http.MethodPost, "/database/search", map[string]any{"connection": cfg, "tables": []string{table}, "term": "grac"})
			if s := decodeBody[searchResponse](t, w.Body.String()); len(s.Matches) != 1 {
				t.Fatalf("search: %s", w.Body.String())
			}
			w = serveDatabase(t, http.MethodPost, "/database/apply", map[string]any{"connection": cfg, "table": table, "changes": changes[:1]})
			if w.Code != http.StatusConflict {
				t.Fatalf("stale edit: HTTP %d %s", w.Code, w.Body.String())
			}
		})
	}
}

func indexOf(info tableInfo, name string) int {
	for i, c := range info.Columns {
		if strings.EqualFold(c.Name, name) {
			return i
		}
	}
	panic("no column " + name)
}


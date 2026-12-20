package database

import (
	"context"
	"database/sql"
	"database/sql/driver"
	"io"
	"testing"
)

// multiDriver returns two result sets for any query: (a)=1 then (b)=2,3.
type multiDriver struct{}
type multiConn struct{}
type multiRows struct{ set, row int }

var multiSets = [][]int64{{1}, {2, 3}}

func (multiDriver) Open(string) (driver.Conn, error)  { return multiConn{}, nil }
func (multiConn) Prepare(string) (driver.Stmt, error) { return nil, driver.ErrSkip }
func (multiConn) Close() error                        { return nil }
func (multiConn) Begin() (driver.Tx, error)           { return nil, driver.ErrSkip }
func (multiConn) QueryContext(context.Context, string, []driver.NamedValue) (driver.Rows, error) {
	return &multiRows{}, nil
}
func (r *multiRows) Columns() []string { return []string{[]string{"a", "b"}[r.set]} }
func (r *multiRows) Close() error      { return nil }
func (r *multiRows) Next(dest []driver.Value) error {
	if r.row >= len(multiSets[r.set]) {
		return io.EOF
	}
	dest[0] = multiSets[r.set][r.row]
	r.row++
	return nil
}
func (r *multiRows) HasNextResultSet() bool { return r.set+1 < len(multiSets) }
func (r *multiRows) NextResultSet() error {
	if !r.HasNextResultSet() {
		return io.EOF
	}
	r.set, r.row = r.set+1, 0
	return nil
}

func TestRunSessionStatementKeepsEveryResultSet(t *testing.T) {
	sql.Register("multiresult", multiDriver{})
	db, err := sql.Open("multiresult", "")
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	var resp dbQueryResponse
	if err := runSessionStatement(context.Background(), db, "EXEC proc", true, 100, &resp); err != nil {
		t.Fatal(err)
	}
	if len(resp.Rows) != 1 || resp.Columns[0] != "a" {
		t.Fatalf("first set = %v %v", resp.Columns, resp.Rows)
	}
	if len(resp.ResultSets) != 1 || resp.ResultSets[0].Columns[0] != "b" || len(resp.ResultSets[0].Rows) != 2 {
		t.Fatalf("extra sets = %+v", resp.ResultSets)
	}
	if resp.Warning != "" || resp.Limited {
		t.Fatalf("unexpected warning/limit: %q %v", resp.Warning, resp.Limited)
	}
}

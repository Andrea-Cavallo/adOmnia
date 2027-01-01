package database

import (
	"context"
	"database/sql"
	"errors"
	"regexp"
	"slices"
	"strconv"
	"strings"
)

// Structure side of Database Sync (§6): list tables, compare columns and keys,
// and write the DDL that brings the target in line. Only additive changes are
// generated (CREATE TABLE, ADD COLUMN): a type change or a column that exists
// only in the target is reported, never applied, so a sync cannot drop data.

// ddlDrivers can have tables created from the catalog: their column type is the
// full declared type. SQL Server and Oracle need full-type catalog queries
// (nvarchar with its length, NUMBER with precision/scale) so the generated DDL
// matches the source.
var ddlDrivers = map[string]bool{"postgres": true, "mysql": true, "sqlite": true, "sqlserver": true, "oracle": true}

func listTablesQuery(driver string) string {
	switch driver {
	case "postgres":
		return `SELECT table_name FROM information_schema.tables WHERE table_schema = COALESCE(NULLIF($1, ''), current_schema()) AND table_type = 'BASE TABLE' ORDER BY 1`
	case "mysql":
		return `SELECT TABLE_NAME FROM information_schema.TABLES WHERE TABLE_SCHEMA = COALESCE(NULLIF(?, ''), DATABASE()) AND TABLE_TYPE = 'BASE TABLE' ORDER BY 1`
	case "sqlite":
		return `SELECT name FROM sqlite_master WHERE type = 'table' AND name NOT LIKE 'sqlite_%' AND ?1 = ?1 ORDER BY 1`
	case "duckdb":
		return `SELECT table_name FROM duckdb_tables() WHERE database_name = current_database() AND schema_name = COALESCE(NULLIF($1, ''), current_schema()) ORDER BY 1`
	case "sqlserver":
		return `SELECT TABLE_NAME FROM INFORMATION_SCHEMA.TABLES WHERE TABLE_SCHEMA = COALESCE(NULLIF(@p1, ''), SCHEMA_NAME()) AND TABLE_TYPE = 'BASE TABLE' ORDER BY 1`
	case "oracle":
		return `SELECT table_name FROM all_tables WHERE owner = COALESCE(:1, USER) ORDER BY 1`
	}
	return ""
}

func listTables(ctx context.Context, db *sql.DB, driver, schema string) ([]string, error) {
	var arg any = schema
	if driver == "oracle" && schema == "" {
		arg = nil
	}
	rows, err := db.QueryContext(ctx, listTablesQuery(driver), arg)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []string
	for rows.Next() {
		var name string
		if err := rows.Scan(&name); err != nil {
			return nil, err
		}
		out = append(out, name)
	}
	return out, rows.Err()
}

// tableExists tells a missing table apart from a catalog error.
func tableExists(ctx context.Context, db *sql.DB, driver, schema, table string) (tableInfo, bool, error) {
	info, err := loadTableInfo(ctx, db, driver, schema, table)
	if err != nil && strings.Contains(err.Error(), "not found") {
		return tableInfo{}, false, nil
	}
	return info, err == nil, err
}

var (
	sequenceDefaultRe = regexp.MustCompile(`(?i)nextval\(|identity|autoincrement`)
	numericLiteralRe  = regexp.MustCompile(`^-?\d+(\.\d+)?$`)
	// SECURITY(F-34a9b1b53f): type SQL ammissibile — solo karakteri safe, niente ; ' " \ -- /* */
	safeSQLTypeRe = regexp.MustCompile(`^[A-Za-z][A-Za-z0-9_]*(\s*\(\s*\d+\s*(,\s*\d+\s*)?\))?(\s+(UNSIGNED|ZEROFILL))?(\s+ARRAY)?(\[[0-9]*\])?$`)
	// Default SQL ammissibili: NULL, numerici, stringhe quoted singole, CURRENT_*, booleani, espressioni di funzione note
	safeSQLDefaultRe = regexp.MustCompile(`^(?i)(NULL|TRUE|FALSE|CURRENT_[A-Z_]+|-?\d+(\.\d+)?|'[^';\\]*'|"[^";\\]*"|[A-Za-z_][A-Za-z0-9_]*\([^;)*]*\))$`)
)

// columnDDL renders one column definition; the second result explains a default left out.
// SECURITY(F-34a9b1b53f): c.Type e c.Default arrivano dal catalogo del database
// sorgente (controllato da chi possède il source, potenzialmente avversario) e
// venivano concatenate raw nel DDL eseguito sul target. Ora validiamo che il type
// sia un identificatore di tipo valido e che il default sia un letterale sicuro.
func columnDDL(driver string, c tableColumn, forceNullable bool) (string, string) {
	// Valida il type: solo caratteri آمن per un type SQL (lettere, cifre, spazi,
	// parentesi per i parametri, virgole, underscore). Rifiuta ; ' " \ e commenti.
	if !safeSQLTypeRe.MatchString(c.Type) {
		return quoteSQLIdent(driver, c.Name) + " TEXT", "unsafe column type skipped: " + c.Name
	}
	def := quoteSQLIdent(driver, c.Name) + " " + c.Type
	note := ""
	if c.Default != nil {
		switch d := strings.TrimSpace(*c.Default); {
		case sequenceDefaultRe.MatchString(d):
			note = "the default of " + c.Name + " uses a sequence and is not copied"
		case driver == "mysql" && d != "NULL" && !numericLiteralRe.MatchString(d) && !strings.HasPrefix(strings.ToUpper(d), "CURRENT_"):
			def += " DEFAULT " + sqlLiteral(d) // MySQL reports string defaults unquoted
		case safeSQLDefaultRe.MatchString(d):
			def += " DEFAULT " + d
		default:
			note = "the default of " + c.Name + " was not copied (unsafe expression)"
		}
	}
	if !c.Nullable && !forceNullable {
		def += " NOT NULL"
	}
	return def, note
}

func createTableDDL(driver, schema, table string, src tableInfo) (string, []string) {
	var parts, notes []string
	for _, c := range src.Columns {
		def, note := columnDDL(driver, c, false)
		parts = append(parts, def)
		if note != "" {
			notes = append(notes, note)
		}
	}
	if len(src.PrimaryKey) > 0 {
		keys := make([]string, 0, len(src.PrimaryKey))
		for _, k := range src.PrimaryKey {
			keys = append(keys, quoteSQLIdent(driver, k))
		}
		parts = append(parts, "PRIMARY KEY ("+strings.Join(keys, ", ")+")")
	}
	return "CREATE TABLE " + qualifiedTable(driver, schema, table) + " (\n  " + strings.Join(parts, ",\n  ") + "\n)", notes
}

// compareStructure fills the structure part of a table plan.
// It returns the columns the DDL adds, so the data diff can count them as NULL in the target.
func compareStructure(driver string, plan *syncTablePlan, src, dst tableInfo, targetSchema string, wantDDL bool) []tableColumn {
	var added []tableColumn
	for _, c := range src.Columns {
		other, ok := dst.column(c.Name)
		switch {
		case !ok && wantDDL && ddlDrivers[driver]:
			// A NOT NULL column added to a table with rows needs a value: add it nullable.
			def, note := columnDDL(driver, c, true)
			plan.Statements = append(plan.Statements, "ALTER TABLE "+qualifiedTable(driver, targetSchema, plan.Table)+" ADD "+columnKeyword(driver)+def)
			added = append(added, c)
			if !c.Nullable {
				plan.Warnings = append(plan.Warnings, c.Name+" is added as nullable: existing target rows have no value for it")
			}
			if note != "" {
				plan.Warnings = append(plan.Warnings, note)
			}
		case !ok:
			plan.Warnings = append(plan.Warnings, "column "+c.Name+" is missing in the target")
		case !strings.EqualFold(normalizeType(c.Type), normalizeType(other.Type)):
			plan.Warnings = append(plan.Warnings, "column "+c.Name+" is "+c.Type+" in the source and "+other.Type+" in the target: not changed")
		case c.Nullable != other.Nullable:
			plan.Warnings = append(plan.Warnings, "column "+c.Name+" nullability differs: not changed")
		}
	}
	for _, c := range dst.Columns {
		if _, ok := src.column(c.Name); !ok {
			plan.Warnings = append(plan.Warnings, "column "+c.Name+" exists only in the target: kept")
		}
	}
	if !slices.Equal(src.PrimaryKey, dst.PrimaryKey) {
		plan.Warnings = append(plan.Warnings, "primary keys differ (source "+keyList(src.PrimaryKey)+", target "+keyList(dst.PrimaryKey)+")")
	}
	return added
}

func columnKeyword(driver string) string {
	// SQL Server and Oracle use "ADD <col>" without the COLUMN keyword.
	// PostgreSQL, MySQL and SQLite accept "ADD COLUMN <col>".
	if driver == "sqlserver" || driver == "oracle" {
		return ""
	}
	return "COLUMN "
}

func normalizeType(t string) string {
	return strings.Join(strings.Fields(strings.ToLower(t)), " ")
}

func keyList(keys []string) string {
	if len(keys) == 0 {
		return "none"
	}
	return strings.Join(keys, ", ")
}

// runDDL applies the structure statements of one table. PostgreSQL, SQLite and
// SQL Server run DDL in a transaction, so a failing statement leaves nothing
// half done. Oracle commits DDL implicitly, so statements run one by one.
func runDDL(ctx context.Context, db *sql.DB, driver string, stmts []string) error {
	if len(stmts) == 0 {
		return nil
	}
	if driver == "postgres" || driver == "sqlite" || driver == "sqlserver" {
		return inTx(ctx, db, func(tx *sql.Tx) error {
			for i, s := range stmts {
				if _, err := tx.ExecContext(ctx, s); err != nil { // NOSONAR -- DDL built from the source catalog with quoted identifiers
					return errors.New("statement " + strconv.Itoa(i+1) + ": " + safeDatabaseError(err))
				}
			}
			return nil
		})
	}
	for i, s := range stmts {
		if _, err := db.ExecContext(ctx, s); err != nil { // NOSONAR -- DDL built from the source catalog with quoted identifiers
			return errors.New("statement " + strconv.Itoa(i+1) + ": " + safeDatabaseError(err))
		}
	}
	return nil
}

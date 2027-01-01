package java

import (
	"strings"
	"testing"

	"github.com/Andrea-Cavallo/adOmnia/internal/ide/project"
)

func covJavaDatasourceFields(values map[string]string) map[string]SpringValue {
	fields := make(map[string]SpringValue, len(values))
	for name, value := range values {
		fields[name] = SpringValue{Key: datasourcePrefix + name, Value: value}
	}
	return fields
}

func covJavaAssertUnresolved(t *testing.T, got []string, want ...string) {
	t.Helper()
	if strings.Join(got, ",") != strings.Join(want, ",") {
		t.Fatalf("unresolved = %v, want %v", got, want)
	}
}

func TestCovJavaConfiguredDatabasesRejectsEmptyRootAndUnknownFields(t *testing.T) {
	if got := New().ConfiguredDatabases(project.Unit{}); got != nil {
		t.Fatalf("empty unit root = %+v, want nil", got)
	}
	values := []SpringValue{
		{Key: "server.port", Value: "8080"},
		{Key: "spring.datasource.hikari.maximumPoolSize", Value: "10"},
	}
	if got := datasourcesOf(values, t.TempDir()); got != nil {
		t.Fatalf("unknown datasource fields = %+v, want nil", got)
	}
}

func TestCovJavaBuildDatasourceRejectsMissingHostAndInvalidURL(t *testing.T) {
	if _, ok := buildDatasource(map[string]SpringValue{}, "", nil, t.TempDir()); ok {
		t.Fatal("fields without a URL or host must not describe a datasource")
	}
	database, ok := buildDatasource(covJavaDatasourceFields(map[string]string{"url": "not-a-jdbc-url"}), "", nil, t.TempDir())
	if !ok {
		t.Fatal("an invalid URL should remain visible with unresolved metadata")
	}
	covJavaAssertUnresolved(t, database.Unresolved, "url")
}

func TestCovJavaBuildDatasourceValidatesPortAndPlaceholderFields(t *testing.T) {
	t.Run("invalid port", func(t *testing.T) {
		database, ok := buildDatasource(covJavaDatasourceFields(map[string]string{
			"host": "localhost", "port": "70000", "database": "orders", "driver-class-name": "org.postgresql.Driver",
		}), "", nil, t.TempDir())
		if !ok || database.Port != 0 {
			t.Fatalf("invalid port database = %+v, %v", database, ok)
		}
		covJavaAssertUnresolved(t, database.Unresolved, "port")
	})
	t.Run("placeholder host", func(t *testing.T) {
		database, ok := buildDatasource(covJavaDatasourceFields(map[string]string{
			"host": "${DB_HOST}", "database": "orders", "driver-class-name": "org.postgresql.Driver",
		}), "", nil, t.TempDir())
		if !ok || database.Host != "" {
			t.Fatalf("placeholder host database = %+v, %v", database, ok)
		}
		covJavaAssertUnresolved(t, database.Unresolved, "host")
	})
	t.Run("placeholder database", func(t *testing.T) {
		database, ok := buildDatasource(covJavaDatasourceFields(map[string]string{
			"host": "localhost", "database": "${DB_NAME}", "driver-class-name": "org.postgresql.Driver",
		}), "", nil, t.TempDir())
		if !ok || database.Database != "" {
			t.Fatalf("placeholder database = %+v, %v", database, ok)
		}
		covJavaAssertUnresolved(t, database.Unresolved, "database")
	})
}

func TestCovJavaBuildDatasourceReportsMissingVendorAndDatabase(t *testing.T) {
	t.Run("vendor", func(t *testing.T) {
		database, ok := buildDatasource(covJavaDatasourceFields(map[string]string{"host": "localhost", "database": "orders"}), "", nil, t.TempDir())
		if !ok || database.Vendor != "" || database.Driver != "" {
			t.Fatalf("missing vendor database = %+v, %v", database, ok)
		}
		covJavaAssertUnresolved(t, database.Unresolved, "vendor")
	})
	t.Run("database", func(t *testing.T) {
		database, ok := buildDatasource(covJavaDatasourceFields(map[string]string{"url": "jdbc:postgresql://localhost:5432"}), "", nil, t.TempDir())
		if !ok || database.Database != "" {
			t.Fatalf("missing database = %+v, %v", database, ok)
		}
		covJavaAssertUnresolved(t, database.Unresolved, "database")
	})
}

func TestCovJavaDatasourceHelpersDedupeAndUseSafeFallbacks(t *testing.T) {
	if got := dedupeStrings([]string{"url", "url", "host", "host"}); strings.Join(got, ",") != "url,host" {
		t.Fatalf("dedupeStrings() = %v", got)
	}
	if got := dedupeStrings(nil); got != nil {
		t.Fatalf("dedupeStrings(nil) = %v", got)
	}
	if got := sslModeFromQuery("x=1&SSLMode=require"); got != "require" {
		t.Fatalf("case-insensitive SSL mode = %q", got)
	}
	target, ok := parseJdbcURL("jdbc:postgresql://db:5432/orders?x=1")
	if !ok || target.sslMode != "" {
		t.Fatalf("query without SSL mode = %+v, %v", target, ok)
	}
	if got := relativeToRoot(t.TempDir(), "application.properties"); got != "application.properties" {
		t.Fatalf("relative path fallback = %q", got)
	}
}

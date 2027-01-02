package golang

import (
	"go/parser"
	"go/token"
	"testing"
)

func TestCovMoreSecurityCommandContextAndJoinInputs(t *testing.T) {
	t.Run("command context", func(t *testing.T) {
		source := `package p
import ("context"; "os/exec")
func f(ctx context.Context, name string) { exec.CommandContext(ctx, "powershell", "-Command", "Write-Output "+name) }`
		rules := rulesFound(t, source)
		if len(rules) != 1 || rules[0] != RuleCommandInjection {
			t.Fatalf("rules = %v", rules)
		}
	})
	t.Run("join request path", func(t *testing.T) {
		source := `package p
import ("net/http"; "path/filepath")
func h(base string, r *http.Request) { filepath.Join(base, r.URL.Path) }`
		rules := rulesFound(t, source)
		if len(rules) != 1 || rules[0] != RulePathTraversal {
			t.Fatalf("rules = %v", rules)
		}
	})
}

func TestCovMoreSecurityParenthesizedAndNonSQLStrings(t *testing.T) {
	t.Run("dynamic parentheses", func(t *testing.T) {
		source := `package p
import ("database/sql"; "fmt")
func f(db *sql.DB, id int) { db.Query((fmt.Sprintf("SELECT * FROM users WHERE id = %d", id))) }`
		rules := rulesFound(t, source)
		if len(rules) != 1 || rules[0] != RuleSQLInjection {
			t.Fatalf("rules = %v", rules)
		}
	})
	t.Run("constant parentheses", func(t *testing.T) {
		source := `package p
import "database/sql"
func f(db *sql.DB) { db.Query(("SELECT " + "id FROM users")) }`
		if rules := rulesFound(t, source); len(rules) != 0 {
			t.Fatalf("constant query flagged: %v", rules)
		}
	})
	t.Run("not SQL", func(t *testing.T) {
		source := `package p
import ("database/sql"; "fmt")
func f(db *sql.DB, name string) { db.Query(fmt.Sprintf("hello %s", name)) }`
		if rules := rulesFound(t, source); len(rules) != 0 {
			t.Fatalf("non-SQL text flagged: %v", rules)
		}
	})
}

func TestCovMoreSecurityCommandGuards(t *testing.T) {
	tests := map[string]string{
		"too few arguments": `package p
import "os/exec"
func f() { exec.Command("sh", "-c") }`,
		"dynamic program": `package p
import "os/exec"
func f(program string) { exec.Command(program, "-c", "ls") }`,
		"wrong shell flag": `package p
import "os/exec"
func f(name string) { exec.Command("sh", "-x", "ls "+name) }`,
		"dynamic shell flag": `package p
import "os/exec"
func f(flag string) { exec.Command("sh", flag, "ls") }`,
	}
	for name, source := range tests {
		t.Run(name, func(t *testing.T) {
			if rules := rulesFound(t, source); len(rules) != 0 {
				t.Fatalf("rules = %v", rules)
			}
		})
	}
}

func TestCovMoreSecurityLiteralAndPermissionGuards(t *testing.T) {
	tests := map[string]string{
		"dynamic RSA bits": `package p
import ("crypto/rand"; "crypto/rsa")
func f(bits int) { rsa.GenerateKey(rand.Reader, bits) }`,
		"missing file mode": `package p
import "os"
func f() { os.WriteFile("app.log", nil) }`,
		"non identifier TLS key": `package p
import "crypto/tls"
var c = &tls.Config{"InsecureSkipVerify": true}`,
	}
	for name, source := range tests {
		t.Run(name, func(t *testing.T) {
			if rules := rulesFound(t, source); len(rules) != 0 {
				t.Fatalf("rules = %v", rules)
			}
		})
	}
}

func TestCovMoreSecurityDynamicListenAddressIsNotAssumedLocal(t *testing.T) {
	source := `package p
import "net/http"
func f(address string) { http.ListenAndServe(address, nil) }`
	rules := rulesFound(t, source)
	if len(rules) != 1 || rules[0] != RuleInsecureHTTP {
		t.Fatalf("rules = %v", rules)
	}
}

func TestCovMoreSecurityRequestParameterGuards(t *testing.T) {
	checker := &securityChecker{}
	if names := checker.requestParameters(nil); len(names) != 0 {
		t.Fatalf("nil signature names = %v", names)
	}
	source := `package p
import ("encoding/json"; "net/http")
func h(r http.Request) { var v any; json.NewDecoder(r.Body).Decode(&v) }`
	if rules := rulesFound(t, source); len(rules) != 0 {
		t.Fatalf("non-pointer request flagged: %v", rules)
	}
}

func TestCovMoreSecurityFileAccessClassification(t *testing.T) {
	tests := []struct {
		importPath, name string
		want             bool
	}{
		{"net/http", "ServeFile", true},
		{"net/http", "Get", false},
		{"os", "Open", true},
		{"os", "WriteFile", false},
		{"path/filepath", "Join", false},
	}
	for _, test := range tests {
		if got := isFileAccess(test.importPath, test.name); got != test.want {
			t.Errorf("isFileAccess(%q, %q) = %v, want %v", test.importPath, test.name, got, test.want)
		}
	}
}

func TestCovMoreSecurityReportDeduplicatesNodeAndRule(t *testing.T) {
	const source = "package p\nvar X = 1\n"
	fset := token.NewFileSet()
	file, err := parser.ParseFile(fset, "x.go", source, 0)
	if err != nil {
		t.Fatal(err)
	}
	checker := &securityChecker{files: fset, source: []byte(source)}
	node := file.Decls[0]
	checker.report(node, RuleWeakCrypto, "first")
	checker.report(node, RuleWeakCrypto, "duplicate")
	if len(checker.findings) != 1 || checker.findings[0].Message != "first" {
		t.Fatalf("findings = %+v", checker.findings)
	}
}

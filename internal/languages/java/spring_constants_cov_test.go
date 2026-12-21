package java

import (
	"strings"
	"testing"
)

func TestSpringConstantsHelpersCov(t *testing.T) {
	if !HasConstantMarker("<const:X>") || HasConstantMarker("/plain") {
		t.Fatal("HasConstantMarker mismatch")
	}
	parts := splitOutsideQuotes(`a,"b+c",f(x,y),d[1]`, ',')
	if len(parts) != 4 || parts[1] != `"b+c"` || parts[2] != "f(x,y)" || parts[3] != "d[1]" {
		t.Fatalf("splitOutsideQuotes = %#v", parts)
	}
	// Escaped quotes inside strings stay in one part; nested parens/braces tracked.
	parts = splitOutsideQuotes(`"a\"b",x`, ',')
	if len(parts) != 2 || parts[0] != `"a\"b"` {
		t.Fatalf("escaped quote split = %#v", parts)
	}

	if got, ok := concatExpression(`Api.BASE + "/users/" + V1`); !ok || got != "<const:Api.BASE>/users/<const:V1>" {
		t.Fatalf("concatExpression = %q %v", got, ok)
	}
	if got, ok := concatExpression(`"/fixed"`); !ok || got != "/fixed" {
		t.Fatalf("literal concat = %q %v", got, ok)
	}
	if _, ok := concatExpression(`getPath()`); ok {
		t.Fatal("call expression must fail")
	}
	if _, ok := concatExpression(`"a" + x()`); ok {
		t.Fatal("mixed call expression must fail")
	}

	cases := []struct {
		args string
		want string
	}{
		{`("/plain")`, ""},
		{`(value = Api.BASE + "/x", produces = "json")`, "<const:Api.BASE>/x"},
		{`(path = Api.PATH)`, "<const:Api.PATH>"},
		{`(produces = "json", Api.BASE)`, ""},
		{`({Api.BASE + "/y", Api.OTHER})`, "<const:Api.BASE>/y"},
		{`("/literal", extra)`, ""},
		{`(method = POST, "/ignored")`, ""},
	}
	for _, tc := range cases {
		if got := pathExpression(tc.args); got != tc.want {
			t.Errorf("pathExpression(%q) = %q, want %q", tc.args, got, tc.want)
		}
	}
}

func TestStringConstantsInFileAndResolveCov(t *testing.T) {
	source := `
package demo;
public class Api {
  public static final String BASE = "/api";
  public static final String USERS = BASE + "/users";
  static final String VERSION = "v1";
  private static final String UNKNOWN = SOME_CALL();
  public static class Admin {
    public static final String ROOT = Api.BASE + "/admin";
    // comment { not a brace
    public static final String PATH = ROOT + "/" + VERSION;
  }
  public interface Inner {
    String IT = BASE;
  }
}`
	constants := StringConstantsInFile([]byte(source))
	if constants["BASE"] != "/api" || constants["USERS"] != "<const:BASE>/users" {
		t.Fatalf("constants = %v", constants)
	}
	if _, exists := constants["UNKNOWN"]; exists {
		t.Fatalf("unevaluable constant registered: %v", constants)
	}
	if constants["Api.BASE"] != "/api" || constants["Admin.ROOT"] != "<const:Api.BASE>/admin" {
		t.Fatalf("qualified constants = %v", constants)
	}
	if constants["Api.Admin.PATH"] == "" {
		t.Fatalf("nested qualified path missing: %v", constants)
	}
	// No constants returns nil.
	if got := StringConstantsInFile([]byte("class X {}")); got != nil {
		t.Fatalf("no constants = %v", got)
	}
	// Enclosing types ignores braces in comments and strings.
	text := `class Outer { /* } */ class Inner { static final String X = "1"; } }`
	enclosing := enclosingTypes(text, strings.Index(text, "static"))
	if len(enclosing) != 2 || enclosing[0] != "Outer" || enclosing[1] != "Inner" {
		t.Fatalf("enclosingTypes = %v", enclosing)
	}

	resolved, ok := ResolveConstants("<const:Api.BASE>/users/<const:Api.USERS>", map[string]string{
		"Api.BASE":  "/api",
		"Api.USERS": "<const:Api.BASE>/users",
	})
	if !ok || resolved != "/api/users//api/users" {
		t.Fatalf("ResolveConstants = %q %v", resolved, ok)
	}
	resolved, ok = ResolveConstants("<const:Missing>/x", map[string]string{"BASE": "/api"})
	if ok || resolved != "<Missing>/x" {
		t.Fatalf("unresolved constant = %q %v", resolved, ok)
	}
	if value, ok := lookupConstant(map[string]string{"BASE": "/api"}, "pkg.BASE"); !ok || value != "/api" {
		t.Fatalf("lookupConstant fallback = %q %v", value, ok)
	}
	if _, ok := lookupConstant(map[string]string{}, "A.B.C"); ok {
		t.Fatal("missing constant must not resolve")
	}
	if _, ok := lookupConstant(map[string]string{}, "A"); ok {
		t.Fatal("missing unqualified constant must not resolve")
	}
}

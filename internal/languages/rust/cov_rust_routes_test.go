package rust

import "testing"

// TestCovRustUtoipaHandlerAfterBlankLine: utoipaEndpoints salta le righe vuote tra l'attributo
// #[utoipa::path] e la fn, e legge il nome dell'handler decorato.
func TestCovRustUtoipaHandlerAfterBlankLine(t *testing.T) {
	endpoints := endpointsOf(t, `#[utoipa::path(get, path = "/items")]

pub async fn list_items() -> Json<Vec<Item>> { todo!() }
`)
	if len(endpoints) != 1 {
		t.Fatalf("endpoints = %+v", endpoints)
	}
	got := endpoints[0]
	if got.Method != "GET" || got.Path != "/items" || got.Handler != "list_items" {
		t.Fatalf("endpoint = %+v", got)
	}
}

// TestCovRustStripCommentsEscapedQuoteAndInlineBlock: stripRustComments rispetta le stringhe con
// virgolette escapate (un // dentro la stringa non è un commento) e i blocchi /* */ chiusi sulla
// stessa riga.
func TestCovRustStripCommentsEscapedQuoteAndInlineBlock(t *testing.T) {
	endpoints := endpointsOf(t, `let s = "a\"//b"; // #[get("/fake")]
/* inline */ #[get("/real")]
fn real() {}
`)
	if len(endpoints) != 1 {
		t.Fatalf("endpoints = %+v", endpoints)
	}
	if endpoints[0].Method != "GET" || endpoints[0].Path != "/real" || endpoints[0].Handler != "real" {
		t.Fatalf("endpoint = %+v", endpoints[0])
	}
}

// TestCovRustAttributeSkipsBlankLinesBeforeFn: attributeEndpoints salta le righe vuote tra
// l'attributo di route e la fn decorata.
func TestCovRustAttributeSkipsBlankLinesBeforeFn(t *testing.T) {
	endpoints := endpointsOf(t, `#[get("/spaced")]

fn spaced() {}
`)
	if len(endpoints) != 1 || endpoints[0].Method != "GET" || endpoints[0].Path != "/spaced" || endpoints[0].Handler != "spaced" {
		t.Fatalf("endpoints = %+v", endpoints)
	}
}

// TestCovRustMountQualifiedRouteNames: mountPrefixes risolve i nomi qualificati di routes!
// (routes![handlers::hello]) all'ultimo segmento, così il mount compone il percorso.
func TestCovRustMountQualifiedRouteNames(t *testing.T) {
	got := paths(t, `#[get("/hello")]
fn hello() -> &'static str { "hi" }

#[launch]
fn rocket() -> _ {
    rocket::build().mount("/base", routes![handlers::hello])
}
`)
	if len(got) != 1 || got[0] != "GET /base/hello" {
		t.Fatalf("got %v", got)
	}
}

// TestCovRustNestScopeSurvivesEscapedQuoteInString: closingParen ignora le virgolette escapate
// dentro le stringhe: lo scope del .nest si chiude alla parentesi giusta e la route interna resta
// prefissata.
func TestCovRustNestScopeSurvivesEscapedQuoteInString(t *testing.T) {
	got := paths(t, `let app = Router::new().nest("/api", Router::new().route("/x", get(h)).with_state(Name("a\"b")));
`)
	containsAll(t, got, "GET /api/x")
}

// TestCovRustUnclosedNestEndsAtStatementEnd: closingParen senza parentesi di chiusura restituisce
// la fine dell'istruzione: nessuno scope leak, nessun endpoint inventato, nessun crash.
func TestCovRustUnclosedNestEndsAtStatementEnd(t *testing.T) {
	got := paths(t, `Router::new().nest("/api", Router::new()
`)
	if len(got) != 0 {
		t.Fatalf("got %v", got)
	}
}

// TestCovRustScopeEnclosingEndAtStatementEnd: enclosingEnd senza ) di chiusura dopo web::scope
// restituisce la fine dell'istruzione.
func TestCovRustScopeEnclosingEndAtStatementEnd(t *testing.T) {
	got := paths(t, `web::scope("/api")
`)
	if len(got) != 0 {
		t.Fatalf("got %v", got)
	}
}

// TestCovRustScopeEnclosingEndSkipsEscapedQuote: enclosingEnd ignora le virgolette escapate nelle
// stringhe dopo la chiusura di web::scope: il gruppo che contiene lo scope si chiude al posto giusto.
func TestCovRustScopeEnclosingEndSkipsEscapedQuote(t *testing.T) {
	got := paths(t, `App::new().service(web::scope("/api").route("/x", web::get().to(h)).with_state(Name("a\"b")))
`)
	containsAll(t, got, "GET /api/x")
}

// TestCovRustUnbalancedRouteChainKeepsVerbs: balanced senza parentesi di chiusura restituisce il
// resto dell'istruzione: la catena di verbi della route viene comunque letta.
func TestCovRustUnbalancedRouteChainKeepsVerbs(t *testing.T) {
	got := paths(t, `Router::new().route("/x", get(h)
`)
	containsAll(t, got, "GET /x")
}

// TestCovRustParenBalanceIgnoresEscapedQuoteStrings: rustParenBalance non conta le parentesi dentro
// le stringhe con virgolette escapate: le istruzioni non si fondono.
func TestCovRustParenBalanceIgnoresEscapedQuoteStrings(t *testing.T) {
	if balance := rustParenBalance(`"a\"("`); balance != 0 {
		t.Fatalf("paren inside an escaped-quote string must not count, got %d", balance)
	}
	got := paths(t, `let s = "a\"(";
Router::new().route("/x", get(h));
`)
	if len(got) != 1 || got[0] != "GET /x" {
		t.Fatalf("got %v", got)
	}
}

// TestCovRustNormalizeRocketRegexParam: normalizeRustPath porta <id:regex> a {id}: il regex di
// rocket viene scartato.
func TestCovRustNormalizeRocketRegexParam(t *testing.T) {
	got := paths(t, `#[get("/users/<id:\d+>")]
fn user(id: u32) {}
`)
	containsAll(t, got, "GET /users/{id}")
}

// TestCovRustJoinRustPathEdges: joinRustPath compone prefisso e percorso con una sola barra e
// gestisce i bordi: entrambe vuote, prefisso senza barra iniziale, percorso vuoto o "/", percorso
// senza barra iniziale.
func TestCovRustJoinRustPathEdges(t *testing.T) {
	cases := []struct{ prefix, path, want string }{
		{"", "", "/"},
		{"", "/x", "/x"},
		{"api", "/x", "/api/x"},
		{"/api/", "/x", "/api/x"},
		{"/api", "", "/api"},
		{"/api", "/", "/api"},
		{"/api", "x", "/api/x"},
	}
	for _, tc := range cases {
		if got := joinRustPath(tc.prefix, tc.path); got != tc.want {
			t.Errorf("joinRustPath(%q, %q) = %q, want %q", tc.prefix, tc.path, got, tc.want)
		}
	}
}

// TestCovRustMountComposesEdgePaths: i mount rocket componono i cammini ai bordi tramite
// joinRustPath: prefisso senza barra iniziale, route "/", route vuota alla radice vuota, route senza
// barra iniziale.
func TestCovRustMountComposesEdgePaths(t *testing.T) {
	got := paths(t, `#[get("/hello")]
fn hello() -> &'static str { "hi" }

#[launch]
fn rocket() -> _ {
    rocket::build().mount("api", routes![hello])
}
`)
	containsAll(t, got, "GET /api/hello")

	got = paths(t, `#[get("/")]
fn index() -> &'static str { "hi" }

#[launch]
fn rocket() -> _ {
    rocket::build().mount("/base", routes![index])
}
`)
	containsAll(t, got, "GET /base")

	got = paths(t, `#[get("")]
fn root() -> &'static str { "hi" }

#[launch]
fn rocket() -> _ {
    rocket::build().mount("", routes![root])
}
`)
	containsAll(t, got, "GET /")

	got = paths(t, `#[get("hello")]
fn hello() -> &'static str { "hi" }

#[launch]
fn rocket() -> _ {
    rocket::build().mount("/base", routes![hello])
}
`)
	containsAll(t, got, "GET /base/hello")
}

package blood

import "testing"

// `.clone()` is built in for the types of the Derives section of language.md whose parts can be cloned. What
// adOmnia cannot see whole (`..` in std.sig) and what must not be cloned is left out.
func TestCloneIsOfferedWhereItExists(t *testing.T) {
	p := newCompletionProject(t, map[string]string{"package.blood": "Package { name: \"app\" }\n", "types.blood": `namespace app
pub struct Plain { a: str, b: Vec<Nested>, c: Map<str, u64>, d: Option<Leaf> }
struct Nested { n: [u8; 4], leaf: view Leaf }
enum Leaf { A, B { x: u64, y: str }, C(Nested2, bool) }
struct Nested2 { ok: bool }
struct Cycle { next: Option<Vec<Cycle>> }
pub linear struct Handle { fd: u64 }
struct Owner { handle: Vec<Handle> }
enum Holder { None, Some(Handle) }
@interior_mut
struct Counter { n: u64 }
struct Generic<T> { item: T }
struct Unknown { x: std.sync.Mutex<u64> }
struct Closure { f: (u64) -> u64 }
`})
	p.installStd()
	for typed, offered := range map[string]bool{"Plain": true, "Nested": true, "Leaf": true, "Cycle": true, "str": true, "[Plain]": true, "Vec<Plain>": true, "Option<Leaf>": true, "view Plain": true,
		"Handle": false, "Owner": false, "Holder": false, "Counter": false, "Generic<u64>": false, "Unknown": false, "Closure": false, "std.text.Chars": false,
		"Vec<Handle>": false, "Missing": false, "mut Plain": false,
		// A Copy value needs no clone.
		"u64": false} {
		items := p.at("main.blood", "namespace app\nfn f(v: "+typed+") {\n    v.|\n}\n", nil)
		clone := find(items, "clone")
		if (clone != nil) != offered {
			t.Errorf("%s: clone = %v", typed, clone)
		}
		if clone != nil && (clone.Kind != kindMethod || clone.Detail == "" || clone.SortText[0] != '4') {
			t.Errorf("%s: %+v", typed, clone)
		}
	}
}

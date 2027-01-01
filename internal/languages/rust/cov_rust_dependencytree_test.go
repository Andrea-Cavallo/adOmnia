package rust

import "testing"

// TestCovRustCargoLockTreeReadsTheLockFile: CargoLockTree legge il Cargo.lock del progetto e
// restituisce l'albero: il cammino di successo, non solo l'errore di file mancante. La dipendenza
// in forma "nome versione" (lock v1/v2) viene risolta al nome.
func TestCovRustCargoLockTreeReadsTheLockFile(t *testing.T) {
	root := t.TempDir()
	writeFile(t, root, "Cargo.lock", "[[package]]\nname = \"app\"\nversion = \"0.1.0\"\ndependencies = [\"serde 1.0.100\"]\n\n[[package]]\nname = \"serde\"\nversion = \"1.0.100\"\nsource = \"registry+https://github.com/rust-lang/crates.io-index\"\n")
	tree, err := CargoLockTree(root)
	if err != nil {
		t.Fatal(err)
	}
	if len(tree) != 2 || tree[0].Name != "app" || tree[0].Depth != 0 || tree[1].Name != "serde" || tree[1].Depth != 1 {
		t.Fatalf("tree = %+v", tree)
	}
}

// TestCovRustParseCargoLockTreeSkipsIncompletePackages: le voci [[package]] senza nome o senza
// versione vengono saltate, non finiscono nell'albero.
func TestCovRustParseCargoLockTreeSkipsIncompletePackages(t *testing.T) {
	tree := parseCargoLockTree([]byte(`
[[package]]
name = "ghost"

[[package]]
version = "0.1.0"

[[package]]
name = "real"
version = "0.1.0"
`))
	if len(tree) != 1 || tree[0].Name != "real" || tree[0].Depth != 0 {
		t.Fatalf("tree = %+v", tree)
	}
}

// TestCovRustParseCargoLockTreeSortsRoots: i root (crate senza source, cioè i membri locali) escono
// in ordine alfabetico.
func TestCovRustParseCargoLockTreeSortsRoots(t *testing.T) {
	tree := parseCargoLockTree([]byte(`
[[package]]
name = "zeta"
version = "0.1.0"

[[package]]
name = "alpha"
version = "0.1.0"
`))
	if len(tree) != 2 || tree[0].Name != "alpha" || tree[1].Name != "zeta" {
		t.Fatalf("tree = %+v", tree)
	}
	for _, node := range tree {
		if node.Depth != 0 {
			t.Fatalf("root depth = %+v", node)
		}
	}
}

// TestCovRustDepNameStripsVersion: depName toglie la versione dalle voci "nome versione" del lock
// v1/v2 e lascia integri i nomi semplici.
func TestCovRustDepNameStripsVersion(t *testing.T) {
	cases := []struct{ entry, want string }{
		{"serde 1.0.100", "serde"},
		{"my-crate 0.2.0", "my-crate"},
		{"serde", "serde"},
	}
	for _, tc := range cases {
		if got := depName(tc.entry); got != tc.want {
			t.Errorf("depName(%q) = %q, want %q", tc.entry, got, tc.want)
		}
	}
}

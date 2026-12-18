package codestudio

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestWorkspaceGraphServiceFlow(t *testing.T) {
	requireGo(t)
	root := sweepRepo(t, sweepGoFiles)
	service, id := openSweepSession(t, root, true)
	service.ConfigureGraphStore(t.TempDir())

	summary, err := service.WorkspaceGraphSummary(id, true)
	if err != nil {
		t.Fatal(err)
	}
	if summary.Cached || summary.Edges == 0 || summary.Problems == nil {
		t.Fatalf("una ricostruzione forzata produce un grafo nuovo con archi: %+v", summary)
	}
	again, err := service.WorkspaceGraphSummary(id, false)
	if err != nil || !again.Cached {
		t.Fatalf("la seconda lettura usa la cache: %+v %v", again, err)
	}

	full, err := service.WorkspaceGraph(id)
	if err != nil || len(full.Nodes) == 0 || full.Language != "go" {
		t.Fatalf("grafo completo: %d nodi, %q, %v", len(full.Nodes), full.Language, err)
	}

	nodes, err := service.GraphSearch(id, "getUser", nil, 0)
	if err != nil || len(nodes) == 0 {
		t.Fatalf("la ricerca trova l'handler: %v %v", nodes, err)
	}
	impact, err := service.GraphImpactOf(id, nodes[0].ID)
	if err != nil {
		t.Fatal(err)
	}
	_ = impact
	if _, err := service.GraphImpactOf(id, "func:nope"); err == nil {
		t.Fatal("un nodo sconosciuto è un errore")
	}

	ready, err := service.GraphSearchReady(id, "Name", nil, 999)
	if err != nil || len(ready) == 0 {
		t.Fatalf("la ricerca veloce usa il grafo già costruito: %v %v", ready, err)
	}

	line := lineOf(t, sweepGoFiles["main.go"], "func getUser")
	if _, err := service.GraphImpact(id, "main.go", line+1); err != nil {
		t.Fatalf("impatto dentro una funzione: %v", err)
	}
	if _, err := service.GraphImpact(id, "main.go", 1); err == nil {
		t.Fatal("fuori da ogni funzione l'impatto è un errore")
	}
	if _, err := service.GraphImpact(id, "go.mod", 1); err == nil {
		t.Fatal("una riga di go.mod che non è un require è un errore")
	}

	exposures, err := service.SecurityExposures(id, []FindingLocation{{Fingerprint: "a", File: "main.go", Line: line + 1}, {Fingerprint: "b", File: "missing.go", Line: 1}})
	if err != nil || len(exposures) != 2 || exposures[0].Function == "" || exposures[1].Function != "" {
		t.Fatalf("esposizioni: %+v %v", exposures, err)
	}

	risk, err := service.RiskMap(id)
	if err != nil || len(risk.Packages) == 0 {
		t.Fatalf("risk map: %+v %v", risk, err)
	}
	heatmap, err := service.PackageHeatmap(id)
	if err != nil || len(heatmap.Packages) == 0 || heatmap.Imports == nil {
		t.Fatalf("heatmap: %+v %v", heatmap, err)
	}

	checkWorkspaceDrift(t, service, id, root)
}

func checkWorkspaceDrift(t *testing.T, service *Service, id, root string) {
	t.Helper()
	drift, err := service.ArchitectureDrift(id)
	if err != nil {
		t.Fatal(err)
	}
	_ = drift
	rel, err := service.CreateArchitectureRules(id)
	if err != nil || rel == "" {
		t.Fatalf("regole: %q %v", rel, err)
	}
	if _, err := os.Stat(filepath.Join(root, filepath.FromSlash(rel))); err != nil {
		t.Fatalf("il file delle regole esiste: %v", err)
	}
	if again, err := service.CreateArchitectureRules(id); err != nil || again != rel {
		t.Fatalf("la seconda chiamata non riscrive: %q %v", again, err)
	}
	if _, err := service.ArchitectureDrift(id); err != nil {
		t.Fatalf("drift con le regole: %v", err)
	}

	contract, err := service.APIContractDrift(id)
	if err != nil || contract.Operations == 0 || contract.Contract != "" {
		t.Fatalf("senza OpenAPI il contratto è vuoto ma le route ci sono: %+v %v", contract, err)
	}
	events, err := service.EventContractDrift(id)
	if err != nil || events.Topics == nil || events.Schemas == nil {
		t.Fatalf("eventi: %+v %v", events, err)
	}
}

func TestWorkspaceGraphRequiresSessionAndTrust(t *testing.T) {
	service, _ := openSweepSession(t, t.TempDir(), false)
	if _, err := service.WorkspaceGraphSummary("missing", false); err == nil {
		t.Fatal("sessione sconosciuta")
	}
	if _, err := service.GraphSearchReady("missing", "x", nil, 1); err == nil {
		t.Fatal("sessione sconosciuta")
	}
	if _, err := service.ArchitectureDrift("missing"); err == nil {
		t.Fatal("sessione sconosciuta")
	}
	if _, err := service.CreateArchitectureRules("missing"); err == nil {
		t.Fatal("sessione sconosciuta")
	}
	for name, call := range map[string]func(string) error{
		"graph":    func(id string) error { _, err := service.WorkspaceGraph(id); return err },
		"impact":   func(id string) error { _, err := service.GraphImpact(id, "a.go", 1); return err },
		"impactOf": func(id string) error { _, err := service.GraphImpactOf(id, "x"); return err },
		"search":   func(id string) error { _, err := service.GraphSearch(id, "x", nil, 1); return err },
		"exposure": func(id string) error { _, err := service.SecurityExposures(id, nil); return err },
		"risk":     func(id string) error { _, err := service.RiskMap(id); return err },
		"heatmap":  func(id string) error { _, err := service.PackageHeatmap(id); return err },
		"contract": func(id string) error { _, err := service.APIContractDrift(id); return err },
		"events":   func(id string) error { _, err := service.EventContractDrift(id); return err },
	} {
		if err := call("missing"); err == nil {
			t.Errorf("%s: una sessione sconosciuta è un errore", name)
		}
	}
	// Grafo mai costruito e nessun salvataggio: la ricerca veloce restituisce una lista vuota.
	_, id := openSweepSession(t, t.TempDir(), false)
	if nodes, err := service.GraphSearchReady(id, "x", nil, 0); err == nil && len(nodes) != 0 {
		t.Fatalf("nessun grafo, nessun risultato: %v", nodes)
	}
}

func TestRequiredModuleAtReadsRequireLines(t *testing.T) {
	root := t.TempDir()
	writeProjectFiles(t, root, map[string]string{"go.mod": "module x\n\nrequire example.com/a v1.0.0\n\nrequire (\n\texample.com/b v1.2.0\n)\n"})
	service, id := openSweepSession(t, root, false)
	cases := []struct {
		line int
		want string
		ok   bool
	}{
		{2, "", false}, {3, "example.com/a", true}, {5, "", false}, {6, "example.com/b", true}, {99, "", false},
	}
	for _, tc := range cases {
		got, ok := service.requiredModuleAt(id, "go.mod", tc.line)
		if got != tc.want || ok != tc.ok {
			t.Errorf("riga %d: %q %v, want %q %v", tc.line, got, ok, tc.want, tc.ok)
		}
	}
	if _, ok := service.requiredModuleAt(id, "missing.mod", 1); ok {
		t.Fatal("file mancante")
	}
	if _, ok := service.requiredModuleAt("nope", "go.mod", 3); ok {
		t.Fatal("sessione mancante")
	}
}

func TestCompareRevisionsAgainstHead(t *testing.T) {
	requireGo(t)
	root := sweepRepo(t, sweepGoFiles)
	// Modifica non committata: un nuovo package importato da main.
	writeProjectFiles(t, root, map[string]string{
		"extra/extra.go": "package extra\n\nfunc Value() int { return 1 }\n",
		"main.go":        strings.Replace(sweepGoFiles["main.go"], `"example.test/sweep/store"`, "\"example.test/sweep/extra\"\n\t\"example.test/sweep/store\"", 1) + "\nvar _ = extra.Value\n",
	})
	service, id := openSweepSession(t, root, true)
	service.ConfigureGraphStore(t.TempDir())

	diff, err := service.CompareArchitecture(id, "HEAD")
	if err != nil {
		t.Fatal(err)
	}
	if diff.Base != "HEAD" || len(diff.AddedImports) == 0 {
		t.Fatalf("il nuovo import compare fra quelli aggiunti: %+v", diff)
	}
	if _, err := service.CompareArchitecture(id, ""); err == nil {
		t.Fatal("un ref vuoto è un errore")
	}
	if _, err := service.CompareAPI(id, "HEAD"); err != nil {
		t.Fatal(err)
	}
	if _, err := service.CompareEvents(id, "HEAD"); err != nil {
		t.Fatal(err)
	}
	if _, err := service.CompareAPI(id, "no-such-ref"); err == nil {
		t.Fatal("un ref inesistente è un errore")
	}

	report, err := service.InspectBinary(id, "")
	if err != nil {
		t.Fatal(err)
	}
	if report.Size == 0 || report.Path != "." {
		t.Fatalf("report del binario: %+v", report.Path)
	}
	comparison, err := service.CompareBinary(id, ".", "HEAD")
	if err != nil {
		t.Fatal(err)
	}
	if comparison.Base != "HEAD" || comparison.HeadSize == 0 || comparison.BaseSize == 0 {
		t.Fatalf("confronto binari: %+v", comparison)
	}
	if _, err := service.InspectBinary(id, "../outside"); err == nil {
		t.Fatal("un target fuori dal progetto è un errore")
	}
}

func TestInspectBinaryRequiresTrust(t *testing.T) {
	root := t.TempDir()
	writeProjectFiles(t, root, sweepGoFiles)
	service, id := openSweepSession(t, root, false)
	if _, err := service.InspectBinary(id, "."); err == nil || !strings.Contains(err.Error(), "trust") {
		t.Fatalf("senza fiducia non si compila: %v", err)
	}
	if _, err := service.InspectBinary("missing", "."); err == nil {
		t.Fatal("sessione sconosciuta")
	}
	if _, err := service.CompareBinary("missing", ".", "HEAD"); err == nil {
		t.Fatal("sessione sconosciuta")
	}
}

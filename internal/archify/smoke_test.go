package archify

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// TestSmokeAnalyze prova la pipeline reale (download della release pinnata, analisi di una
// repo di prova, lettura del workbench). Gira solo con ARCHIFY_SMOKE=1: scarica dalla rete
// e installa in ~/.adomnia/archify, quindi non fa parte della suite normale.
func TestSmokeAnalyze(t *testing.T) {
	if os.Getenv("ARCHIFY_SMOKE") != "1" {
		t.Skip("set ARCHIFY_SMOKE=1 to run the real download + analysis pipeline")
	}
	ctx := context.Background()

	status, err := Install(ctx)
	if err != nil {
		t.Fatalf("install: %v", err)
	}
	if !status.Installed || !status.Managed || !status.Current {
		t.Fatalf("unexpected status after install: %+v", status)
	}
	t.Logf("installed at %s (node %s)", status.PackageDir, status.NodeVersion)

	repo := t.TempDir()
	if err := os.MkdirAll(filepath.Join(repo, "src"), 0o755); err != nil {
		t.Fatal(err)
	}
	files := map[string]string{
		"src/index.ts": "import { db } from './db'\nimport { cache } from './cache'\n\nexport function handler(id: string) {\n  const hit = cache.get(id)\n  if (hit) return hit\n  const row = db.query(id)\n  cache.set(id, row)\n  return row\n}\n",
		"src/db.ts":    "export const db = {\n  query(id: string) { return { id, name: 'row' } },\n}\n",
		"src/cache.ts": "const store = new Map<string, unknown>()\nexport const cache = {\n  get(id: string) { return store.get(id) },\n  set(id: string, v: unknown) { store.set(id, v) },\n}\n",
		"package.json": "{ \"name\": \"archify-smoke\", \"version\": \"1.0.0\" }\n",
	}
	for name, content := range files {
		if err := os.WriteFile(filepath.Join(repo, filepath.FromSlash(name)), []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
	}

	out := filepath.Join(repo, ".adomnia", "archify")
	result, err := Analyze(ctx, repo, out)
	if err != nil {
		t.Fatalf("analyze: %v", err)
	}
	t.Logf("analysis: %+v", result)
	if result.Status != "ok" {
		t.Fatalf("unexpected status: %s", result.Status)
	}
	if result.Summary.Files != 3 {
		t.Errorf("expected 3 analyzed files, got %d", result.Summary.Files)
	}
	if result.Summary.Language != "ts" {
		t.Errorf("expected ts language, got %q", result.Summary.Language)
	}

	html, err := ResultHTML(out)
	if err != nil {
		t.Fatalf("result html: %v", err)
	}
	if !strings.Contains(html, "Code Analysis") || len(html) < 10000 {
		t.Errorf("the workbench HTML looks wrong (%d bytes)", len(html))
	}
	t.Logf("workbench HTML: %d bytes at %s", len(html), result.HTMLPath)
}

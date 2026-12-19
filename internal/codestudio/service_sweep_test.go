package codestudio

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/Andrea-Cavallo/adOmnia/internal/git"
	"github.com/Andrea-Cavallo/adOmnia/internal/storage"
)

func TestServiceFileAccessors(t *testing.T) {
	root := t.TempDir()
	writeProjectFiles(t, root, map[string]string{
		"go.mod":          "module example.test/files\n",
		".editorconfig":   "root = true\n",
		"logo.png":        "\x89PNG\r\n\x1a\nfake",
		"binary.txt":      "a\x00b",
		"Ä.txt":           "x",
		"docs/readme.txt": "hello",
	})
	service, id := openSweepSession(t, root, false)

	entries, err := service.ListDirectory(id, "", false)
	if err != nil || len(entries) == 0 {
		t.Fatalf("elenco della radice: %v %v", entries, err)
	}
	if _, err := service.ListDirectory("missing", "", false); err == nil {
		t.Fatal("sessione sconosciuta")
	}

	dataURL, err := service.ReadFileDataURL(id, "logo.png")
	if err != nil || !strings.HasPrefix(dataURL, "data:image/png;base64,") {
		t.Fatalf("data URL: %q %v", dataURL, err)
	}
	for _, bad := range []string{"docs/readme.txt", "missing.png", "../outside.png"} {
		if _, err := service.ReadFileDataURL(id, bad); err == nil {
			t.Errorf("%s: deve essere rifiutato", bad)
		}
	}
	if _, err := service.ReadFileDataURL("missing", "logo.png"); err == nil {
		t.Fatal("sessione sconosciuta")
	}

	text, err := service.ReadTextFile(id, ".editorconfig")
	if err != nil || text != "root = true\n" {
		t.Fatalf("testo: %q %v", text, err)
	}
	for _, bad := range []string{"binary.txt", "docs", "missing", "../x"} {
		if _, err := service.ReadTextFile(id, bad); err == nil {
			t.Errorf("%s: deve essere rifiutato", bad)
		}
	}
	if _, err := service.ReadTextFile("missing", ".editorconfig"); err == nil {
		t.Fatal("sessione sconosciuta")
	}
	big := strings.Repeat("a", 300<<10)
	writeProjectFiles(t, root, map[string]string{"big.txt": big})
	if _, err := service.ReadTextFile(id, "big.txt"); err == nil {
		t.Fatal("un file oltre il limite è rifiutato")
	}
}

func TestServiceFileOperations(t *testing.T) {
	root := t.TempDir()
	writeProjectFiles(t, root, map[string]string{"a.txt": "alpha", "dir/b.txt": "beta"})
	service, id := openSweepSession(t, root, false)

	if err := service.CreateFiles(id, []NewFile{{RelativePath: "new/one.txt", Content: "1"}}); err != nil {
		t.Fatal(err)
	}
	if data, err := os.ReadFile(filepath.Join(root, "new", "one.txt")); err != nil || string(data) != "1" {
		t.Fatalf("file creato: %q %v", data, err)
	}
	if err := service.CreateFiles(id, []NewFile{{RelativePath: "a.txt", Content: "x"}}); err == nil {
		t.Fatal("un file esistente non viene sovrascritto")
	}
	if err := service.CreateDirectory(id, "made/deep"); err != nil {
		t.Fatal(err)
	}
	if info, err := os.Stat(filepath.Join(root, "made", "deep")); err != nil || !info.IsDir() {
		t.Fatalf("cartella creata: %v", err)
	}
	if err := service.CreateDirectory(id, "../escape"); err == nil {
		t.Fatal("una cartella fuori dal progetto è rifiutata")
	}
	if err := service.DuplicatePath(id, "a.txt", "a-copy.txt"); err != nil {
		t.Fatal(err)
	}
	if err := service.DuplicatePath(id, "dir", "dir-copy"); err != nil {
		t.Fatal(err)
	}
	if data, err := os.ReadFile(filepath.Join(root, "dir-copy", "b.txt")); err != nil || string(data) != "beta" {
		t.Fatalf("cartella duplicata: %q %v", data, err)
	}
	if err := service.DuplicatePath(id, "a.txt", "a-copy.txt"); err == nil {
		t.Fatal("la destinazione esistente è rifiutata")
	}
	if err := service.DuplicatePath(id, "missing.txt", "x.txt"); err == nil {
		t.Fatal("la sorgente mancante è un errore")
	}
	if err := service.MovePath(id, "a-copy.txt", "dir/a-moved.txt"); err != nil {
		t.Fatal(err)
	}
	if err := service.MovePath(id, "missing.txt", "x.txt"); err == nil {
		t.Fatal("spostare un file mancante è un errore")
	}
	if err := service.RevealPath(id, "missing.txt"); err == nil {
		t.Fatal("mostrare un file mancante è un errore")
	}
	for name, call := range map[string]func() error{
		"create":    func() error { return service.CreateFiles("missing", nil) },
		"directory": func() error { return service.CreateDirectory("missing", "x") },
		"duplicate": func() error { return service.DuplicatePath("missing", "a", "b") },
		"move":      func() error { return service.MovePath("missing", "a", "b") },
		"reveal":    func() error { return service.RevealPath("missing", "") },
		"delete":    func() error { return service.DeletePath("missing", "a") },
	} {
		if err := call(); err == nil {
			t.Errorf("%s: sessione sconosciuta", name)
		}
	}

	if err := service.ConfigureHistoryStore(nil); err == nil {
		t.Fatal("uno store nil è rifiutato")
	}
	if err := service.ConfigureHistoryStore(&memoryStore{}); err != nil {
		t.Fatal(err)
	}
	if err := service.DeletePath(id, "dir/a-moved.txt"); err != nil {
		t.Fatal(err)
	}
	revisions, err := service.ListLocalHistory(id, "dir/a-moved.txt")
	if err != nil || len(revisions) != 1 {
		t.Fatalf("il file eliminato resta nella local history: %v %v", revisions, err)
	}
	content, err := service.LocalHistoryContent(id, "dir/a-moved.txt", revisions[0].ID)
	if err != nil || content != "alpha" {
		t.Fatalf("contenuto storico: %q %v", content, err)
	}

	status, err := service.WatcherStatus(id)
	if err != nil {
		t.Fatal(err)
	}
	_ = status
	if _, err := service.WatcherStatus("missing"); err == nil {
		t.Fatal("sessione sconosciuta")
	}
}

func TestServiceToolchainSettingsWithoutNetwork(t *testing.T) {
	service, id := openSweepSession(t, t.TempDir(), false)
	if _, err := service.ToolchainSettings(id); err != nil {
		t.Fatal(err)
	}
	if _, err := service.ToolchainSettings("missing"); err == nil {
		t.Fatal("sessione sconosciuta")
	}
	if err := service.UseGlobalToolchain(id); err != nil {
		t.Fatal(err)
	}
	if err := service.UseGlobalToolchain("missing"); err == nil {
		t.Fatal("sessione sconosciuta")
	}
	if err := service.ConfigureGlobalToolchain(ToolchainConfiguration{GoBinary: filepath.Join(t.TempDir(), "no-go")}); err == nil {
		t.Fatal("un binario inesistente è rifiutato")
	}
	if _, err := service.ListInstalledToolchains(id); err == nil {
		t.Fatal("senza archivio configurato non ci sono toolchain gestite")
	}
	if err := service.ConfigureToolchainStorage(filepath.Join(t.TempDir(), "toolchains")); err != nil {
		t.Fatal(err)
	}
	if installed, err := service.ListInstalledToolchains(id); err != nil || len(installed) != 0 {
		t.Fatalf("archivio vuoto: %v %v", installed, err)
	}
	if _, err := service.ListInstalledToolchains("missing"); err == nil {
		t.Fatal("sessione sconosciuta")
	}
	if _, err := service.ListToolchainReleases(id); err == nil {
		t.Fatal("senza fiducia non si va in rete")
	}
	if _, err := service.ListToolchainReleases("missing"); err == nil {
		t.Fatal("sessione sconosciuta")
	}
	if _, err := service.InstallToolchain(InstallToolchainRequest{SessionID: id, Version: "go1.0"}); err == nil {
		t.Fatal("senza fiducia non si installa")
	}
	if _, err := service.InstallToolchain(InstallToolchainRequest{SessionID: "missing"}); err == nil {
		t.Fatal("sessione sconosciuta")
	}
	if err := service.CancelToolchainInstall("no-such-install"); err == nil {
		t.Fatal("un'installazione sconosciuta è un errore")
	}
	if err := service.SelectInstalledToolchain(id, "go0.0.0"); err == nil {
		t.Fatal("una versione non installata è un errore")
	}
	if err := service.RemoveInstalledToolchain("go0.0.0", true); err == nil {
		t.Fatal("una versione non installata non si rimuove")
	}
}

func TestServiceGetRunSchema(t *testing.T) {
	service := NewService(&memoryStore{}, nil)
	t.Cleanup(service.Shutdown)
	if schema := service.GetRunSchema("no-such-language", "run"); schema.Language != "no-such-language" || len(schema.Fields) != 0 {
		t.Fatalf("un linguaggio sconosciuto ha uno schema vuoto: %+v", schema)
	}
	if schema := service.GetRunSchema("", "run"); schema.Language == "" {
		t.Fatalf("senza linguaggio vale Go: %+v", schema)
	}
	if schema := service.GetRunSchema("python", "script"); schema.Language != "python" {
		t.Fatalf("schema python: %+v", schema)
	}
}

func TestServiceRunConfigurationLifecycle(t *testing.T) {
	requireGo(t)
	root := t.TempDir()
	writeProjectFiles(t, root, map[string]string{"go.mod": "module example.test/cfg\n\ngo 1.22\n", "main.go": "package main\n\nfunc main() {}\n"})
	events := make(chan EventEnvelope, 512)
	service := NewService(&memoryStore{}, func(event EventEnvelope) {
		select {
		case events <- event:
		default:
		}
	})
	t.Cleanup(service.Shutdown)
	session, err := service.OpenProject(root)
	if err != nil {
		t.Fatal(err)
	}
	id := string(session.ID)
	if _, err := service.SetToolAuthorization(id, true); err != nil {
		t.Fatal(err)
	}
	first, err := service.SaveRunConfiguration(id, RunConfiguration{Name: "app", Kind: RunKindPackage, Target: ".", Environment: []EnvironmentEntry{{Key: "TOKEN", Value: "s", Secret: true}, {Key: "MODE", Value: "dev"}}})
	if err != nil {
		t.Fatal(err)
	}
	copied, err := service.DuplicateRunConfiguration(id, first.ID)
	if err != nil || copied.ID == first.ID {
		t.Fatalf("copia: %+v %v", copied, err)
	}
	renamed, err := service.RenameRunConfiguration(id, copied.ID, "app (copy)")
	if err != nil || renamed.Name != "app (copy)" {
		t.Fatalf("rinomina: %+v %v", renamed, err)
	}
	ordered, err := service.ReorderRunConfigurations(id, []string{copied.ID, first.ID})
	if err != nil || len(ordered) != 2 || ordered[0].ID != copied.ID {
		t.Fatalf("riordino: %+v %v", ordered, err)
	}
	if _, err := service.ReorderRunConfigurations(id, []string{first.ID}); err == nil {
		t.Fatal("un riordino incompleto è rifiutato")
	}
	if err := service.DeleteRunConfiguration(id, copied.ID); err != nil {
		t.Fatal(err)
	}
	if err := service.DeleteRunConfiguration(id, copied.ID); err == nil {
		t.Fatal("una configurazione già eliminata è un errore")
	}
	for name, call := range map[string]func() error{
		"duplicate": func() error { _, err := service.DuplicateRunConfiguration("missing", "x"); return err },
		"dupUnknown": func() error {
			_, err := service.DuplicateRunConfiguration(id, "x")
			return err
		},
		"rename":  func() error { _, err := service.RenameRunConfiguration("missing", "x", "y"); return err },
		"renUnk":  func() error { _, err := service.RenameRunConfiguration(id, "x", "y"); return err },
		"reorder": func() error { _, err := service.ReorderRunConfigurations("missing", nil); return err },
		"delete":  func() error { return service.DeleteRunConfiguration("missing", "x") },
		"build":   func() error { _, err := service.StartConfiguredBuild("missing", "x"); return err },
		"buildUn": func() error { _, err := service.StartConfiguredBuild(id, "x"); return err },
		"restart": func() error { _, err := service.RestartRun("no-such-run"); return err },
	} {
		if err := call(); err == nil {
			t.Errorf("%s: deve fallire", name)
		}
	}

	build, err := service.StartConfiguredBuild(id, first.ID)
	if err != nil {
		t.Fatal(err)
	}
	waitServiceEvent(t, events, func(event EventEnvelope) bool {
		return event.Type == "run.finished" && event.ResourceID == string(build.ID)
	})

	test, err := service.SaveRunConfiguration(id, RunConfiguration{Name: "tests", Kind: RunKindTest, Target: "."})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := service.StartConfiguredBuild(id, test.ID); err == nil {
		t.Fatal("la build vale solo per package e build")
	}

	started, err := service.StartRun(RunRequest{SessionID: SessionID(id), Kind: "run", Target: "."})
	if err != nil {
		t.Fatal(err)
	}
	restarted, err := service.RestartRun(string(started.ID))
	if err != nil {
		t.Fatal(err)
	}
	waitServiceEvent(t, events, func(event EventEnvelope) bool {
		return event.Type == "run.finished" && event.ResourceID == string(restarted.ID)
	})
}

func TestServiceRuntimeSnapshots(t *testing.T) {
	service, id := openSweepSession(t, t.TempDir(), false)
	files, err := service.ListRuntimeSnapshots(id)
	if err != nil || len(files) != 0 {
		t.Fatalf("nessuno snapshot all'inizio: %v %v", files, err)
	}
	if _, err := service.SaveRuntimeSnapshot(id, "x", "{not json"); err == nil {
		t.Fatal("JSON non valido")
	}
	name, err := service.SaveRuntimeSnapshot(id, "Before Deploy!", `{"goroutines":3}`)
	if err != nil || !strings.HasSuffix(name, "-before-deploy.json") {
		t.Fatalf("nome: %q %v", name, err)
	}
	long, err := service.SaveRuntimeSnapshot(id, strings.Repeat("a", 60), `{}`)
	if err != nil || len(long) > 80 {
		t.Fatalf("lo slug viene accorciato: %q %v", long, err)
	}
	files, err = service.ListRuntimeSnapshots(id)
	if err != nil || len(files) != 2 {
		t.Fatalf("due snapshot: %v %v", files, err)
	}
	content, err := service.LoadRuntimeSnapshot(id, name)
	if err != nil || content != `{"goroutines":3}` {
		t.Fatalf("contenuto: %q %v", content, err)
	}
	if _, err := service.LoadRuntimeSnapshot(id, "../x.json"); err == nil {
		t.Fatal("nome non valido")
	}
	if _, err := service.SaveRuntimeSnapshot("missing", "x", "{}"); err == nil {
		t.Fatal("sessione sconosciuta")
	}
	if _, err := service.ListRuntimeSnapshots("missing"); err == nil {
		t.Fatal("sessione sconosciuta")
	}
	if _, err := service.LoadRuntimeSnapshot("missing", "a.json"); err == nil {
		t.Fatal("sessione sconosciuta")
	}
}

func TestServiceComparePaths(t *testing.T) {
	root := t.TempDir()
	writeProjectFiles(t, root, map[string]string{
		"left/a.txt": "one", "left/b.txt": "same", "left/only.txt": "l",
		"right/a.txt": "two", "right/b.txt": "same", "right/extra.txt": "r",
		"bin.dat": "a\x00b", "plain.txt": "text",
	})
	service, id := openSweepSession(t, root, false)

	trees, err := service.ComparePaths(id, "left", "right")
	if err != nil || trees.Kind != "directory" {
		t.Fatalf("confronto cartelle: %+v %v", trees, err)
	}
	statuses := map[string]string{}
	for _, difference := range trees.Differences {
		statuses[difference.RelativePath] = difference.Status
	}
	want := map[string]string{"a.txt": "modified", "only.txt": "only-left", "extra.txt": "only-right"}
	for path, status := range want {
		if statuses[path] != status {
			t.Errorf("%s: %q, want %q", path, statuses[path], status)
		}
	}
	if _, ok := statuses["b.txt"]; ok {
		t.Error("i file identici non sono differenze")
	}

	files, err := service.ComparePaths(id, "left/a.txt", "right/a.txt")
	if err != nil || files.Kind != "file" || files.LeftContent != "one" || files.RightContent != "two" {
		t.Fatalf("confronto file: %+v %v", files, err)
	}
	for name, pair := range map[string][2]string{
		"misto":    {"left", "plain.txt"},
		"binario":  {"plain.txt", "bin.dat"},
		"binarioL": {"bin.dat", "plain.txt"},
		"mancante": {"missing.txt", "plain.txt"},
		"mancR":    {"plain.txt", "missing.txt"},
		"fuori":    {"../x", "plain.txt"},
		"fuoriR":   {"plain.txt", "../x"},
	} {
		if _, err := service.ComparePaths(id, pair[0], pair[1]); err == nil {
			t.Errorf("%s: deve fallire", name)
		}
	}
	if whole, err := service.ComparePaths(id, ".", "."); err != nil || len(whole.Differences) != 0 {
		t.Fatalf("la radice confrontata con sé stessa: %+v %v", whole, err)
	}
	if _, err := service.ComparePaths("missing", "a", "b"); err == nil {
		t.Fatal("sessione sconosciuta")
	}
}

func TestCompareFoldedUnicodeOrdersCaseInsensitively(t *testing.T) {
	cases := []struct {
		left, right string
		want        int
	}{
		{"Ärger", "ärger", 0},
		{"Äa", "äb", -1},
		{"äb", "Äa", 1},
		{"é", "éa", -1},
		{"éa", "é", 1},
		{"abc", "ABÇ", -1},
	}
	for _, tc := range cases {
		if got := compareFolded(tc.left, tc.right); got != tc.want {
			t.Errorf("compareFolded(%q, %q) = %d, want %d", tc.left, tc.right, got, tc.want)
		}
	}
}

func TestBoltStoresRoundTrip(t *testing.T) {
	// Senza database aperto: letture vuote, scritture rifiutate.
	storage.Close()
	if data, err := StateBoltStore.Load(); err != nil || data != nil {
		t.Fatalf("senza store: %q %v", data, err)
	}
	if err := StateBoltStore.Save([]byte("x")); err == nil {
		t.Fatal("senza store la scrittura è un errore")
	}
	if views, err := StateBoltStore.LoadSessionViews(); err != nil || views != nil {
		t.Fatalf("senza store: %v %v", views, err)
	}
	if err := StateBoltStore.DeleteSessionView("s"); err != nil {
		t.Fatal(err)
	}
	if workspaces, err := RecoveryBoltStore.LoadWorkspaces(); err != nil || workspaces != nil {
		t.Fatalf("senza store: %v %v", workspaces, err)
	}

	if err := storage.Open(t.TempDir()); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(storage.Close)
	if err := StateBoltStore.Save([]byte(`{"a":1}`)); err != nil {
		t.Fatal(err)
	}
	if data, err := StateBoltStore.Load(); err != nil || string(data) != `{"a":1}` {
		t.Fatalf("stato: %q %v", data, err)
	}
	if err := StateBoltStore.SaveSessionView("s1", []byte("view")); err != nil {
		t.Fatal(err)
	}
	views, err := StateBoltStore.LoadSessionViews()
	if err != nil || string(views["s1"]) != "view" {
		t.Fatalf("viste: %v %v", views, err)
	}
	if err := StateBoltStore.DeleteSessionView("s1"); err != nil {
		t.Fatal(err)
	}
	if views, _ := StateBoltStore.LoadSessionViews(); len(views) != 0 {
		t.Fatalf("la vista eliminata non torna: %v", views)
	}
	if err := RecoveryBoltStore.SaveWorkspace("w1", []byte("buffers")); err != nil {
		t.Fatal(err)
	}
	workspaces, err := RecoveryBoltStore.LoadWorkspaces()
	if err != nil || string(workspaces["w1"]) != "buffers" {
		t.Fatalf("workspace: %v %v", workspaces, err)
	}
	if err := RecoveryBoltStore.SaveWorkspace("w1", nil); err != nil {
		t.Fatal(err)
	}
	if workspaces, _ := RecoveryBoltStore.LoadWorkspaces(); len(workspaces) != 0 {
		t.Fatalf("un workspace vuoto viene eliminato: %v", workspaces)
	}
}

func TestServiceVCSLineHistoryPatchAndRemote(t *testing.T) {
	root := sweepRepo(t, map[string]string{"main.go": "package main\n\nfunc main() {}\n"})
	writeProjectFiles(t, root, map[string]string{"main.go": "package main\n\nfunc main() {\n\tprintln(1)\n}\n"})
	service, id := openSweepSession(t, root, true)

	history, err := service.VCSLineHistory(id, "main.go", 1, 1)
	if err != nil || len(history) != 1 {
		t.Fatalf("storia della riga: %v %v", history, err)
	}
	if _, err := service.VCSLineHistory(id, "../x.go", 1, 1); err == nil {
		t.Fatal("un file fuori dal progetto è rifiutato")
	}
	lines, err := service.VCSPatchLines(id, "HEAD")
	if err != nil || len(lines["main.go"]) == 0 {
		t.Fatalf("righe cambiate: %v %v", lines, err)
	}
	if _, err := service.VCSPatchLines("missing", "HEAD"); err == nil {
		t.Fatal("sessione sconosciuta")
	}

	// Senza remote origin pull e push falliscono in modo pulito.
	if err := service.VCSPush(id); err == nil {
		t.Fatal("push senza origin")
	}
	if err := service.VCSPull(id); err == nil {
		t.Fatal("pull senza origin")
	}
	if err := service.VCSPush("missing"); err == nil {
		t.Fatal("sessione sconosciuta")
	}
	if err := service.VCSPull("missing"); err == nil {
		t.Fatal("sessione sconosciuta")
	}

	remote := filepath.Join(t.TempDir(), "remote.git")
	if out, err := exec.Command("git", "init", "--bare", remote).CombinedOutput(); err != nil {
		t.Fatalf("%v: %s", err, out)
	}
	if out, err := exec.Command("git", "-C", root, "remote", "add", "origin", remote).CombinedOutput(); err != nil {
		t.Fatalf("%v: %s", err, out)
	}
	if _, err := git.CommitAll(root, "second"); err != nil {
		t.Fatal(err)
	}
	if err := service.VCSPush(id); err != nil {
		t.Fatal(err)
	}
	if err := service.VCSPull(id); err != nil {
		t.Fatal(err)
	}
}

func TestServiceRefreshRestoredUnits(t *testing.T) {
	root := t.TempDir()
	service, id := openSweepSession(t, root, false)
	sessions, err := service.ListSessions()
	if err != nil {
		t.Fatal(err)
	}
	ids := sessionIDs(sessions)
	if len(ids) != 1 || string(ids[0]) != id {
		t.Fatalf("id delle sessioni: %v", ids)
	}
	writeProjectFiles(t, root, map[string]string{"go.mod": "module example.test/late\n"})
	previous := restoredDetectionDelay
	restoredDetectionDelay = 0
	t.Cleanup(func() { restoredDetectionDelay = previous })
	done := make(chan struct{})
	go func() {
		service.refreshRestoredUnits(ids)
		close(done)
	}()
	select {
	case <-done:
	case <-time.After(30 * time.Second):
		t.Fatal("la nuova detection non termina")
	}
}

package java

import (
	"crypto/sha1"
	"encoding/hex"
	"fmt"
	"net/url"
	"os"
	"path"
	"path/filepath"
	"runtime"
	"slices"
	"strings"

	"github.com/Andrea-Cavallo/adOmnia/internal/eclipsepde"
	"github.com/Andrea-Cavallo/adOmnia/internal/ide/lsp"
)

// Eclipse JDT LS: scaricato (dopo conferma) nella cartella strumenti di adOmnia, mai nel progetto.
const (
	installTask = "install-java-language-server"
	// jdtlsMinJava è la versione minima del JDK che *esegue* JDT LS (non quella del progetto).
	jdtlsMinJava = 21
	// jdtlsURL è un rilascio fisso: lo snapshot "latest" cambia il Java richiesto senza preavviso
	// (a un certo punto pretendeva Java 25), un milestone no. Per aggiornarlo si cambia l'URL e si
	// ricontrolla jdtlsMinJava.
	jdtlsURL = "https://download.eclipse.org/jdtls/milestones/1.60.0/jdt-language-server-1.60.0-202606262232.tar.gz"
	jdtlsDir = "jdtls"
	// debugPluginURL è il Java Debug Server (plugin di JDT LS, Microsoft): senza, JDT LS funziona ma non si debugga.
	debugPluginName = "com.microsoft.java.debug.plugin-0.53.1.jar"
	debugPluginURL  = "https://repo1.maven.org/maven2/com/microsoft/java/com.microsoft.java.debug.plugin/0.53.1/" + debugPluginName
)

// lombokName/URL: l'agent Lombok fa vedere a JDT LS i metodi generati (@Slf4j, @Getter…): senza, ogni
// progetto con Lombok è pieno di errori finti. Va caricato come javaagent all'avvio del server.
const (
	lombokName = "lombok-1.18.42.jar"
	lombokURL  = "https://repo1.maven.org/maven2/org/projectlombok/lombok/1.18.42/" + lombokName
)

// SHA-256 dei tre artefatti scaricati: verificate prima dell'estrazione/esecuzione, così un mirror
// compromesso o una risposta alterata non diventa codice eseguito. Aggiornare insieme all'URL.
const (
	jdtlsSHA256       = "e94c303d8198f977930803582738771fd18c52c5492878410bf222b1aa81ef1d"
	debugPluginSHA256 = "4f4778d452a6a0665536f43ce4e32403a24be6593336b80dc85a322912859e24"
	lombokSHA256      = "3488a4e9994c26596baaceebee58cad36a50e3bdaec5be72b5834d3c3b560306"
)

// lombokAgent è il jar installato accanto a JDT LS ("" se manca).
func lombokAgent(home string) string {
	path := filepath.Join(home, "bundles", lombokName)
	if isFile(path) {
		return path
	}
	return ""
}

// jdtlsHome è la cartella in cui si estrae JDT LS.
func jdtlsHome(toolsRoot string) string { return filepath.Join(toolsRoot, jdtlsDir) }

// debugBundle è il percorso del plugin di debug installato accanto a JDT LS ("" se manca).
// Il nome pinnato vince sul glob: con più versioni in bundles/ il glob prenderebbe
// lessicograficamente la più vecchia.
func debugBundle(home string) string {
	matches, _ := filepath.Glob(filepath.Join(home, "bundles", "com.microsoft.java.debug.plugin-*.jar"))
	if len(matches) == 0 {
		return ""
	}
	pinned := filepath.Join(home, "bundles", debugPluginName)
	if slices.Contains(matches, pinned) {
		return pinned
	}
	return matches[0]
}

// launcherJar trova org.eclipse.equinox.launcher_*.jar: il nome porta la versione di Equinox.
func launcherJar(home string) string {
	matches, _ := filepath.Glob(filepath.Join(home, "plugins", "org.eclipse.equinox.launcher_*.jar"))
	if len(matches) == 0 {
		return ""
	}
	return matches[0]
}

// configDirectory è la cartella di configurazione di JDT LS per il sistema operativo.
func configDirectory(home string) string {
	name := "config_linux"
	switch runtime.GOOS {
	case "windows":
		name = "config_win"
	case "darwin":
		name = "config_mac"
	}
	if runtime.GOARCH == "arm64" && runtime.GOOS != "windows" {
		name += "_arm"
	}
	return filepath.Join(home, name)
}

// LocateServer implementa lsp.ServerProvider: JDT LS gestito da adOmnia più un JDK abbastanza
// recente per eseguirlo.
func (*Language) LocateServer(_, toolsRoot string) lsp.ServerInfo {
	info := lsp.ServerInfo{Language: ID, Name: "Eclipse JDT LS"}
	if toolsRoot == "" || launcherJar(jdtlsHome(toolsRoot)) == "" {
		info.Error = "Eclipse JDT LS is not installed: install it from the editor notice"
		return info
	}
	jdk := DetectJDK()
	switch {
	case debugBundle(jdtlsHome(toolsRoot)) == "" || lombokAgent(jdtlsHome(toolsRoot)) == "":
		info.Error = "Eclipse JDT LS needs to be updated to add Java debugging and Lombok support: install it again from the editor notice"
	case !jdk.Available:
		info.Error = jdk.Problem + ": Eclipse JDT LS needs a JDK to run"
	case jdk.Major < jdtlsMinJava:
		info.Error = fmt.Sprintf("Eclipse JDT LS needs Java %d or newer to run (found %s): install a newer JDK or point JAVA_HOME to it", jdtlsMinJava, jdk.Version)
	default:
		info.Available, info.Binary, info.Source = true, jdk.Binary, "managed"
	}
	return info
}

// ServerSpec implementa lsp.ServerProvider. Il workspace di JDT LS (-data) sta nella cartella
// strumenti, uno per progetto: JDT LS non deve scrivere nella cartella dell'utente.
func (l *Language) ServerSpec(root, toolsRoot string) (lsp.ServerSpec, error) {
	info := l.LocateServer(root, toolsRoot)
	if !info.Available {
		return lsp.ServerSpec{}, fmt.Errorf("%s", info.Error)
	}
	home := jdtlsHome(toolsRoot)
	data := filepath.Join(toolsRoot, "jdtls-data", workspaceKey(root))
	if err := os.MkdirAll(data, 0o755); err != nil {
		return lsp.ServerSpec{}, fmt.Errorf("could not prepare the JDT LS workspace: %w", err)
	}
	// A PDE workspace is mirrored for JDT LS: plain Java projects linking the real sources, with the
	// target bundles on the classpath. Regenerated at every start, so a changed manifest is read again.
	var serverRoot string
	switch {
	case eclipsepde.HasBundles(root):
		serverRoot = filepath.Join(toolsRoot, "jdtls-pde", workspaceKey(root))
		if _, err := eclipsepde.WriteShadowWorkspace(root, serverRoot); err != nil {
			return lsp.ServerSpec{}, fmt.Errorf("could not prepare the PDE workspace for JDT LS: %w", err)
		}
	case HasEclipseWebProjects(root):
		// Eclipse WTP projects (Kepler Dynamic Web, EJB, EAR): the server runtime and Web App Libraries
		// containers become jars in a shadow workspace, so javax.servlet resolves.
		serverRoot = filepath.Join(toolsRoot, "jdtls-wtp", workspaceKey(root))
		if _, err := WriteEclipseShadowWorkspace(root, serverRoot, ""); err != nil {
			return lsp.ServerSpec{}, fmt.Errorf("could not prepare the Eclipse web projects for JDT LS: %w", err)
		}
	}
	debugger, err := loopbackDebugBundle(home, info.Binary)
	if err != nil {
		return lsp.ServerSpec{}, err
	}
	return lsp.ServerSpec{
		Language: ID, Name: info.Name, Binary: info.Binary, Root: serverRoot,
		Arguments: []string{
			"-Declipse.application=org.eclipse.jdt.ls.core.id1", "-Dosgi.bundles.defaultStartLevel=4",
			"-Declipse.product=org.eclipse.jdt.ls.core.product", "-Dlog.level=NONE", "-Xmx1G",
			"-javaagent:" + lombokAgent(home), "-Xbootclasspath/a:" + lombokAgent(home),
			"--add-modules=ALL-SYSTEM", "--add-opens", "java.base/java.util=ALL-UNNAMED", "--add-opens", "java.base/java.lang=ALL-UNNAMED",
			"-jar", launcherJar(home), "-configuration", configDirectory(home), "-data", data,
		},
		// Il Java Debug Server entra in JDT LS come bundle: così "vscode.java.startDebugSession" esiste.
		// classFileContentsSupport: senza, JDT LS non risponde con le classi di libreria (Ctrl+click su Map, String…);
		// l'host le legge con java/classFileContents (VirtualDocuments). `settings` come fa vscode-java:
		// i JDK installati (e il JDK del progetto) devono esserci già al primo import, non alla prima
		// workspace/configuration — altrimenti i moduli `release 25` dicono "release 25 is not found".
		InitializationOptions: map[string]any{
			"bundles":                    []string{debugger},
			"extendedClientCapabilities": map[string]any{"classFileContentsSupport": true},
			"settings":                   JDTSettingsFor(root),
		},
		Configuration:    func() any { return JDTSettingsFor(root) },
		WatchesFile:      watchesFile,
		VirtualDocuments: &lsp.VirtualDocuments{Method: "java/classFileContents", RelativePath: classFilePath},
		// Java 6/7 projects: JDT no longer compiles their level, its model is raised to 1.8 (legacylevel.go).
		DiagnosticsRepair:  legacyLevelRepair,
		FileOperations:     true,
		UncheckedRename:    true,
		SettleBeforeRename: true,
	}, nil
}

// workspaceKey è stabile per cartella: stesso progetto, stesso workspace JDT LS (indici già pronti).
func workspaceKey(root string) string {
	key := filepath.Clean(root)
	if runtime.GOOS == "windows" || runtime.GOOS == "darwin" {
		key = strings.ToLower(key)
	}
	sum := sha1.Sum([]byte(key)) // nosemgrep: go.lang.security.audit.crypto.use_of_weak_crypto.use-of-sha1 -- sha1 is a non-security identifier/fingerprint here
	return filepath.Base(key) + "-" + hex.EncodeToString(sum[:4])
}

// watchesFile: sorgenti e file di build che JDT LS deve rileggere quando cambiano su disco.
func watchesFile(path string) bool {
	switch filepath.Base(path) {
	case "pom.xml", "build.gradle", "build.gradle.kts", "settings.gradle", "settings.gradle.kts":
		return true
	}
	return strings.EqualFold(filepath.Ext(path), ".java")
}

// InstallPlan implementa lsp.ServerProvider. Il download è un solo comando visibile: curl e tar sono
// presenti in Windows 10+, macOS e Linux; i nomi di file sono relativi alla cartella di lavoro, così
// il comando non ha percorsi da quotare.
func (*Language) InstallPlan(toolsRoot string) (lsp.InstallPlan, error) {
	if toolsRoot == "" {
		return lsp.InstallPlan{}, fmt.Errorf("adOmnia tools folder not configured")
	}
	if jdk := DetectJDK(); !jdk.Available {
		return lsp.InstallPlan{}, fmt.Errorf("%s: install a JDK (%d+) first, then Eclipse JDT LS", jdk.Problem, jdtlsMinJava)
	}
	home := jdtlsHome(toolsRoot)
	chain := jdtlsInstallChain()
	executable, arguments := shellCommand(chain)
	return lsp.InstallPlan{
		Task: installTask, Title: "Install Eclipse JDT LS?", Label: "Installing JDT LS…",
		Note:       "Downloads Eclipse JDT LS 1.60.0 (about 50 MB) from download.eclipse.org the Java Debug Server (3 MB) and the Lombok agent (2 MB) from Maven Central into adOmnia's own tools folder, never into your project. The output appears in the Run console.",
		Command:    chain,
		Executable: executable, Arguments: arguments, Directory: home,
		// Un'installazione interrotta lascia file a metà: si riparte sempre da una cartella vuota.
		Prepare: func() error {
			if err := os.RemoveAll(home); err != nil {
				return err
			}
			return os.MkdirAll(home, 0o755)
		},
		Languages: []string{ID},
	}, nil
}

// shellCommand esegue una catena `a && b` con la shell del sistema.
func shellCommand(chain string) (string, []string) {
	if runtime.GOOS == "windows" {
		return "cmd", []string{"/c", chain}
	}
	return "sh", []string{"-c", chain}
}

// verifyChecksum restituisce il frammento di shell che fallisce se il file non ha il SHA-256 atteso.
func verifyChecksum(file, sum string) string {
	if runtime.GOOS == "windows" {
		return "certutil -hashfile " + file + " SHA256 | findstr /i " + sum + " >nul"
	}
	check := "sha256sum"
	if runtime.GOOS == "darwin" {
		check = "shasum -a 256"
	}
	return "echo '" + sum + "  " + file + "' | " + check + " -c -"
}

// jdtlsInstallChain scarica i tre artefatti e ne verifica il SHA-256 prima di estrarre/eseguire.
func jdtlsInstallChain() string {
	steps := []string{
		"curl -fL --retry 2 -o jdtls.tar.gz " + jdtlsURL,
		verifyChecksum("jdtls.tar.gz", jdtlsSHA256),
		"tar -xzf jdtls.tar.gz",
		removeCommand("jdtls.tar.gz"),
		"curl -fL --retry 2 --create-dirs -o bundles/" + debugPluginName + " " + debugPluginURL,
		verifyChecksum("bundles/"+debugPluginName, debugPluginSHA256),
		"curl -fL --retry 2 -o bundles/" + lombokName + " " + lombokURL,
		verifyChecksum("bundles/"+lombokName, lombokSHA256),
	}
	return strings.Join(steps, " && ")
}

func removeCommand(file string) string {
	if runtime.GOOS == "windows" {
		return "del " + file
	}
	return "rm " + file
}

// classFilePath mappa `jdt://contents/java.base/java.util/Map.class?...` (o `Map.java` con i sorgenti allegati) su `java.base/java/util/Map.java`:
// il file salvato ha l'estensione dei sorgenti, così l'editor lo riconosce come Java.
func classFilePath(uri string) string {
	parsed, err := url.Parse(uri)
	if err != nil {
		return ""
	}
	parts := strings.Split(strings.Trim(parsed.Path, "/"), "/")
	if len(parts) < 3 {
		return ""
	}
	last := parts[len(parts)-1]
	class := strings.TrimSuffix(last, path.Ext(last))
	return strings.Join([]string{parts[0], strings.ReplaceAll(parts[len(parts)-2], ".", "/"), class + ".java"}, "/")
}

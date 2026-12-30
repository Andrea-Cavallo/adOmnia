package remotessh

// languageToolMethods are the methods of the languages other than Go (P6): managed language servers, debuggers,
// tool installs and the choice of JDK, interpreter and toolchain. Everything runs on the server with its own
// tools; installs go under ~/.adomnia-server or, when the tool belongs to the project environment, into it.
// Each one can start a program of the server (`java -version` included), so each one needs a trusted folder.
var languageToolMethods = []string{
	// Managed language servers (P6.1): one generic path for every language that implements lsp.ServerProvider.
	"ProvidedLanguageServers", "StartProvidedLanguageServer", "StopProvidedLanguageServer",
	"ProvidedLanguageServerStatus", "PreviewServerInstall", "InstallProvidedLanguageServer",
	// Debuggers (P6.2): the adapter listens on the loopback of the server, for the helper alone, like Delve.
	"StartJavaDebug", "StartPythonDebug", "StartRustDebug", "StartWebDebug",
	// Installs (P6.3): always after the user confirmed the exact command, in the Run console.
	"PreviewDebuggerInstall", "InstallDebugger", "PreviewTestRunnerInstall", "InstallTestRunner",
	"PreviewRustDebuggerInstall", "InstallRustDebugger", "PreviewWebDebuggerInstall", "InstallWebDebugger",
	"PreviewJavaDecompilerInstall", "InstallJavaDecompiler", "DecompileJavaJar",
	"CreatePythonEnvironment", "InstallPythonDependencies", "InstallPythonTool", "InstallWebDependencies",
	"PreviewSystemToolInstall", "InstallSystemTool", "PreviewRustInstall", "InstallRust", "PreviewRustToolchainInstall", "InstallRustToolchain",
	"PreviewRustComponentInstall", "InstallRustComponent",
	// What the pickers and run forms of each language read, and the choice they save in the project.
	"JavaJDKs", "SetJavaJDK", "JavaMainClasses", "StartJavaMain", "JavaDependencyTree",
	"PythonInterpreters", "PythonUnitInterpreters", "PythonEnvironment", "SetPythonInterpreter", "PythonDependencies",
	"RustToolchains", "RustEnvironment", "SetRustToolchain", "RustDependencyTree",
	"SetRustLowResources", "CleanRustAnalyzerCache",
	"DetectWebProject",
	// External Libraries: what the project uses, read from the environment of the server.
	"JavaLibraries", "JavaLibrarySource", "PythonLibraries", "PythonLibrarySource", "NativeLibraries", "NativeLibrarySource",
	"BloodLibraries", "BloodLibrarySource",
}

var languageTools = func() map[string]bool {
	methods := make(map[string]bool, len(languageToolMethods))
	for _, name := range languageToolMethods {
		methods[name] = true
	}
	return methods
}()

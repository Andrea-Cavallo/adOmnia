package clilauncher

import (
	"errors"
	"path/filepath"

	"golang.org/x/sys/windows"
	"golang.org/x/sys/windows/registry"
)

// classesRoot is the per-user HKCU\Software\Classes: no administrator rights, and other accounts see nothing.
const classesRoot = `Software\Classes`

// progID is the file type Explorer lists under "Open with" for openWithExtensions.
const progID = "adOmnia.File"

// openWithExtensions are the text and source files Code Studio edits. Explorer shows adOmnia in their
// "Open with" submenu; the default app stays whatever the user chose. Every other file still gets
// "Open with adOmnia" in the right-click menu.
// ponytail: curated copy of the Code Studio language map (internal/codestudio/documents.go); extend both together.
var openWithExtensions = []string{
	".md", ".markdown", ".txt", ".log", ".csv", ".json", ".jsonc", ".yaml", ".yml", ".toml", ".ini", ".cfg", ".conf",
	".properties", ".env", ".xml", ".xsd", ".wsdl", ".html", ".htm", ".css", ".scss", ".less",
	".go", ".py", ".java", ".kt", ".kts", ".gradle", ".rs", ".js", ".mjs", ".cjs", ".jsx", ".ts", ".tsx", ".mts",
	".c", ".h", ".cpp", ".hpp", ".rb", ".php", ".lua", ".sql", ".proto", ".graphql", ".gql", ".http", ".rest",
	".sh", ".bash", ".zsh", ".ps1", ".psm1", ".tf", ".hcl", ".mmd", ".mermaid", ".mf", ".dockerfile", ".blood",
}

type registryValue struct{ key, name, value string }

// explorerEntries are the keys behind "Open with adOmnia": the right-click verb on every file, on folders and
// on the background of a folder (like Notepad++ and VS Code), plus the "Open with" entries of openWithExtensions.
func explorerEntries(root, executable string) []registryValue {
	openFile := `"` + executable + `" "%1"`
	openFolder := `"` + executable + `" "%V"`
	icon := `"` + executable + `",0`
	application := root + `\Applications\` + filepath.Base(executable)
	entries := []registryValue{
		{root + `\` + progID, "", "adOmnia file"},
		{root + `\` + progID + `\DefaultIcon`, "", icon},
		{root + `\` + progID + `\shell\open\command`, "", openFile},
		{application, "FriendlyAppName", "adOmnia"},
		{application + `\shell\open\command`, "", openFile},
	}
	for _, menu := range explorerMenus(root) {
		command := openFolder
		if menu == root+`\*\shell\adOmnia` {
			command = openFile
		}
		entries = append(entries,
			registryValue{menu, "", "Open with adOmnia"},
			registryValue{menu, "Icon", icon},
			registryValue{menu + `\command`, "", command})
	}
	for _, extension := range openWithExtensions {
		entries = append(entries,
			registryValue{root + `\` + extension + `\OpenWithProgids`, progID, ""},
			registryValue{application + `\SupportedTypes`, extension, ""})
	}
	return entries
}

func explorerMenus(root string) []string {
	return []string{root + `\*\shell\adOmnia`, root + `\Directory\shell\adOmnia`, root + `\Directory\Background\shell\adOmnia`}
}

// registerExplorer adds "Open with adOmnia" to File Explorer for executable. A later copy (installed or
// portable) takes the entries over, the way the last installed editor does.
func registerExplorer(root, executable string) error {
	for _, entry := range explorerEntries(root, executable) {
		key, _, err := registry.CreateKey(registry.CURRENT_USER, entry.key, registry.SET_VALUE)
		if err != nil {
			return err
		}
		err = errors.Join(key.SetStringValue(entry.name, entry.value), key.Close())
		if err != nil {
			return err
		}
	}
	notifyAssociationsChanged()
	return nil
}

// unregisterExplorer removes only what registerExplorer wrote: the keys named after adOmnia and its value in
// each OpenWithProgids, never the extension keys that other programs share.
func unregisterExplorer(root, executable string) error {
	trees := append(explorerMenus(root), root+`\`+progID, root+`\Applications\`+filepath.Base(executable))
	for _, tree := range trees {
		if err := deleteTree(tree); err != nil {
			return err
		}
	}
	for _, extension := range openWithExtensions {
		key, err := registry.OpenKey(registry.CURRENT_USER, root+`\`+extension+`\OpenWithProgids`, registry.SET_VALUE)
		if errors.Is(err, registry.ErrNotExist) {
			continue
		}
		if err != nil {
			return err
		}
		err = key.DeleteValue(progID)
		_ = key.Close() // nothing left to flush after the delete
		if err != nil && !errors.Is(err, registry.ErrNotExist) {
			return err
		}
	}
	notifyAssociationsChanged()
	return nil
}

// deleteTree deletes path and its subkeys; a missing key is already deleted.
func deleteTree(path string) error {
	key, err := registry.OpenKey(registry.CURRENT_USER, path, registry.ENUMERATE_SUB_KEYS)
	if errors.Is(err, registry.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	names, err := key.ReadSubKeyNames(-1)
	_ = key.Close() // read-only handle
	if err != nil {
		return err
	}
	for _, name := range names {
		if err := deleteTree(path + `\` + name); err != nil {
			return err
		}
	}
	return registry.DeleteKey(registry.CURRENT_USER, path)
}

// notifyAssociationsChanged makes Explorer reread the menus at once instead of after the next sign-in.
func notifyAssociationsChanged() {
	const shcneAssocChanged = 0x08000000
	// Best effort: the entries are written, a stale menu only lasts until Explorer refreshes on its own.
	_, _, _ = windows.NewLazySystemDLL("shell32.dll").NewProc("SHChangeNotify").Call(shcneAssocChanged, 0, 0, 0)
}

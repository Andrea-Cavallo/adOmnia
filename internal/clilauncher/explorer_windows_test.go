package clilauncher

import (
	"errors"
	"testing"

	"golang.org/x/sys/windows/registry"
)

func TestExplorerRegisterAndRemove(t *testing.T) {
	root := `Software\adOmniaTest-` + t.Name() + `\Classes`
	t.Cleanup(func() { _ = deleteTree(`Software\adOmniaTest-` + t.Name()) })
	executable := `C:\Tools\adOmnia\adomnia.exe`
	// Another program's entry in a shared OpenWithProgids must survive the removal.
	other, _, err := registry.CreateKey(registry.CURRENT_USER, root+`\.md\OpenWithProgids`, registry.SET_VALUE)
	if err != nil {
		t.Fatal(err)
	}
	if err := errors.Join(other.SetStringValue("Other.File", ""), other.Close()); err != nil {
		t.Fatal(err)
	}

	if err := registerExplorer(root, executable); err != nil {
		t.Fatal(err)
	}
	for key, want := range map[string]string{
		root + `\*\shell\adOmnia\command`:                    `"C:\Tools\adOmnia\adomnia.exe" "%1"`,
		root + `\Directory\Background\shell\adOmnia\command`: `"C:\Tools\adOmnia\adomnia.exe" "%V"`,
		root + `\adOmnia.File\shell\open\command`:            `"C:\Tools\adOmnia\adomnia.exe" "%1"`,
	} {
		if got := readValue(t, key, ""); got != want {
			t.Errorf("%s = %q, want %q", key, got, want)
		}
	}
	if !hasValue(root+`\.java\OpenWithProgids`, progID) {
		t.Error(".java does not list adOmnia under Open with")
	}

	if err := unregisterExplorer(root, executable); err != nil {
		t.Fatal(err)
	}
	if hasValue(root+`\*\shell\adOmnia`, "Icon") || hasValue(root+`\.md\OpenWithProgids`, progID) {
		t.Error("adOmnia entries left after removal")
	}
	if !hasValue(root+`\.md\OpenWithProgids`, "Other.File") {
		t.Error("removal deleted another program's Open with entry")
	}
}

func readValue(t *testing.T, path, name string) string {
	t.Helper()
	key, err := registry.OpenKey(registry.CURRENT_USER, path, registry.QUERY_VALUE)
	if err != nil {
		t.Fatalf("%s: %v", path, err)
	}
	defer func() { _ = key.Close() }()
	value, _, err := key.GetStringValue(name)
	if err != nil {
		t.Fatalf("%s: %v", path, err)
	}
	return value
}

func hasValue(path, name string) bool {
	key, err := registry.OpenKey(registry.CURRENT_USER, path, registry.QUERY_VALUE)
	if err != nil {
		return false
	}
	defer func() { _ = key.Close() }()
	_, _, err = key.GetStringValue(name)
	return err == nil
}

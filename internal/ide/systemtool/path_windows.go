//go:build windows

package systemtool

import (
	"os"
	"path/filepath"

	"golang.org/x/sys/windows/registry"
)

// systemPath is the PATH a new process would get (the machine folders, then the user's), then the
// install folders that are not there yet.
func systemPath() []string {
	var folders []string
	for _, source := range []struct {
		root registry.Key
		path string
	}{
		{registry.LOCAL_MACHINE, `SYSTEM\CurrentControlSet\Control\Session Manager\Environment`},
		{registry.CURRENT_USER, `Environment`},
	} {
		folders = append(folders, registryPath(source.root, source.path)...)
	}
	return append(folders, existingFolders(userFolders())...)
}

// userFolders are where per-user installers put their commands: Blood is found here even when its
// installer did not change the user PATH.
func userFolders() []string {
	local := os.Getenv("LOCALAPPDATA")
	if local == "" {
		return nil
	}
	return []string{filepath.Join(local, "Programs", "Blood", "bin")}
}

func registryPath(root registry.Key, path string) []string {
	key, err := registry.OpenKey(root, path, registry.QUERY_VALUE)
	if err != nil {
		return nil
	}
	defer func() { _ = key.Close() }() // read-only handle
	value, _, err := key.GetStringValue("Path")
	if err != nil {
		return nil
	}
	if expanded, err := registry.ExpandString(value); err == nil {
		value = expanded
	}
	return filepath.SplitList(value)
}

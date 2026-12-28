//go:build windows

package systemtool

import (
	"path/filepath"

	"golang.org/x/sys/windows/registry"
)

// systemPath is the PATH a new process would get: the machine folders, then the user's.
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
	return folders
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

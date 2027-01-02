package client

import (
	"strconv"

	"golang.org/x/sys/windows/registry"
)

// installedPuTTY reads the sessions of PuTTY from the registry. No key means no PuTTY.
func installedPuTTY() []Profile {
	const path = `Software\SimonTatham\PuTTY\Sessions`
	root, err := registry.OpenKey(registry.CURRENT_USER, path, registry.ENUMERATE_SUB_KEYS)
	if err != nil {
		return nil
	}
	defer func() { _ = root.Close() }() // read only
	names, _ := root.ReadSubKeyNames(-1)
	var found []Profile
	for _, name := range names {
		key, err := registry.OpenKey(registry.CURRENT_USER, path+`\`+name, registry.QUERY_VALUE)
		if err != nil {
			continue
		}
		settings := map[string]string{}
		for _, value := range []string{"HostName", "UserName", "Protocol"} {
			settings[value], _, _ = key.GetStringValue(value) // a missing value is empty
		}
		if port, _, err := key.GetIntegerValue("PortNumber"); err == nil {
			settings["PortNumber"] = strconv.FormatUint(port, 10)
		}
		_ = key.Close() // read only
		if p, ok := puttyProfile(name, settings); ok {
			found = append(found, p)
		}
	}
	return found
}

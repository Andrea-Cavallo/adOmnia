package plugins

import (
	"testing"
)

func TestStatusBarContributionValidation(t *testing.T) {
	cases := map[string]string{
		"undeclared action": `{"id":"p","runtime":"none","actions":[{"id":"a","name":"A"}],"contributes":{"statusBar":[{"id":"s","text":"Hi","action":"missing"}]}}`,
		"missing action":    `{"id":"p","runtime":"none","actions":[{"id":"a","name":"A"}],"contributes":{"statusBar":[{"id":"s","text":"Hi"}]}}`,
		"invalid id":        `{"id":"p","runtime":"none","actions":[{"id":"a","name":"A"}],"contributes":{"statusBar":[{"id":"bad id","text":"Hi","action":"a"}]}}`,
		"empty text":        `{"id":"p","runtime":"none","actions":[{"id":"a","name":"A"}],"contributes":{"statusBar":[{"id":"s","text":"","action":"a"}]}}`,
		"duplicate id":      `{"id":"p","runtime":"none","actions":[{"id":"a","name":"A"}],"contributes":{"statusBar":[{"id":"s","text":"x","action":"a"},{"id":"s","text":"y","action":"a"}]}}`,
	}
	manager, _ := newTestPluginManager(t)
	for name, manifest := range cases {
		if _, err := manager.InstallPlugin(manifest); err == nil {
			t.Errorf("%s: expected manifest rejection", name)
		}
	}
}

func TestStatusBarContributionListed(t *testing.T) {
	manager, _ := newTestPluginManager(t)
	dir := writePluginDir(t, map[string]string{
		"manifest.json": `{"id":"sb","name":"SB","runtime":"js","entryPoint":"main.js","actions":[{"id":"ping","name":"Ping"}],
			"contributes":{"statusBar":[{"id":"ping-item","text":"Ping","tooltip":"Run ping","action":"ping"}]}}`,
		"main.js": `export function ping() { return {ok: true}; }`,
	})
	if _, err := manager.InstallPluginDirectory(dir); err != nil {
		t.Fatal(err)
	}
	if err := manager.EnablePlugin("sb"); err != nil {
		t.Fatal(err)
	}
	var found *Contribution
	for _, c := range manager.GetContributions() {
		if c.Kind == "statusBar" {
			copy := c
			found = &copy
		}
	}
	if found == nil {
		t.Fatal("statusBar contribution not listed")
	}
	if found.ID != "ping-item" || found.Title != "Ping" || found.Action != "ping" || found.Tooltip != "Run ping" {
		t.Fatalf("statusBar contribution = %+v", found)
	}
}

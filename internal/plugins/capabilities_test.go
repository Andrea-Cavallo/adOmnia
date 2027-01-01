package plugins

import (
	"strings"
	"testing"
)

func TestHasCapability(t *testing.T) {
	cases := []struct {
		name     string
		granted  []string
		required string
		want     bool
	}{
		{"exact", []string{"project.read"}, "project.read", true},
		{"star", []string{"*"}, "anything.at.all", true},
		{"case insensitive", []string{"Project.Read"}, "project.read", true},
		{"missing", []string{"storage"}, "project.read", false},
		{"empty required", []string{"*"}, "", false},
		{"nil grants", nil, "project.read", false},
		{"fs subtree", []string{"fs.read:/data"}, "fs.read:/data/sub/file.txt", true},
		{"fs exact", []string{"fs.read:/data"}, "fs.read:/data", true},
		{"fs sibling not covered", []string{"fs.read:/data"}, "fs.read:/database/x", false},
		{"fs other scope", []string{"fs.read:/data"}, "fs.write:/data/x", false},
		{"net exact", []string{"net:example.com"}, "net:example.com", true},
		{"net wildcard subdomain", []string{"net:*.example.com"}, "net:api.example.com", true},
		{"net wildcard apex", []string{"net:*.example.com"}, "net:example.com", true},
		{"net wildcard other host", []string{"net:*.example.com"}, "net:other.com", false},
		{"net no wildcard no subdomain", []string{"net:example.com"}, "net:api.example.com", false},
	}
	for _, tc := range cases {
		if got := hasCapability(tc.granted, tc.required); got != tc.want {
			t.Errorf("%s: hasCapability(%v, %q) = %v, want %v", tc.name, tc.granted, tc.required, got, tc.want)
		}
	}
}

func TestCapabilityRisk(t *testing.T) {
	cases := map[string]string{
		"project.read":    "low",
		"editor.write":    "medium",
		"project.write":   "high",
		"fs.read:/data":   "high",
		"fs.write:/data":  "high",
		"net:example.com": "medium",
		"process:git":     "high",
		"clipboard.read":  "medium",
		"something.new":   "unknown",
		"":                "unknown",
	}
	for capability, want := range cases {
		if got := CapabilityRisk(capability); got != want {
			t.Errorf("CapabilityRisk(%q) = %q, want %q", capability, got, want)
		}
	}
}

func TestHasCapabilityBinding(t *testing.T) {
	manager, _ := newTestPluginManager(t)
	dir := writePluginDir(t, map[string]string{
		"manifest.json": `{"id":"caps","name":"Caps","runtime":"none","permissions":["project.read","fs.read:/data"]}`,
	})
	if _, err := manager.InstallPluginDirectory(dir); err != nil {
		t.Fatal(err)
	}
	if err := manager.EnablePlugin("caps"); err != nil {
		t.Fatal(err)
	}
	if !manager.HasCapability("caps", "project.read") {
		t.Error("granted capability denied")
	}
	if !manager.HasCapability("caps", "fs.read:/data/sub") {
		t.Error("subtree grant denied")
	}
	if manager.HasCapability("caps", "project.write") {
		t.Error("ungranted capability allowed")
	}
	if manager.HasCapability("unknown", "project.read") {
		t.Error("unknown plugin allowed")
	}
	if err := manager.DisablePlugin("caps"); err != nil {
		t.Fatal(err)
	}
	if manager.HasCapability("caps", "project.read") {
		t.Error("disabled plugin allowed")
	}
	if risk := manager.CapabilityRiskFor("fs.write:/x"); risk != "high" {
		t.Errorf("CapabilityRiskFor = %q", risk)
	}
	if !strings.Contains(manager.CapabilityRiskFor("net:example.com"), "medium") {
		t.Error("net risk not medium")
	}
}

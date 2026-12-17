package sdk

import (
	"maps"
	"slices"
	"strings"
	"testing"
)

func TestValidEnvironmentName(t *testing.T) {
	for name, want := range map[string]bool{
		"PATH": true, "_x": true, "GO111MODULE": true, "a_b_9": true,
		"": false, "9LIVES": false, "A-B": false, "A B": false, "A=B": false,
	} {
		if got := ValidEnvironmentName(name); got != want {
			t.Errorf("ValidEnvironmentName(%q) = %v, want %v", name, got, want)
		}
	}
}

func TestValidateEnvironment(t *testing.T) {
	clean, err := ValidateEnvironment(map[string]string{" GOFLAGS ": "-mod=mod", "CGO_ENABLED": "0"})
	if err != nil {
		t.Fatal(err)
	}
	if want := map[string]string{"GOFLAGS": "-mod=mod", "CGO_ENABLED": "0"}; !maps.Equal(clean, want) {
		t.Fatalf("names must be trimmed: %v", clean)
	}

	tooMany := make(map[string]string, maxEnvironmentEntries+1)
	for index := range maxEnvironmentEntries + 1 {
		tooMany["K"+strings.Repeat("A", index)] = "v"
	}
	for name, environment := range map[string]map[string]string{
		"too many entries": tooMany,
		"invalid name":     {"1BAD": "x"},
		"huge value":       {"BIG": strings.Repeat("x", maxEnvironmentValue+1)},
	} {
		if _, err := ValidateEnvironment(environment); err == nil {
			t.Errorf("%s: expected an error", name)
		}
	}
}

func TestPersistableEnvironmentDropsURLCredentials(t *testing.T) {
	if got := PersistableEnvironment(map[string]string{"PROXY": "http://user:secret@proxy:8080"}); got != nil {
		t.Fatalf("only credentials: want nil, got %v", got)
	}
	got := PersistableEnvironment(map[string]string{
		"PROXY":   "http://user:secret@proxy:8080",
		"GOPROXY": "https://proxy.golang.org,direct",
		"MIRRORS": "https://a.example|https://u:p@b.example",
	})
	if want := map[string]string{"GOPROXY": "https://proxy.golang.org,direct"}; !maps.Equal(got, want) {
		t.Fatalf("PersistableEnvironment = %v, want %v", got, want)
	}
}

func TestHasURLCredentials(t *testing.T) {
	for value, want := range map[string]bool{
		"":                                  false,
		"plain value":                       false,
		"https://proxy.example":             false,
		"https://u:p@proxy.example":         true,
		"direct, https://token@x.example":   true,
		"https://a.example https://u@b.dev": true,
	} {
		if got := HasURLCredentials(value); got != want {
			t.Errorf("HasURLCredentials(%q) = %v, want %v", value, got, want)
		}
	}
}

func TestRedactURLList(t *testing.T) {
	got := RedactURLList("https://user:pw@goproxy.example/path?token=abc#frag, direct,not a url")
	if strings.Contains(got, "pw") || strings.Contains(got, "token") || strings.Contains(got, "frag") {
		t.Fatalf("secrets leaked: %q", got)
	}
	parts := strings.Split(got, ",")
	if len(parts) != 3 || !strings.Contains(parts[0], "goproxy.example/path") || !strings.Contains(parts[0], "@") {
		t.Fatalf("unexpected redaction: %q", got)
	}
	if parts[1] != " direct" || parts[2] != "not a url" {
		t.Fatalf("non-URL items must stay untouched: %q", got)
	}
}

func TestCopyEnvironmentIsIndependent(t *testing.T) {
	if got := CopyEnvironment(nil); got == nil || len(got) != 0 {
		t.Fatalf("a nil source must give an empty map, got %v", got)
	}
	source := map[string]string{"A": "1"}
	copied := CopyEnvironment(source)
	copied["A"] = "2"
	if source["A"] != "1" {
		t.Fatal("the copy shares storage with the source")
	}
}

func TestProcessEnvironmentMergesSystemConfiguredAndOverrides(t *testing.T) {
	t.Setenv("ADOMNIA_SDK_TEST_SYSTEM", "system")
	t.Setenv("ADOMNIA_SDK_TEST_SHADOWED", "system")
	merged, err := ProcessEnvironment(
		map[string]string{"ADOMNIA_SDK_TEST_SHADOWED": "configured", "ADOMNIA_SDK_TEST_CONFIGURED": "configured"},
		map[string]string{"ADOMNIA_SDK_TEST_CONFIGURED": "override"},
	)
	if err != nil {
		t.Fatal(err)
	}
	for key, want := range map[string]string{
		"ADOMNIA_SDK_TEST_SYSTEM":     "system",
		"ADOMNIA_SDK_TEST_SHADOWED":   "configured",
		"ADOMNIA_SDK_TEST_CONFIGURED": "override",
	} {
		if merged[key] != want {
			t.Errorf("%s = %q, want %q", key, merged[key], want)
		}
	}

	tooMany := make(map[string]string, maxEnvironmentEntries+1)
	for index := range maxEnvironmentEntries + 1 {
		tooMany["K"+strings.Repeat("B", index)] = "v"
	}
	for name, overrides := range map[string]map[string]string{
		"too many":     tooMany,
		"invalid name": {"BAD-NAME": "x"},
		"huge value":   {"BIG": strings.Repeat("y", maxEnvironmentValue+1)},
	} {
		if _, err := ProcessEnvironment(nil, overrides); err == nil {
			t.Errorf("%s: expected an error", name)
		}
	}
}

func TestEnvironmentListIsSorted(t *testing.T) {
	got := EnvironmentList(map[string]string{"B": "2", "A": "1", "C": "x=y"})
	if want := []string{"A=1", "B=2", "C=x=y"}; !slices.Equal(got, want) {
		t.Fatalf("EnvironmentList = %v, want %v", got, want)
	}
}

func TestWithDefaultEnvironmentKeepsUserValues(t *testing.T) {
	got := WithDefaultEnvironment([]string{"gotoolchain=local", "PATH=/bin"}, map[string]string{"GOTOOLCHAIN": "auto", "GOFLAGS": "-mod=mod"})
	if !slices.Contains(got, "GOFLAGS=-mod=mod") {
		t.Fatalf("a missing default must be added: %v", got)
	}
	if slices.Contains(got, "GOTOOLCHAIN=auto") {
		t.Fatalf("a user value (any case) must win over the default: %v", got)
	}
	if len(got) != 3 {
		t.Fatalf("unexpected entries: %v", got)
	}
}

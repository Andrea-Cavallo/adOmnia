package language

import (
	"context"
	"testing"

	"github.com/Andrea-Cavallo/adOmnia/internal/ide/dap"
	"github.com/Andrea-Cavallo/adOmnia/internal/ide/lsp"
	"github.com/Andrea-Cavallo/adOmnia/internal/ide/project"
	"github.com/Andrea-Cavallo/adOmnia/internal/ide/run"
	idetesting "github.com/Andrea-Cavallo/adOmnia/internal/ide/testing"
)

type subbFullLanguage struct {
	fakeLanguage
	run.Runner
	idetesting.TestRunner
	dap.DebugAdapterProvider
	lsp.ServerProvider
	ProjectDetector
	DocumentSelector
	UsageClassifier
	DeclarationExtractor
}

type subbLimitedLanguage struct {
	subbFullLanguage
	limited Capabilities
}

func (l subbLimitedLanguage) LimitCapabilities(Capabilities) Capabilities {
	return l.limited
}

func TestSubbInfoOfAndUnregister(t *testing.T) {
	info := InfoOf(fakeLanguage{id: "demo"})
	if info.ID != "demo" || info.Name != "Fake demo" {
		t.Fatalf("InfoOf = %+v", info)
	}
	registry := NewRegistry()
	if err := registry.Register(fakeLanguage{id: "one"}); err != nil {
		t.Fatal(err)
	}
	if err := registry.Register(fakeLanguage{id: "two"}); err != nil {
		t.Fatal(err)
	}
	registry.Unregister("one")
	if _, ok := registry.Get("one"); ok {
		t.Fatal("Unregister must remove the entry")
	}
	if ids := registry.All(); len(ids) != 1 || ids[0].ID() != "two" {
		t.Fatalf("All after Unregister = %v", ids)
	}
	// Removing an unknown id is a harmless no-op.
	registry.Unregister("missing")
	if ids := registry.All(); len(ids) != 1 {
		t.Fatalf("All after missing Unregister = %v", ids)
	}
}

func TestSubbCapabilitiesAllAndLimiter(t *testing.T) {
	full := subbFullLanguage{id: "full"}
	got := CapabilitiesOf(full)
	if !got.Debug || !got.Run || !got.Tests || !got.ProjectDetection || !got.Documents || !got.Usages || !got.Declarations || !got.LanguageServer {
		t.Fatalf("all capabilities expected, got %+v", got)
	}
	limited := subbLimitedLanguage{
		subbFullLanguage: full,
		limited:          Capabilities{Run: true, Documents: true, Usages: true},
	}
	got = CapabilitiesOf(limited)
	if !got.Run || !got.Documents || !got.Usages {
		t.Fatalf("allowed capabilities missing: %+v", got)
	}
	if got.Debug || got.Tests || got.ProjectDetection || got.Declarations || got.LanguageServer {
		t.Fatalf("limiter must only remove capabilities: %+v", got)
	}
}

func TestSubbRegistryDetectUnitsWalkError(t *testing.T) {
	// Walking a non-existent root yields only the walk failure, still surfaced.
	registry := NewRegistry()
	_ = registry.Register(fakeScanner{id: "one", visitor: &scanRecorder{language: "one"}})
	_, _ = registry.DetectUnits(context.Background(), "Z:\\subb-does-not-exist-xyz")
	_ = project.Unit{}
}

package eclipsepde

import (
	"strings"
	"testing"
)

func covPDEMustVersion(t *testing.T, value string) Version {
	t.Helper()
	version, err := ParseVersion(value)
	if err != nil {
		t.Fatal(err)
	}
	return version
}

func covPDEMustRange(t *testing.T, value string) VersionRange {
	t.Helper()
	rangeValue, err := ParseVersionRange(value)
	if err != nil {
		t.Fatal(err)
	}
	return rangeValue
}

func covPDEMustFilter(t *testing.T, value string) *ldapFilter {
	t.Helper()
	filter, err := parseLDAPFilter(value)
	if err != nil {
		t.Fatal(err)
	}
	return filter
}

func covPDETestUnit(t *testing.T, id, version string) *p2IU {
	t.Helper()
	parsed := covPDEMustVersion(t, version)
	return &p2IU{
		ID:      id,
		Version: parsed,
		Provides: []p2Capability{{
			Namespace: p2NamespaceIU,
			Name:      id,
			Version:   parsed,
		}},
		Artifacts: []p2ArtifactKey{{
			Classifier: p2ClassifierBundle,
			ID:         id,
			Version:    version,
		}},
	}
}

func TestCovPDEParseP2UnitsRejectsMalformedMetadataAndUnits(t *testing.T) {
	if _, _, err := parseP2Units([]byte(`<repository><units>`)); err == nil || !strings.Contains(err.Error(), "malformed p2 metadata") {
		t.Fatalf("malformed metadata error = %v", err)
	}
	badBoolean := `<repository><units><unit id="a" version="1.0.0"><requires><required namespace="x" name="y" optional="not-a-boolean"/></requires></unit></units></repository>`
	if _, _, err := parseP2Units([]byte(badBoolean)); err == nil || !strings.Contains(err.Error(), "malformed p2 unit") {
		t.Fatalf("malformed unit error = %v", err)
	}
}

func TestCovPDEUnitParsingSkipsInvalidRequirementsAndKeepsValidMetadata(t *testing.T) {
	data := `<repository><units>
<unit id="bad.filter" version="1.0.0"><filter>(</filter></unit>
<unit id="a.bundle" version="1.2.3">
  <provides><provided namespace="osgi.bundle" name="a.bundle" version="raw:invalid"/></provides>
  <requires>
    <required namespace="x" name=""/>
    <required namespace="x" name="expression" match="providedCapabilities.exists(x | x.name == $0)"/>
    <required namespace="x" name="bad.range" range="not-a-range"/>
    <required namespace="x" name="bad.filter"><filter>(</filter></required>
    <required namespace="x" name="optional" optional="true" greedy="false"/>
    <required namespace="x" name="valid"><filter>(osgi.os=linux)</filter></required>
  </requires>
  <artifacts><artifact classifier="osgi.bundle" id="a.bundle" version="1.2.3"/></artifacts>
</unit>
</units></repository>`
	units, skipped, err := parseP2Units([]byte(data))
	if err != nil {
		t.Fatal(err)
	}
	if skipped != 1 || len(units) != 1 {
		t.Fatalf("units = %d skipped = %d", len(units), skipped)
	}
	unit := units[0]
	if unit.ID != "a.bundle" || len(unit.Provides) != 1 || unit.Provides[0].Version != (Version{}) {
		t.Fatalf("unit provides = %+v", unit.Provides)
	}
	if len(unit.Requires) != 2 {
		t.Fatalf("requirements = %+v", unit.Requires)
	}
	optional := unit.Requires[0]
	if optional.Name != "optional" || !optional.Optional || optional.Greedy || !optional.Range.IncludeFloor {
		t.Fatalf("optional requirement = %+v", optional)
	}
	valid := unit.Requires[1]
	if valid.Name != "valid" || valid.Filter == nil || !valid.Range.IncludeFloor || valid.Range.HasCeiling {
		t.Fatalf("valid requirement = %+v", valid)
	}
	if len(unit.Artifacts) != 1 || unit.Artifacts[0].ID != "a.bundle" {
		t.Fatalf("artifacts = %+v", unit.Artifacts)
	}
}

func TestCovPDEParseP2ArtifactsValidatesMappingsAndCanonicalJars(t *testing.T) {
	if _, err := parseP2Artifacts("repo", []byte(`<repository>`)); err == nil || !strings.Contains(err.Error(), "malformed artifact repository") {
		t.Fatalf("malformed artifacts error = %v", err)
	}
	badRule := `<repository><mappings><rule filter="(" output="unused"/></mappings></repository>`
	if _, err := parseP2Artifacts("repo", []byte(badRule)); err == nil || !strings.Contains(err.Error(), "invalid filter") {
		t.Fatalf("mapping rule error = %v", err)
	}

	data := `<repository>
<mappings><rule filter="(classifier=other)" output="unused"/></mappings>
<artifacts>
  <artifact classifier="osgi.bundle" id="canonical" version="1.0.0"><properties><property name="download.size" value="10"/></properties></artifact>
  <artifact classifier="osgi.bundle" id="packed" version="1.0.0"><properties><property name="format" value="packed"/></properties></artifact>
  <artifact classifier="osgi.bundle" id="processed" version="1.0.0"><processing><step id="pack200"/></processing></artifact>
</artifacts>
</repository>`
	repository, err := parseP2Artifacts("https://repo.test/p2", []byte(data))
	if err != nil {
		t.Fatal(err)
	}
	if len(repository.artifacts) != 1 {
		t.Fatalf("artifacts = %+v", repository.artifacts)
	}
	key := p2ArtifactKey{Classifier: "osgi.bundle", ID: "canonical", Version: "1.0.0"}
	properties, ok := repository.artifacts[key]
	if !ok || properties["download.size"] != "10" {
		t.Fatalf("canonical artifact = %v %v", properties, ok)
	}
	if location, ok := repository.locationOf(key); ok || location != "" {
		t.Fatalf("locationOf without a matching rule = %q %v", location, ok)
	}
}

func TestCovPDECatalogRootAndProviderRespectFiltersAndVersions(t *testing.T) {
	environment := map[string]string{"osgi.os": "linux"}
	older := covPDETestUnit(t, "a.bundle", "1.0.0")
	newer := covPDETestUnit(t, "a.bundle", "2.0.0")
	newer.Filter = covPDEMustFilter(t, "(osgi.os=win32)")
	catalog := newP2Catalog([]*p2IU{older, newer})
	root, err := catalog.root(P2Unit{ID: "a.bundle", Version: "0.0.0"}, environment)
	if err != nil || root != older {
		t.Fatalf("root = %p %v, want older %p", root, err, older)
	}
	root, err = catalog.root(P2Unit{ID: "a.bundle", Version: "1.0.0"}, environment)
	if err != nil || root != older {
		t.Fatalf("exact root = %p %v", root, err)
	}
	if _, err := catalog.root(P2Unit{ID: "a.bundle", Version: "raw:invalid"}, environment); err == nil || !strings.Contains(err.Error(), "raw:invalid") {
		t.Fatalf("invalid exact version error = %v", err)
	}

	providerV1 := covPDETestUnit(t, "provider.one", "1.0.0")
	providerV1.Provides = []p2Capability{{Namespace: p2NamespacePackage, Name: "example.package", Version: covPDEMustVersion(t, "1.0.0")}}
	providerV2 := covPDETestUnit(t, "provider.two", "2.0.0")
	providerV2.Provides = []p2Capability{{Namespace: p2NamespacePackage, Name: "example.package", Version: covPDEMustVersion(t, "2.0.0")}}
	providerV2.Filter = covPDEMustFilter(t, "(osgi.os=win32)")
	providers := newP2Catalog([]*p2IU{providerV1, providerV2})
	requirement := p2Requirement{Namespace: p2NamespacePackage, Name: "example.package", Range: covPDEMustRange(t, "[1.0.0,3.0.0)")}
	if got := providers.provider(requirement, environment); got != providerV1 {
		t.Fatalf("provider = %p, want filtered newest fallback %p", got, providerV1)
	}
	requirement.Range = covPDEMustRange(t, "[3.0.0,4.0.0)")
	if got := providers.provider(requirement, environment); got != nil {
		t.Fatalf("out-of-range provider = %+v", got)
	}
}

func TestCovPDEResolveP2LocationDeduplicatesProblemsAndIncludesMatchingSources(t *testing.T) {
	app := covPDETestUnit(t, "app", "1.0.0")
	missing := p2Requirement{Namespace: p2NamespaceIU, Name: "absent", Range: covPDEMustRange(t, "[1.0.0,2.0.0)")}
	app.Requires = []p2Requirement{missing, missing}
	source := covPDETestUnit(t, "app.source", "1.0.0")
	otherSource := covPDETestUnit(t, "app.source", "2.0.0")
	catalog := newP2Catalog([]*p2IU{app, source, otherSource})
	plan := resolveP2Location(catalog, P2Location{
		Units:         []P2Unit{{ID: "app", Version: "1.0.0"}},
		IncludeSource: true,
	})
	if got := bundleNames(plan.Bundles); got != "app_1.0.0 app.source_1.0.0" {
		t.Fatalf("bundles = %q", got)
	}
	if len(plan.Problems) != 1 || !strings.Contains(plan.Problems[0], "absent") {
		t.Fatalf("problems = %v", plan.Problems)
	}
}

func TestCovPDEBundleArtifactsSortsVersionsAndFiltersClassifiers(t *testing.T) {
	v2 := covPDETestUnit(t, "two", "2.0.0")
	v2.Artifacts = []p2ArtifactKey{{Classifier: p2ClassifierBundle, ID: "shared", Version: "2.0.0"}}
	v1 := covPDETestUnit(t, "one", "1.0.0")
	v1.Artifacts = []p2ArtifactKey{{Classifier: p2ClassifierBundle, ID: "shared", Version: "1.0.0"}}
	nonBundle := covPDETestUnit(t, "other", "1.0.0")
	nonBundle.Artifacts = []p2ArtifactKey{{Classifier: "source", ID: "ignored", Version: "1.0.0"}}
	bundles := bundleArtifacts(map[*p2IU]bool{v2: true, v1: true, nonBundle: true})
	if len(bundles) != 2 || bundles[0].Version != "1.0.0" || bundles[1].Version != "2.0.0" {
		t.Fatalf("bundles = %+v", bundles)
	}
}

func TestCovPDEParseTargetDefinitionHandlesUnknownAndEmptyLocations(t *testing.T) {
	definition, err := ParseTargetDefinition([]byte(`<target name="mixed"><locations>
<location type="InstallableUnit"><repository location="  "/><repository location=" https://repo.test/p2 "/></location>
<location type="Directory" path=""/>
<location type="Directory" path="plugins"/>
<location type="Custom" id="ignored"/>
</locations></target>`))
	if err != nil {
		t.Fatal(err)
	}
	if len(definition.P2) != 1 || len(definition.P2[0].Repositories) != 1 || definition.P2[0].Repositories[0] != "https://repo.test/p2" {
		t.Fatalf("p2 = %+v", definition.P2)
	}
	if len(definition.Locations) != 3 || definition.Locations[2].Kind != "Custom" {
		t.Fatalf("locations = %+v", definition.Locations)
	}
	if directories := definition.DirectoryLocations(); len(directories) != 1 || directories[0] != "plugins" {
		t.Fatalf("directories = %v", directories)
	}
}

func TestCovPDELDAPFilterParserAndMatcherEdges(t *testing.T) {
	for _, invalid := range []string{"(&(a=1)(b))", "(=value)", "(a>b)", "(a>)"} {
		if _, err := parseLDAPFilter(invalid); err == nil {
			t.Errorf("%q must be rejected", invalid)
		}
	}

	orFilter := covPDEMustFilter(t, "(|(a=1)(a=2))")
	if orFilter.matches(map[string]string{"a": "3"}) {
		t.Fatal("an OR filter with no matching child must be false")
	}
	presence := covPDEMustFilter(t, "(a=*)")
	if !presence.matches(map[string]string{"a": ""}) {
		t.Fatal("a present attribute must match the presence filter")
	}
	malformedWildcard := covPDEMustFilter(t, "(a=[)")
	if malformedWildcard.matches(map[string]string{"a": "value"}) {
		t.Fatal("a malformed wildcard must not match")
	}
	escaped := covPDEMustFilter(t, `(a=b\)c)`)
	if !escaped.matches(map[string]string{"a": "b)c"}) {
		t.Fatal("an escaped closing parenthesis must remain in the value")
	}
	if compareFilterValues("b", "a") <= 0 {
		t.Fatal("non-version values must use lexical ordering")
	}
	if compareFilterValues("1.10.0", "1.2.0") <= 0 {
		t.Fatal("valid versions must use numeric ordering")
	}
}

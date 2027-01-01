package securityintel

import (
	"reflect"
	"testing"
)

func TestCovIntelVersionTokenizationAndQualifierOrder(t *testing.T) {
	got := tokenizeVersion(" V1.2.3-rc_1+build@7 ")
	want := []versionToken{
		{numeric: true, number: 1},
		{numeric: true, number: 2},
		{numeric: true, number: 3},
		{text: "rc"},
		{numeric: true, number: 1},
		{text: "build"},
		{numeric: true, number: 7},
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("tokenizeVersion() = %#v, want %#v", got, want)
	}

	trimmed := trimTrailingZeroes([]versionToken{{numeric: true, number: 1}, {text: ""}, {numeric: true, number: 0}})
	if !reflect.DeepEqual(trimmed, []versionToken{{numeric: true, number: 1}}) {
		t.Fatalf("trimTrailingZeroes() = %#v, want only the significant token", trimmed)
	}

	ranks := map[string]int{
		"alpha": 1, "a": 1,
		"beta": 2, "b": 2,
		"milestone": 3, "m": 3,
		"rc": 4, "cr": 4,
		"snapshot": 5,
		"":         6,
		"ga":       7, "final": 7, "release": 7, "sp": 7,
		"unknown": 8, "zzz": 8,
	}
	for qualifier, wantRank := range ranks {
		if gotRank := qualifierRank(qualifier); gotRank != wantRank {
			t.Errorf("qualifierRank(%q) = %d, want %d", qualifier, gotRank, wantRank)
		}
	}

	comparisons := []struct {
		left, right string
		want        int
	}{
		{"alpha", "beta", -1},
		{"beta", "alpha", 1},
		{"rc", "rc", 0},
		{"a", "alpha", -1},
		{"alpha", "a", 1},
		{"aaa", "zzz", -1},
		{"zzz", "aaa", 1},
		{"sp", "zzz", -1},
		{"zzz", "sp", 1},
	}
	for _, testCase := range comparisons {
		if gotComparison := compareQualifiers(testCase.left, testCase.right); gotComparison != testCase.want {
			t.Errorf("compareQualifiers(%q, %q) = %d, want %d", testCase.left, testCase.right, gotComparison, testCase.want)
		}
	}
}

func TestCovIntelCompareVersionsMissingAndNumericTokens(t *testing.T) {
	tests := []struct {
		left, right string
		want        int
	}{
		{"1", "1.0", 0},
		{"1", "1.0.1", -1},
		{"1.0.1", "1", 1},
		{"1.0", "1.0-alpha", 1},
		{"1.0-alpha", "1.0", -1},
		{"1.0.1", "1.0.rc", 1},
		{"1.0.rc", "1.0.1", -1},
		{"1.0-alpha", "1.0-beta", -1},
		{"1.0-beta", "1.0-milestone", -1},
		{"1.0-milestone", "1.0-rc", -1},
		{"1.0-rc", "1.0-snapshot", -1},
		{"1.0-snapshot", "1.0", -1},
		{"1.0-sp", "1.0-unknown", -1},
		{"1.0+build.7", "1.0+build.7", 0},
		{"1.0@", "1.0", 0},
	}
	for _, testCase := range tests {
		if got := CompareVersions(testCase.left, testCase.right); got != testCase.want {
			t.Errorf("CompareVersions(%q, %q) = %d, want %d", testCase.left, testCase.right, got, testCase.want)
		}
	}
}

func TestCovIntelVersionRangeExpressionBoundaries(t *testing.T) {
	tests := []struct {
		version, expression string
		want                bool
	}{
		{"anything", "", true},
		{"1.0", "(,1.0]", true},
		{"1.0.1", "(,1.0]", false},
		{"1.0", "(,1.0)", false},
		{"1.0", "[1.0,)", true},
		{"1.0", "(1.0,)", false},
		{"1.0", "(1.0,2.0)", false},
		{"2.0", "(1.0,2.0)", false},
		{"2.0", "[1.0,2.0]", true},
		{"2.0.1", "[1.0,2.0]", false},
		{"0.9", "[1.0,2.0]", false},
		{"2.0", "<= 2.0", true},
		{"2.0.1", "<= 2.0", false},
		{"2.0.0", "== 2.0", true},
		{"2.0.0", "!= 2.0", false},
		{"2.0", "> 2.0", false},
		{"2.0.1", "> 2.0", true},
		{"2.0", "= 2.0", true},
		{"2.0.1", "= 2.0", false},
		{"1.9", "2.0", false},
	}
	for _, testCase := range tests {
		if got := VersionRangeMatch(testCase.version, testCase.expression); got != testCase.want {
			t.Errorf("VersionRangeMatch(%q, %q) = %v, want %v", testCase.version, testCase.expression, got, testCase.want)
		}
	}
}

func TestCovIntelCompatibilityClassOfValidationAndThresholds(t *testing.T) {
	tests := []struct {
		current, fixed string
		want           string
	}{
		{"", "1.2", CompatibilityUnknown},
		{"1.2", "", CompatibilityUnknown},
		{"alpha", "1.2", CompatibilityUnknown},
		{"1.2", "beta", CompatibilityUnknown},
		{"1.2", "2.0", CompatibilityMajor},
		{"1.2", "1.10", CompatibilityMinor},
		{"1.2", "1.2.1", CompatibilityPatch},
		{"1.2", "1.2", CompatibilityPatch},
	}
	for _, testCase := range tests {
		if got := CompatibilityClassOf(testCase.current, testCase.fixed); got != testCase.want {
			t.Errorf("CompatibilityClassOf(%q, %q) = %q, want %q", testCase.current, testCase.fixed, got, testCase.want)
		}
	}
}

func TestCovIntelParseCVSSVectorMalformedAndNormalized(t *testing.T) {
	invalid := []struct {
		vector, version string
	}{
		{"", "3.1"},
		{"AV:N/AC:L", "3.1"},
		{"HTTP:3.1/AV:N", "3.1"},
		{"CVSS:3.1", "3.1"},
		{"CVSS:4.0/AV:N", "3.1"},
		{"CVSS:3.1/garbage", "3.1"},
	}
	for _, testCase := range invalid {
		if metrics, ok := parseCVSSVector(testCase.vector, testCase.version); ok || len(metrics) != 0 {
			t.Errorf("parseCVSSVector(%q, %q) = %v, %v, want no metrics", testCase.vector, testCase.version, metrics, ok)
		}
	}

	metrics, ok := parseCVSSVector(" CVSS:3.1/ av : N /AC:L/ignored/UI:R ", "3.1")
	if !ok {
		t.Fatal("normalized CVSS vector was rejected")
	}
	want := map[string]string{"AV": "N", "AC": "L", "UI": "R"}
	if !reflect.DeepEqual(metrics, want) {
		t.Fatalf("parseCVSSVector() = %#v, want %#v", metrics, want)
	}
}

func TestCovIntelCVSS31RejectsEachInvalidRequiredMetric(t *testing.T) {
	vectors := []string{
		"CVSS:3.1/AV:Z/AC:L/PR:N/UI:N/S:U/C:H/I:H/A:H",
		"CVSS:3.1/AV:N/AC:Z/PR:N/UI:N/S:U/C:H/I:H/A:H",
		"CVSS:3.1/AV:N/AC:L/PR:Z/UI:N/S:U/C:H/I:H/A:H",
		"CVSS:3.1/AV:N/AC:L/PR:N/UI:Z/S:U/C:H/I:H/A:H",
		"CVSS:3.1/AV:N/AC:L/PR:N/UI:N/S:U/C:Z/I:H/A:H",
		"CVSS:3.1/AV:N/AC:L/PR:N/UI:N/S:U/C:H/I:Z/A:H",
		"CVSS:3.1/AV:N/AC:L/PR:N/UI:N/S:U/C:H/I:H/A:Z",
	}
	for _, vector := range vectors {
		if score, ok := CVSS31BaseScore(vector); ok || score != 0 {
			t.Errorf("CVSS31BaseScore(%q) = %v, %v, want rejection", vector, score, ok)
		}
	}
}

func TestCovIntelCVSS31PrivilegeWeightsAndLegalVectors(t *testing.T) {
	weights := []struct {
		value        string
		scopeChanged bool
		want         float64
		wantOK       bool
	}{
		{"N", false, 0.85, true},
		{"L", false, 0.62, true},
		{"L", true, 0.68, true},
		{"H", false, 0.27, true},
		{"H", true, 0.5, true},
		{"X", false, 0, false},
	}
	for _, testCase := range weights {
		got, ok := cvss31Privileges(testCase.value, testCase.scopeChanged)
		if got != testCase.want || ok != testCase.wantOK {
			t.Errorf("cvss31Privileges(%q, %v) = %v, %v, want %v, %v", testCase.value, testCase.scopeChanged, got, ok, testCase.want, testCase.wantOK)
		}
	}

	vectors := []string{
		"CVSS:3.1/AV:A/AC:H/PR:L/UI:R/S:U/C:L/I:N/A:L",
		"CVSS:3.1/AV:P/AC:H/PR:H/UI:R/S:C/C:N/I:L/A:N",
		"CVSS:3.1/AV:L/AC:L/PR:H/UI:N/S:C/C:H/I:N/A:N",
	}
	for _, vector := range vectors {
		score, ok := CVSS31BaseScore(vector)
		if !ok || score < 0 || score > 10 {
			t.Errorf("CVSS31BaseScore(%q) = %v, %v, want a valid base score", vector, score, ok)
		}
	}
}

func TestCovIntelCVSSRoundingAndVectorMetricEdges(t *testing.T) {
	for _, testCase := range []struct {
		value float64
		want  float64
	}{{0, 0}, {4, 4}, {4.01, 4.1}, {9.99, 10}} {
		if got := roundUpTenth(testCase.value); got != testCase.want {
			t.Errorf("roundUpTenth(%v) = %v, want %v", testCase.value, got, testCase.want)
		}
	}
	if got := pow(2, 0); got != 1 {
		t.Fatalf("pow(2, 0) = %v, want 1", got)
	}
	if got := pow(2, 3); got != 8 {
		t.Fatalf("pow(2, 3) = %v, want 8", got)
	}

	for _, testCase := range []struct {
		vector, want string
	}{
		{" cvss:4.0/AV:N ", "4.0"},
		{"CVSS:3.1", "3.1"},
		{"", ""},
		{"AV:N", ""},
		{"HTTP:3.1/AV:N", ""},
	} {
		if got := CVSSVersion(testCase.vector); got != testCase.want {
			t.Errorf("CVSSVersion(%q) = %q, want %q", testCase.vector, got, testCase.want)
		}
	}
	if got := CVSSVectorMetric("CVSS:3.1/AV:N/AC:L", "av"); got != "N" {
		t.Errorf("CVSSVectorMetric(AV) = %q, want N", got)
	}
	for _, testCase := range []struct {
		vector, name string
	}{
		{"CVSS:3.1/AV:N", "missing"},
		{"CVSS:3.1", "AV"},
		{"not-a-vector", "AV"},
	} {
		if got := CVSSVectorMetric(testCase.vector, testCase.name); got != "" {
			t.Errorf("CVSSVectorMetric(%q, %q) = %q, want empty", testCase.vector, testCase.name, got)
		}
	}
}

func TestCovIntelSeverityAliasesAndIndependentMergeSignals(t *testing.T) {
	aliases := map[string]string{
		" critical ": "CRITICAL",
		"IMPORTANT":  "HIGH",
		"MODERATE":   "MEDIUM",
		"MINOR":      "LOW",
		"NEGLIGIBLE": "NONE",
		"INFO":       "NONE",
		"NONE":       "NONE",
		"unknown":    "",
	}
	for input, want := range aliases {
		if got := ParseSeverityString(input); got != want {
			t.Errorf("ParseSeverityString(%q) = %q, want %q", input, got, want)
		}
	}

	left := Severity{
		CVSS31Vector: "left", CVSS31Score: 7, ScoreSource: "left-source", BaseSeverity: "HIGH",
		EPSS: 0.2, EPSSPercentile: 0.4, KEV: true, KEVDueDate: "left-due",
	}
	right := Severity{
		CVSS31Vector: "right", CVSS31Score: 6, ScoreSource: "right-source", BaseSeverity: "CRITICAL",
		EPSS: 0.1, EPSSPercentile: 0.9, KEV: true, KEVDueDate: "right-due", KEVRansomwareCampaign: true,
	}
	merged := MaxSeverity(left, right)
	if merged.CVSS31Vector != "left" || merged.CVSS31Score != 7 || merged.ScoreSource != "left-source" {
		t.Errorf("lower-scoring right vector replaced the authoritative score: %+v", merged)
	}
	if merged.BaseSeverity != "CRITICAL" || merged.EPSS != 0.2 || merged.EPSSPercentile != 0.4 {
		t.Errorf("independent class/EPSS signals merged incorrectly: %+v", merged)
	}
	if merged.KEVDueDate != "left-due" || !merged.KEVRansomwareCampaign {
		t.Errorf("KEV details merged incorrectly: %+v", merged)
	}

	higherScore := MaxSeverity(
		Severity{CVSS31Score: 9, BaseSeverity: "CRITICAL"},
		Severity{CVSS31Score: 10, CVSS31Vector: "new", BaseSeverity: "HIGH"},
	)
	if higherScore.Score() != 10 || higherScore.CVSS31Vector != "new" || higherScore.BaseSeverity != "CRITICAL" {
		t.Errorf("score and class should remain independent: %+v", higherScore)
	}
}

func TestCovIntelCompareMissingTokenAlignment(t *testing.T) {
	missing := versionToken{}
	tests := []struct {
		name        string
		left, right versionToken
		want        int
	}{
		{name: "both missing", left: missing, right: missing, want: 0},
		{name: "missing left and zero right", left: missing, right: versionToken{numeric: true, number: 0}, want: 0},
		{name: "missing left and positive right", left: missing, right: versionToken{numeric: true, number: 2}, want: -1},
		{name: "missing left and qualifier right", left: missing, right: versionToken{text: "rc"}, want: 1},
		{name: "zero left and missing right", left: versionToken{numeric: true, number: 0}, right: missing, want: 0},
		{name: "positive left and missing right", left: versionToken{numeric: true, number: 2}, right: missing, want: 1},
		{name: "qualifier left and missing right", left: versionToken{text: "rc"}, right: missing, want: -1},
	}
	for _, testCase := range tests {
		t.Run(testCase.name, func(t *testing.T) {
			if got := compareMissing(testCase.left, testCase.right); got != testCase.want {
				t.Fatalf("compareMissing(%+v, %+v) = %d, want %d", testCase.left, testCase.right, got, testCase.want)
			}
		})
	}
}

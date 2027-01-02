package securityintel

import "testing"

func covIntelCVSS40Selected() map[string]string {
	return map[string]string{
		"AV": "N", "AC": "L", "AT": "N", "PR": "N", "UI": "N",
		"VC": "H", "VI": "H", "VA": "H", "SC": "H", "SI": "H", "SA": "H",
	}
}

func TestCovIntelCVSS40MacroVectorPhysicalAttackBranch(t *testing.T) {
	selected := covIntelCVSS40Selected()
	selected["AV"] = "P"
	if got := cvss40MacroVector(selected); got != "200100" {
		t.Fatalf("cvss40MacroVector(AV:P) = %q, want 200100", got)
	}
	vector := "CVSS:4.0/AV:P/AC:L/AT:N/PR:N/UI:N/VC:H/VI:H/VA:H/SC:H/SI:H/SA:H"
	if score, ok := CVSS40BaseScore(vector); !ok || score < 0 || score > 10 {
		t.Fatalf("CVSS40BaseScore(AV:P) = %v, %v, want a valid score", score, ok)
	}
}

func TestCovIntelCVSS40ScoreRejectsUndominatedEmptySelection(t *testing.T) {
	if score, ok := cvss40Score(map[string]string{}); ok || score != 0 {
		t.Fatalf("cvss40Score(empty) = %v, %v, want rejection when no severity vector dominates", score, ok)
	}
}

func TestCovIntelCVSS40LowerScoresJointEQ3EQ6Branches(t *testing.T) {
	for _, testCase := range []struct {
		macroVector string
		want        float64
	}{{"000001", 9.5}, {"001001", 9.2}} {
		scores := cvss40LowerScores(testCase.macroVector)
		if got := scores["eq3eq6"]; got != testCase.want {
			t.Errorf("cvss40LowerScores(%q)[eq3eq6] = %v, want %v (all scores: %v)", testCase.macroVector, got, testCase.want, scores)
		}
	}
}

func TestCovIntelCVSS40SeverityDistancesRejectsInvalidVectors(t *testing.T) {
	if distances, ok := cvss40SeverityDistances(map[string]string{}, "000002"); ok || distances != nil {
		t.Fatalf("missing EQ3/EQ6 max composition = %v, %v, want rejection", distances, ok)
	}
	if distances, ok := cvss40SeverityDistances(map[string]string{}, "000000"); ok || distances != nil {
		t.Fatalf("empty selection must not dominate any maximum vector: %v, %v", distances, ok)
	}
}

func TestCovIntelCVSS40VectorDistancesValidation(t *testing.T) {
	tests := []struct {
		name      string
		selected  map[string]string
		maxVector string
	}{
		{name: "invalid maximum metric", selected: map[string]string{"AV": "N"}, maxVector: "AV:Z/"},
		{name: "invalid selected metric", selected: map[string]string{"AV": "Z"}, maxVector: "AV:N/"},
		{name: "selected metric is more severe", selected: map[string]string{"AV": "N"}, maxVector: "AV:P/"},
	}
	for _, testCase := range tests {
		t.Run(testCase.name, func(t *testing.T) {
			if distances, ok := cvss40VectorDistances(testCase.selected, testCase.maxVector); ok || distances != nil {
				t.Fatalf("cvss40VectorDistances() = %v, %v, want rejection", distances, ok)
			}
		})
	}
}

func TestCovIntelCVSS40EquationDepthAndExtractValueEdges(t *testing.T) {
	for _, testCase := range []struct {
		equation, macroVector string
		want                  int
	}{
		{"eq1", "200000", 5},
		{"eq2", "010000", 2},
		{"eq3eq6", "001001", 8},
		{"eq3eq6", "003000", 0},
		{"eq4", "000100", 5},
		{"unknown", "000000", 0},
	} {
		if got := cvss40EquationDepth(testCase.equation, testCase.macroVector); got != testCase.want {
			t.Errorf("cvss40EquationDepth(%q, %q) = %d, want %d", testCase.equation, testCase.macroVector, got, testCase.want)
		}
	}
	for _, testCase := range []struct {
		vector, metric, want string
	}{
		{"AV:N/PR:L/", "AV", "N"},
		{"AV:N", "AV", "N"},
		{"PR:N/", "AV", ""},
		{"AV:N/PR:L", "PR", "L"},
	} {
		if got := cvss40ExtractValue(testCase.vector, testCase.metric); got != testCase.want {
			t.Errorf("cvss40ExtractValue(%q, %q) = %q, want %q", testCase.vector, testCase.metric, got, testCase.want)
		}
	}
}

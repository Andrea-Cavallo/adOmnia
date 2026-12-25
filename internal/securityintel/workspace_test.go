package securityintel

import "testing"

func TestSuppressionsForScanRequiresOperatorOptIn(t *testing.T) {
	workspace := WorkspaceSettings{Suppressions: []Suppression{{Reason: "accepted", AdvisoryIDs: []string{"CVE-1"}}}}
	if got := SuppressionsForScan(workspace, false); len(got) != 0 {
		t.Fatalf("repository suppressions honored without opt-in: %v", got)
	}
	if got := SuppressionsForScan(workspace, true); len(got) != 1 {
		t.Fatalf("explicitly trusted suppressions were not preserved: %v", got)
	}
}

func TestSourceEndpointsForScanIgnoresWorkspaceFile(t *testing.T) {
	workspace := WorkspaceSettings{
		SourceEndpoints: map[string]string{"osv": "http://repo.invalid/querybatch"},
	}
	if got := SourceEndpointsForScan(workspace, nil); len(got) != 0 {
		t.Fatalf("repo-controlled advisory endpoints were honored: %v", got)
	}

	operator := map[string]string{"osv": "https://mirror.example.com/querybatch"}
	got := SourceEndpointsForScan(workspace, operator)
	if len(got) != 1 || got["osv"] != operator["osv"] {
		t.Fatalf("operator-provided advisory endpoints were not preserved: %v", got)
	}
}

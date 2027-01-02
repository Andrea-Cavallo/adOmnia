package python

import (
	"strings"
	"testing"
)

func TestCovPythonParsePipInstallReportRejectsMalformedArtifacts(t *testing.T) {
	hash := strings.Repeat("a1", 32)
	tests := []struct {
		name   string
		report string
		want   string
	}{
		{name: "unreadable", report: "{bad", want: "unreadable"},
		{
			name:   "missing name or version",
			report: `{"install":[{"metadata":{"name":"` + pyrightName + `"},"download_info":{"archive_info":{"hashes":{"sha256":"` + hash + `"}}}}]}`,
			want:   "no name or version",
		},
		{
			name:   "server absent",
			report: `{"install":[{"metadata":{"name":"dependency","version":"1.0"},"download_info":{"archive_info":{"hashes":{"sha256":"` + hash + `"}}}}]}`,
			want:   "does not contain " + pyrightName,
		},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			if _, err := parsePipInstallReport([]byte(test.report)); err == nil || !strings.Contains(err.Error(), test.want) {
				t.Fatalf("error = %v, want text %q", err, test.want)
			}
		})
	}
}

func TestCovPythonArtifactHashSupportsCurrentAndLegacyForms(t *testing.T) {
	tests := []struct {
		name   string
		hashes map[string]string
		legacy string
		want   string
	}{
		{name: "current algorithm is case insensitive", hashes: map[string]string{"SHA256": "ABC"}, legacy: "sha256=legacy", want: "ABC"},
		{name: "legacy algorithm is case insensitive", hashes: map[string]string{"sha512": "nope"}, legacy: "SHA256=legacy", want: "legacy"},
		{name: "unsupported algorithms", hashes: map[string]string{"sha512": "nope"}, legacy: "md5=legacy", want: ""},
		{name: "malformed legacy value", legacy: "not-a-hash", want: ""},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			if got := artifactHash(test.hashes, test.legacy); got != test.want {
				t.Fatalf("artifactHash(%v, %q) = %q, want %q", test.hashes, test.legacy, got, test.want)
			}
		})
	}
}

func TestCovPythonParsePipInstallReportLowercasesHashes(t *testing.T) {
	report := pipReportFixture(t, pyrightVersion, strings.Repeat("A1", 32))
	artifacts, err := parsePipInstallReport(report)
	if err != nil {
		t.Fatal(err)
	}
	if len(artifacts) != 2 || artifacts[0].SHA256 != strings.Repeat("a1", 32) {
		t.Fatalf("artifacts: %+v", artifacts)
	}
}

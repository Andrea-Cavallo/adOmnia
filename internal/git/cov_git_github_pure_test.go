package git

import (
	"io"
	"net/http"
	"strings"
	"testing"
)

func TestCovGitPureGitHubOwnerRepoEdges(t *testing.T) {
	tests := []struct {
		name    string
		base    string
		owner   string
		repo    string
		wantErr bool
	}{
		{name: "mixed case host", base: "HTTPS://GITHUB.COM/Owner/Repo", owner: "Owner", repo: "Repo"},
		{name: "trailing slashes", base: "https://github.com/owner/repo///", owner: "owner", repo: "repo"},
		{name: "missing owner", base: "https://github.com//repo", wantErr: true},
		{name: "missing repository", base: "https://github.com/owner/", wantErr: true},
		{name: "different host", base: "https://example.com/owner/repo", wantErr: true},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			owner, repo, err := parseGitHubOwnerRepo(test.base)
			if (err != nil) != test.wantErr {
				t.Fatalf("parseGitHubOwnerRepo(%q) error = %v, wantErr %v", test.base, err, test.wantErr)
			}
			if owner != test.owner || repo != test.repo {
				t.Fatalf("parseGitHubOwnerRepo(%q) = %q/%q, want %q/%q", test.base, owner, repo, test.owner, test.repo)
			}
		})
	}
}

func TestCovGitPureGitHubOwnerRepoFromLocalOrigin(t *testing.T) {
	gitAvailable(t)
	repoPath := repoWithOrigin(t, "git@github.com:Owner/Repo.git")
	owner, repo, err := githubOwnerRepo(repoPath)
	if err != nil || owner != "Owner" || repo != "Repo" {
		t.Fatalf("githubOwnerRepo(SCP origin) = %q/%q, %v", owner, repo, err)
	}

	withoutOrigin := newRepo(t)
	if _, _, err := githubOwnerRepo(withoutOrigin); err == nil {
		t.Fatal("githubOwnerRepo without an origin must fail")
	}
}

func TestCovGitPureGitHubErrorFallbacks(t *testing.T) {
	tests := []struct {
		name string
		body string
	}{
		{name: "empty message", body: `{"message":""}`},
		{name: "non-string message", body: `{"message":17}`},
		{name: "missing message", body: `{"error":"denied"}`},
		{name: "malformed JSON", body: `{"message":`},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			resp := &http.Response{StatusCode: http.StatusUnprocessableEntity, Body: io.NopCloser(strings.NewReader(test.body))}
			err := githubError(resp)
			if err == nil || err.Error() != "GitHub request failed (422)" {
				t.Fatalf("githubError() = %v, want generic status error", err)
			}
		})
	}

	resp := &http.Response{StatusCode: http.StatusBadGateway, Body: io.NopCloser(covGitFailingReader{})}
	if err := githubError(resp); err == nil || err.Error() != "GitHub request failed (502)" {
		t.Fatalf("githubError(read failure) = %v, want generic status error", err)
	}
}

type covGitFailingReader struct{}

func (covGitFailingReader) Read([]byte) (int, error) {
	return 0, io.ErrUnexpectedEOF
}

func TestCovGitPureGitHubCreateValidationPrecedesRequest(t *testing.T) {
	gitAvailable(t)
	repoPath := repoWithOrigin(t, "https://github.com/owner/repo.git")
	tests := []struct {
		name  string
		title string
		head  string
	}{
		{name: "blank title", title: " ", head: "feature"},
		{name: "blank head", title: "Title", head: " "},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			_, err := CreateGitHubPR(repoPath, "", test.title, test.head, "", "")
			if err == nil || !strings.Contains(err.Error(), "title and source branch are required") {
				t.Fatalf("CreateGitHubPR validation error = %v", err)
			}
		})
	}
}

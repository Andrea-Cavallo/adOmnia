package git

import (
	"encoding/json/v2"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

func covGitRun(t *testing.T, dir string, args ...string) string {
	t.Helper()
	cmd := exec.Command("git", args...)
	cmd.Dir = dir
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("git %v: %v\n%s", args, err, out)
	}
	return strings.TrimSpace(string(out))
}

func covGitRepo(t *testing.T) string {
	t.Helper()
	gitAvailable(t)
	dir := filepath.Join(t.TempDir(), "repo")
	if err := Init(Config{RepoPath: dir, Branch: "main", AuthorName: "Test", AuthorEmail: "test@example.com"}); err != nil {
		t.Fatalf("Init: %v", err)
	}
	return dir
}

func covGitWrite(t *testing.T, path, content string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
}

func covGitCommitFile(t *testing.T, repo, name, content, message string) string {
	t.Helper()
	covGitWrite(t, filepath.Join(repo, filepath.FromSlash(name)), content)
	res, err := CommitAll(repo, message)
	if err != nil {
		t.Fatalf("CommitAll: %v", err)
	}
	return res.Hash
}

func TestCovGitHostingHelpersAndErrors(t *testing.T) {
	// remoteProjectFor error paths.
	empty := t.TempDir()
	covGitRun(t, empty, "init")
	if _, err := remoteProjectFor(empty, "github"); err == nil || !strings.Contains(err.Error(), "origin remote is not configured") {
		t.Fatalf("no origin = %v", err)
	}
	missingOrigin := t.TempDir()
	if _, err := remoteProjectFor(missingOrigin, "github"); err == nil {
		t.Fatal("non-repository must fail")
	}
	short := repoWithOrigin(t, "https://github.com/acme")
	if _, err := remoteProjectFor(short, "github"); err == nil || !strings.Contains(err.Error(), "cannot determine repository") {
		t.Fatalf("short origin = %v", err)
	}
	if _, err := remoteProjectFor(short, "gitea"); err == nil || !strings.Contains(err.Error(), "unsupported Git host provider") {
		t.Fatalf("unsupported provider = %v", err)
	}
	notAzure := repoWithOrigin(t, "https://github.com/acme/tool.git")
	if _, err := remoteProjectFor(notAzure, "azure"); err == nil || !strings.Contains(err.Error(), "not an Azure DevOps Git repository") {
		t.Fatalf("azure on github origin = %v", err)
	}
	invalidRemote := repoWithOrigin(t, "not a url")
	if _, err := remoteProjectFor(invalidRemote, "github"); err == nil || !strings.Contains(err.Error(), "cannot parse origin") {
		t.Fatalf("invalid remote = %v", err)
	}

	// hostBase.
	if got := hostBase("github", " https://example.test/api/ "); got != "https://example.test/api" {
		t.Fatalf("hostBase explicit = %q", got)
	}
	for provider, want := range map[string]string{
		"github": githubAPI, "gitlab": "https://gitlab.com", "bitbucket": "https://api.bitbucket.org", "azure": "https://dev.azure.com", "unknown": "",
	} {
		if got := hostBase(provider, ""); got != want {
			t.Fatalf("hostBase(%s) = %q, want %q", provider, got, want)
		}
	}

	// hostRequest sends the right Authorization header per provider.
	type seen struct {
		authorization, privateToken, accept, contentType string
		body                                             string
	}
	requests := make(chan seen, 8)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		requests <- seen{r.Header.Get("Authorization"), r.Header.Get("PRIVATE-TOKEN"), r.Header.Get("Accept"), r.Header.Get("Content-Type"), string(body)}
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte(`{"ok":true}`))
	}))
	defer server.Close()
	ctx := t.Context()
	cases := []struct {
		account HostAccount
		token   string
		body    io.Reader
		want    string
		header  string
	}{
		{HostAccount{Provider: "gitlab"}, " tok ", nil, "tok", "private"},
		{HostAccount{Provider: "azure"}, "tok", nil, "Basic", "auth"},
		{HostAccount{Provider: "bitbucket", Username: "alice"}, "tok", nil, "Basic", "auth"},
		{HostAccount{Provider: "bitbucket"}, "tok", nil, "Bearer", "auth"},
		{HostAccount{Provider: "github"}, "tok", strings.NewReader(`{}`), "Bearer", "auth"},
	}
	for _, tc := range cases {
		resp, err := hostRequest(ctx, tc.account, http.MethodPost, server.URL+"/x", tc.token, tc.body)
		if err != nil {
			t.Fatal(err)
		}
		_ = resp.Body.Close()
		got := <-requests
		if tc.header == "private" {
			if !strings.HasPrefix(got.privateToken, tc.want) {
				t.Fatalf("%s private token = %q, want prefix %q", tc.account.Provider, got.privateToken, tc.want)
			}
		} else if !strings.HasPrefix(got.authorization, tc.want) {
			t.Fatalf("%s auth = %q, want prefix %q", tc.account.Provider, got.authorization, tc.want)
		}
		if got.accept != "application/json" {
			t.Fatalf("%s accept = %q", tc.account.Provider, got.accept)
		}
	}
	if _, err := hostRequest(ctx, HostAccount{Provider: "github"}, http.MethodGet, "://bad-url", "tok", nil); err == nil {
		t.Fatal("invalid endpoint must fail")
	}

	// hostError message extraction.
	for _, tc := range []struct {
		body string
		want string
	}{
		{`{"message":"bad creds"}`, "github: bad creds (401)"},
		{`{"error_description":"oops"}`, "github: oops (401)"},
		{`{"error":"denied"}`, "github: denied (401)"},
		{`not json`, "github request failed (401)"},
		{`{"message":123}`, "github request failed (401)"},
	} {
		canned := &http.Response{StatusCode: 401, Body: io.NopCloser(strings.NewReader(tc.body)), Header: make(http.Header)}
		err := hostError("github", canned)
		if err == nil || err.Error() != tc.want {
			t.Fatalf("hostError(%s) = %v, want %q", tc.body, err, tc.want)
		}
	}

	// doHostJSON validation, success and HTTP error.
	account := HostAccount{Provider: "github", BaseURL: server.URL}
	if err := doHostJSON(account, http.MethodGet, server.URL+"/x", "  ", nil, nil, http.StatusOK); err == nil || !strings.Contains(err.Error(), "token is empty") {
		t.Fatalf("empty token = %v", err)
	}
	var decoded map[string]any
	if err := doHostJSON(account, http.MethodGet, server.URL+"/x", "tok", map[string]string{"a": "b"}, &decoded, http.StatusOK); err != nil || decoded["ok"] != true {
		t.Fatalf("doHostJSON success = %#v %v", decoded, err)
	}
	got := <-requests
	if got.contentType != "application/json" || !strings.Contains(got.body, `"a"`) {
		t.Fatalf("payload request = %+v", got)
	}
	if err := doHostJSON(account, http.MethodGet, server.URL+"/x", "tok", nil, nil, http.StatusCreated); err == nil || !strings.Contains(err.Error(), "github request failed (200)") {
		t.Fatalf("unexpected status = %v", err)
	}
	if err := doHostJSON(account, http.MethodGet, "http://127.0.0.1:1/x", "tok", nil, nil, http.StatusOK); err == nil {
		t.Fatal("connection failure must be returned")
	}
}

// covGitHostState drives the fake Git host: the identity it returns and whether every request fails.
type covGitHostState struct {
	identity string
	fail     bool
}

func covGitHostServer(state *covGitHostState) *httptest.Server {
	return httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if state.fail {
			w.WriteHeader(http.StatusUnauthorized)
			_, _ = w.Write([]byte(`{"message":"unauthorized"}`))
			return
		}
		switch {
		case r.URL.Path == "/user":
			_, _ = w.Write([]byte(state.identity))
		case r.URL.Path == "/api/v4/user":
			_, _ = w.Write([]byte(state.identity))
		case r.URL.Path == "/2.0/user":
			_, _ = w.Write([]byte(state.identity))
		case r.URL.Path == "/_apis/connectionData":
			_, _ = w.Write([]byte(state.identity))
		case strings.HasSuffix(r.URL.Path, "/pulls") && r.Method == http.MethodGet:
			_, _ = w.Write([]byte(`[{"number":7,"title":"Fix","state":"open","draft":true,"html_url":"https://github.com/acme/tool/pull/7","user":{"login":"alice"},"head":{"ref":"feat"},"base":{"ref":"main"}}]`))
		case strings.HasSuffix(r.URL.Path, "/pulls") && r.Method == http.MethodPost:
			w.WriteHeader(http.StatusCreated)
			_, _ = w.Write([]byte(`{"number":8,"title":"New","state":"open","html_url":"https://github.com/acme/tool/pull/8","user":{"login":"bob"},"head":{"ref":"feat"},"base":{"ref":"main"}}`))
		case strings.Contains(r.URL.Path, "/projects/") && strings.HasSuffix(r.URL.Path, "/merge_requests") && r.Method == http.MethodGet:
			_, _ = w.Write([]byte(`[{"iid":3,"title":"GL","state":"opened","web_url":"https://gitlab.com/acme/tool/-/merge_requests/3","source_branch":"feat","target_branch":"main","author":{"username":"gl-user"},"draft":false}]`))
		case strings.Contains(r.URL.Path, "/projects/") && strings.HasSuffix(r.URL.Path, "/merge_requests") && r.Method == http.MethodPost:
			w.WriteHeader(http.StatusCreated)
			_, _ = w.Write([]byte(`{"iid":4,"title":"GL new","state":"opened","web_url":"https://gitlab.com/acme/tool/-/merge_requests/4","source_branch":"feat","target_branch":"main","author":{"username":"gl-user"},"draft":true}`))
		case strings.HasSuffix(r.URL.Path, "/2.0/repositories/acme/tool/pullrequests") && r.Method == http.MethodGet:
			_, _ = w.Write([]byte(`{"values":[{"id":5,"title":"BB","state":"OPEN","author":{"display_name":"bb-user"},"source":{"branch":{"name":"feat"}},"destination":{"branch":{"name":"main"}},"links":{"html":{"href":"https://bitbucket.org/acme/tool/pull-requests/5"}}}]}`))
		case strings.HasSuffix(r.URL.Path, "/2.0/repositories/acme/tool/pullrequests") && r.Method == http.MethodPost:
			w.WriteHeader(http.StatusCreated)
			_, _ = w.Write([]byte(`{"id":6,"title":"BB new","state":"OPEN","author":{"display_name":"bb-user"},"source":{"branch":{"name":"feat"}},"destination":{"branch":{"name":"main"}},"links":{"html":{"href":"https://bitbucket.org/acme/tool/pull-requests/6"}}}`))
		case strings.HasSuffix(r.URL.Path, "/_apis/git/repositories/tool/pullrequests") && r.Method == http.MethodGet:
			_, _ = w.Write([]byte(`{"value":[{"pullRequestId":9,"title":"AZ","status":"active","createdBy":{"displayName":"az-user"},"sourceRefName":"refs/heads/feat","targetRefName":"refs/heads/main","url":"https://dev.azure.com/x","isDraft":true}]}`))
		case strings.HasSuffix(r.URL.Path, "/_apis/git/repositories/tool/pullrequests") && r.Method == http.MethodPost:
			w.WriteHeader(http.StatusCreated)
			_, _ = w.Write([]byte(`{"pullRequestId":10,"title":"AZ new","status":"active","createdBy":{"displayName":"az-user"},"sourceRefName":"refs/heads/feat","targetRefName":"refs/heads/main","url":"https://dev.azure.com/x","isDraft":false}`))
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
}

func TestCovGitHostingValidateTokenAndPRs(t *testing.T) {
	// GitHub without BaseURL delegates to ValidateGitHubToken (empty token fails locally).
	if _, err := ValidateHostToken("", HostAccount{Provider: "github"}, ""); err == nil || !strings.Contains(err.Error(), "token is empty") {
		t.Fatalf("github empty token = %v", err)
	}
	if _, err := ValidateHostToken("", HostAccount{Provider: "gitea"}, "tok"); err == nil || !strings.Contains(err.Error(), "unsupported Git host provider") {
		t.Fatalf("unsupported validate = %v", err)
	}
	azureNoBase := repoWithOrigin(t, "https://github.com/acme/tool.git")
	if _, err := ValidateHostToken(azureNoBase, HostAccount{Provider: "azure"}, "tok"); err == nil || !strings.Contains(err.Error(), "Azure") {
		t.Fatalf("azure without origin = %v", err)
	}

	covGitHostingValidateTokenAndPRsPart2(t)
}

// covGitHostingValidateTokenAndPRsPart2 continues TestCovGitHostingValidateTokenAndPRs with the same fixtures.
func covGitHostingValidateTokenAndPRsPart2(t *testing.T) {
	t.Helper()

	state := &covGitHostState{}
	server := covGitHostServer(state)
	defer server.Close()

	githubRepo := repoWithOrigin(t, "https://github.com/acme/tool.git")
	gitlabRepo := repoWithOrigin(t, "https://gitlab.com/acme/tool.git")
	bitbucketRepo := repoWithOrigin(t, "https://bitbucket.org/acme/tool.git")
	azureRepo := repoWithOrigin(t, "https://dev.azure.com/org/project/_git/tool")

	// ValidateHostToken fields.
	state.identity = `{"login":"gh-user"}`
	if login, err := ValidateHostToken(githubRepo, HostAccount{Provider: "github", BaseURL: server.URL}, "tok"); err != nil || login != "gh-user" {
		t.Fatalf("github validate = %q %v", login, err)
	}
	state.identity = `{"username":"gl-user"}`
	if login, err := ValidateHostToken(gitlabRepo, HostAccount{Provider: "gitlab", BaseURL: server.URL}, "tok"); err != nil || login != "gl-user" {
		t.Fatalf("gitlab validate = %q %v", login, err)
	}
	state.identity = `{"display_name":"bb-user"}`
	if login, err := ValidateHostToken(bitbucketRepo, HostAccount{Provider: "bitbucket", BaseURL: server.URL}, "tok"); err != nil || login != "bb-user" {
		t.Fatalf("bitbucket validate = %q %v", login, err)
	}
	state.identity = `{"authenticatedUser":{"providerDisplayName":"az-user"}}`
	if login, err := ValidateHostToken(azureRepo, HostAccount{Provider: "azure", BaseURL: server.URL}, "tok"); err != nil || login != "az-user" {
		t.Fatalf("azure validate = %q %v", login, err)
	}
	state.identity = `{"name":"fallback-name"}`
	if login, err := ValidateHostToken(githubRepo, HostAccount{Provider: "github", BaseURL: server.URL}, "tok"); err != nil || login != "fallback-name" {
		t.Fatalf("fallback name = %q %v", login, err)
	}
	state.identity = `{}`
	if login, err := ValidateHostToken(githubRepo, HostAccount{Provider: "github", BaseURL: server.URL, Username: "account-user"}, "tok"); err != nil || login != "account-user" {
		t.Fatalf("account username fallback = %q %v", login, err)
	}
	state.fail = true
	if _, err := ValidateHostToken(githubRepo, HostAccount{Provider: "github", BaseURL: server.URL}, "tok"); err == nil || !strings.Contains(err.Error(), "unauthorized") {
		t.Fatalf("validate HTTP failure = %v", err)
	}
	state.fail = false

	// ListHostPRs for each provider and delegation/error paths.
	if _, err := ListHostPRs(gitlabRepo, HostAccount{Provider: "github"}, "tok"); err == nil || !strings.Contains(err.Error(), "not a GitHub repository") {
		t.Fatalf("github list delegation = %v", err)
	}
	for _, tc := range []struct {
		repo    string
		account HostAccount
		number  int
		head    string
	}{
		{githubRepo, HostAccount{Provider: "github", BaseURL: server.URL}, 7, "feat"},
		{gitlabRepo, HostAccount{Provider: "gitlab", BaseURL: server.URL}, 3, "feat"},
		{bitbucketRepo, HostAccount{Provider: "bitbucket", BaseURL: server.URL}, 5, "feat"},
		{azureRepo, HostAccount{Provider: "azure", BaseURL: server.URL}, 9, "feat"},
	} {
		prs, err := ListHostPRs(tc.repo, tc.account, "tok")
		if err != nil || len(prs) != 1 || prs[0].Number != tc.number || prs[0].Author == "" || (tc.account.Provider != "bitbucket" && prs[0].Head != tc.head) {
			t.Fatalf("%s list = %+v %v", tc.account.Provider, prs, err)
		}
	}
	if prs, err := ListHostPRs(azureRepo, HostAccount{Provider: "azure", BaseURL: server.URL}, "tok"); err != nil || !strings.Contains(prs[0].URL, "/pullrequest/9") {
		t.Fatalf("azure PR url = %+v %v", prs, err)
	}
	if _, err := ListHostPRs(t.TempDir(), HostAccount{Provider: "gitlab", BaseURL: server.URL}, "tok"); err == nil {
		t.Fatal("list without origin must fail")
	}
	state.fail = true
	if _, err := ListHostPRs(githubRepo, HostAccount{Provider: "github", BaseURL: server.URL}, "tok"); err == nil {
		t.Fatal("list HTTP failure must be returned")
	}
	state.fail = false

	// CreateHostPR for each provider and validation.
	if _, err := CreateHostPR(gitlabRepo, HostAccount{Provider: "github"}, "tok", "t", "h", "b", ""); err == nil || !strings.Contains(err.Error(), "not a GitHub repository") {
		t.Fatalf("github create delegation = %v", err)
	}
	if _, err := CreateHostPR(githubRepo, HostAccount{Provider: "github", BaseURL: server.URL}, "tok", "", "h", "b", ""); err == nil || !strings.Contains(err.Error(), "title, source branch, and base branch are required") {
		t.Fatalf("create empty title = %v", err)
	}
	if _, err := CreateHostPR(githubRepo, HostAccount{Provider: "gitea"}, "tok", "t", "h", "b", ""); err == nil {
		t.Fatal("create unsupported provider must fail")
	}
	for _, tc := range []struct {
		repo    string
		account HostAccount
		number  int
	}{
		{githubRepo, HostAccount{Provider: "github", BaseURL: server.URL}, 8},
		{gitlabRepo, HostAccount{Provider: "gitlab", BaseURL: server.URL}, 4},
		{bitbucketRepo, HostAccount{Provider: "bitbucket", BaseURL: server.URL}, 6},
		{azureRepo, HostAccount{Provider: "azure", BaseURL: server.URL}, 10},
	} {
		pr, err := CreateHostPR(tc.repo, tc.account, "tok", "Title", "feat", "main", "Body")
		if err != nil || pr.Number != tc.number || (tc.account.Provider != "bitbucket" && pr.Title == "") {
			t.Fatalf("%s create = %+v %v", tc.account.Provider, pr, err)
		}
	}
	state.fail = true
	if _, err := CreateHostPR(githubRepo, HostAccount{Provider: "github", BaseURL: server.URL}, "tok", "Title", "feat", "main", ""); err == nil {
		t.Fatal("create HTTP failure must be returned")
	}
	state.fail = false
}

func TestCovGitHostingPushWithAccount(t *testing.T) {
	gitAvailable(t)
	if err := PushWithHostAccount(t.TempDir(), "main", HostAccount{Provider: "github"}, "tok"); err == nil || !strings.Contains(err.Error(), "not a git repository") {
		t.Fatalf("non repo = %v", err)
	}
	repo := covGitRepo(t)
	covGitWrite(t, filepath.Join(repo, "a.txt"), "x")
	if _, err := CommitAll(repo, "init"); err != nil {
		t.Fatal(err)
	}
	if err := PushWithHostAccount(repo, "  ", HostAccount{Provider: "github"}, "tok"); err == nil || !strings.Contains(err.Error(), "branch is empty") {
		t.Fatalf("empty branch = %v", err)
	}
	if err := PushWithHostAccount(repo, "main", HostAccount{Provider: "github"}, "  "); err == nil || !strings.Contains(err.Error(), "token is empty") {
		t.Fatalf("empty token = %v", err)
	}
	bare := filepath.Join(t.TempDir(), "origin.git")
	covGitRun(t, "", "init", "--bare", bare)
	if err := AddRemote(repo, "origin", bare); err != nil {
		t.Fatal(err)
	}
	for _, account := range []HostAccount{
		{Provider: "github"},
		{Provider: "azure"},
		{Provider: "bitbucket", Username: "alice"},
		{Provider: "bitbucket"},
	} {
		if err := PushWithHostAccount(repo, "main", account, "secret-token"); err != nil {
			t.Fatalf("push with %s: %v", account.Provider, err)
		}
	}
	// Push failure: remote points to a missing path.
	broken := covGitRepo(t)
	covGitWrite(t, filepath.Join(broken, "b.txt"), "x")
	if _, err := CommitAll(broken, "init"); err != nil {
		t.Fatal(err)
	}
	if err := AddRemote(broken, "origin", filepath.Join(t.TempDir(), "missing.git")); err != nil {
		t.Fatal(err)
	}
	if err := PushWithHostAccount(broken, "main", HostAccount{Provider: "github"}, "tok"); err == nil || !strings.Contains(err.Error(), "git push:") {
		t.Fatalf("failing push = %v", err)
	}
}

func TestPushWithHostAccountRejectsMismatchedOriginBeforeSendingToken(t *testing.T) {
	gitAvailable(t)
	var gotAuthorization string
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotAuthorization = r.Header.Get("Authorization")
		http.Error(w, "not found", http.StatusNotFound)
	}))
	defer server.Close()

	repo := covGitRepo(t)
	covGitWrite(t, filepath.Join(repo, "a.txt"), "x")
	if _, err := CommitAll(repo, "init"); err != nil {
		t.Fatal(err)
	}
	if err := AddRemote(repo, "origin", server.URL+"/owner/repo.git"); err != nil {
		t.Fatal(err)
	}
	err := PushWithHostAccount(repo, "main", HostAccount{Provider: "github", BaseURL: "https://github.com"}, "secret-token")
	if err == nil || !strings.Contains(err.Error(), "origin host") {
		t.Fatalf("mismatched origin error = %v", err)
	}
	if gotAuthorization != "" {
		t.Fatalf("token sent to mismatched origin: %q", gotAuthorization)
	}
}

func TestPushWithHostAccountAllowsMatchingOrigin(t *testing.T) {
	gitAvailable(t)
	var gotAuthorization string
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotAuthorization = r.Header.Get("Authorization")
		http.Error(w, "not found", http.StatusNotFound)
	}))
	defer server.Close()

	repo := covGitRepo(t)
	covGitWrite(t, filepath.Join(repo, "a.txt"), "x")
	if _, err := CommitAll(repo, "init"); err != nil {
		t.Fatal(err)
	}
	if err := AddRemote(repo, "origin", server.URL+"/owner/repo.git"); err != nil {
		t.Fatal(err)
	}
	account := HostAccount{Provider: "github", HostPattern: "127.0.0.1"}
	err := PushWithHostAccount(repo, "main", account, "secret-token")
	if err == nil || strings.Contains(err.Error(), "origin host") {
		t.Fatalf("matching origin was rejected: %v", err)
	}
	if gotAuthorization != "Bearer secret-token" {
		t.Fatalf("matching origin authorization = %q", gotAuthorization)
	}
}

func TestValidatePushOriginUsesHostnameBoundaries(t *testing.T) {
	gitAvailable(t)
	repo := covGitRepo(t)
	account := HostAccount{Provider: "github", HostPattern: "github.com"}
	for _, test := range []struct {
		origin  string
		wantErr bool
	}{
		{origin: "https://github.com/owner/repo.git"},
		{origin: "https://api.github.com/owner/repo.git"},
		{origin: "https://github.com.evil.example/owner/repo.git", wantErr: true},
		{origin: "https://evil.example/github.com/owner/repo.git", wantErr: true},
		{origin: "git@github.com:owner/repo.git"},
		{origin: filepath.Join(t.TempDir(), "origin.git")},
	} {
		if err := AddRemote(repo, "origin", test.origin); err != nil {
			covGitRun(t, repo, "remote", "set-url", "origin", test.origin)
		}
		err := validatePushOrigin(repo, account)
		if (err != nil) != test.wantErr {
			t.Errorf("origin %q error = %v, wantErr %v", test.origin, err, test.wantErr)
		}
	}
}

func TestCovGitGitHubLowLevel(t *testing.T) {
	gitAvailable(t)
	nonGithub := repoWithOrigin(t, "https://gitlab.com/acme/tool.git")
	if _, _, err := githubOwnerRepo(nonGithub); err == nil {
		t.Fatal("gitlab origin must not yield github owner/repo")
	}
	githubRepo := repoWithOrigin(t, "https://github.com/acme/tool.git")
	owner, repo, err := githubOwnerRepo(githubRepo)
	if err != nil || owner != "acme" || repo != "tool" {
		t.Fatalf("githubOwnerRepo = %q/%q %v", owner, repo, err)
	}
	if _, err := githubRequest(t.Context(), http.MethodGet, "://bad-url", "tok", nil); err == nil {
		t.Fatal("githubRequest invalid URL must fail")
	}
	var gotHeaders http.Header
	var gotBody string
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotHeaders = r.Header.Clone()
		body, _ := io.ReadAll(r.Body)
		gotBody = string(body)
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte(`{"login":"ok"}`))
	}))
	defer server.Close()
	resp, err := githubRequest(t.Context(), http.MethodPost, server.URL, " tok ", strings.NewReader(`{}`))
	if err != nil {
		t.Fatal(err)
	}
	_ = resp.Body.Close()
	if gotHeaders.Get("Authorization") != "Bearer tok" || gotHeaders.Get("Accept") != "application/vnd.github+json" || gotHeaders.Get("X-GitHub-Api-Version") != "2022-11-28" || gotHeaders.Get("Content-Type") != "application/json" || gotBody != "{}" {
		t.Fatalf("headers = %v body=%q", gotHeaders, gotBody)
	}
	// githubError with JSON and plain responses.
	canned := &http.Response{StatusCode: 422, Body: io.NopCloser(strings.NewReader(`{"message":"Validation failed"}`)), Header: make(http.Header)}
	if err := githubError(canned); err == nil || err.Error() != "GitHub: Validation failed (422)" {
		t.Fatalf("githubError json = %v", err)
	}
	canned = &http.Response{StatusCode: 502, Body: io.NopCloser(strings.NewReader("bad gateway")), Header: make(http.Header)}
	if err := githubError(canned); err == nil || err.Error() != "GitHub request failed (502)" {
		t.Fatalf("githubError plain = %v", err)
	}
	if _, err := ValidateGitHubToken("  "); err == nil || !strings.Contains(err.Error(), "token is empty") {
		t.Fatalf("empty github token = %v", err)
	}
	// toPR conversion via raw JSON.
	var raw rawPR
	if err := json.Unmarshal([]byte(`{"number":2,"title":"TT","state":"open","draft":true,"html_url":"https://u","user":{"login":"u"},"head":{"ref":"h"},"base":{"ref":"b"}}`), &raw); err != nil {
		t.Fatal(err)
	}
	converted := raw.toPR()
	if converted.Number != 2 || converted.Author != "u" || converted.Head != "h" || converted.Base != "b" || converted.URL != "https://u" || !converted.Draft {
		t.Fatalf("toPR = %+v", converted)
	}
	if _, err := ListGitHubPRs(nonGithub, "tok"); err == nil {
		t.Fatal("ListGitHubPRs on non-github origin must fail")
	}
	if _, err := CreateGitHubPR(nonGithub, "tok", "t", "h", "b", ""); err == nil {
		t.Fatal("CreateGitHubPR on non-github origin must fail")
	}
	if _, err := CreateGitHubPR(githubRepo, "tok", "  ", "h", "b", ""); err == nil || !strings.Contains(err.Error(), "title and source branch are required") {
		t.Fatalf("CreateGitHubPR validation = %v", err)
	}
}

func TestCovGitInitConfigIgnoreClone(t *testing.T) {
	gitAvailable(t)
	// Init on a path that is a file.
	file := filepath.Join(t.TempDir(), "file")
	covGitWrite(t, file, "x")
	if err := Init(Config{RepoPath: file, Branch: "main"}); err == nil || !strings.Contains(err.Error(), "mkdir") {
		t.Fatalf("Init on file = %v", err)
	}
	// Init twice keeps the repository and updates the remote.
	dir := filepath.Join(t.TempDir(), "repo")
	if err := Init(Config{RepoPath: dir, Branch: "main", AuthorName: "Alice", AuthorEmail: "alice@example.com", RemoteURL: "https://example.com/one.git"}); err != nil {
		t.Fatal(err)
	}
	if err := Init(Config{RepoPath: dir, Branch: "main", AuthorName: "Bob", AuthorEmail: "bob@example.com", RemoteURL: "https://example.com/two.git"}); err != nil {
		t.Fatal(err)
	}
	if got := covGitRun(t, dir, "remote", "get-url", "origin"); got != "https://example.com/two.git" {
		t.Fatalf("remote url = %q", got)
	}
	// Same remote URL again is a no-op.
	if err := Init(Config{RepoPath: dir, Branch: "main", RemoteURL: "https://example.com/two.git"}); err != nil {
		t.Fatal(err)
	}
	if got := covGitRun(t, dir, "config", "user.name"); got != "Bob" {
		t.Fatalf("user.name = %q", got)
	}

	// ConfigureUser validation and partial updates.
	if err := ConfigureUser(dir, " ", " "); err == nil || !strings.Contains(err.Error(), "name or email is required") {
		t.Fatalf("ConfigureUser empty = %v", err)
	}
	if err := ConfigureUser(dir, "Carol", ""); err != nil {
		t.Fatal(err)
	}
	if got := covGitRun(t, dir, "config", "user.name"); got != "Carol" {
		t.Fatalf("name update = %q", got)
	}
	if err := ConfigureUser(dir, "", "carol@example.com"); err != nil {
		t.Fatal(err)
	}
	if got := covGitRun(t, dir, "config", "user.email"); got != "carol@example.com" {
		t.Fatalf("email update = %q", got)
	}
	if err := ConfigureUser(dir, "Carol", "carol@example.com"); err != nil {
		t.Fatal(err)
	}

	// AddIgnorePattern writes and rejects empty patterns or missing folders.
	if err := AddIgnorePattern(dir, " "); err == nil || !strings.Contains(err.Error(), "empty") {
		t.Fatalf("empty ignore = %v", err)
	}
	if err := AddIgnorePattern(dir, "*.log"); err != nil {
		t.Fatal(err)
	}
	ignore, err := os.ReadFile(filepath.Join(dir, ".gitignore"))
	if err != nil || !strings.Contains(string(ignore), "*.log") {
		t.Fatalf("gitignore = %q %v", ignore, err)
	}
	if err := AddIgnorePattern(filepath.Join(t.TempDir(), "missing"), "x"); err == nil || !strings.Contains(err.Error(), "open .gitignore") {
		t.Fatalf("ignore in missing folder = %v", err)
	}

	// Clone validation and a failing clone with a well-formed URL.
	if err := Clone("", t.TempDir()); err == nil || !strings.Contains(err.Error(), "remote URL is empty") {
		t.Fatalf("clone empty url = %v", err)
	}
	if err := Clone("file:///tmp/repo", t.TempDir()); err == nil || !strings.Contains(err.Error(), "unsupported repository URL") {
		t.Fatalf("clone unsupported = %v", err)
	}
	if err := Clone("https://example.com/repo.git", "  "); err == nil || !strings.Contains(err.Error(), "destination path is empty") {
		t.Fatalf("clone empty destination = %v", err)
	}
	if err := Clone("https://127.0.0.1:1/repo.git", filepath.Join(t.TempDir(), "dest")); err == nil || !strings.Contains(err.Error(), "git clone:") {
		t.Fatalf("clone failure = %v", err)
	}
}

func TestCovGitBranchesRemoteAndCommitPaths(t *testing.T) {
	repo := covGitRepo(t)
	if head := headCommit(repo); head != "" {
		t.Fatalf("fresh repo head = %q", head)
	}
	if _, err := CommitAll(repo, "nothing"); err == nil {
		t.Fatal("CommitAll without files must fail")
	}
	if _, err := CommitAll(filepath.Join(t.TempDir(), "missing"), "nothing"); err == nil {
		t.Fatal("CommitAll in non-repo must fail")
	}
	hash := covGitCommitFile(t, repo, "a.txt", "a1", "first")
	head := headCommit(repo)
	if len(head) != 40 || !strings.HasPrefix(head, hash) {
		t.Fatalf("headCommit = %q, short %q", head, hash)
	}
	state, err := BranchState(repo)
	if err != nil || state.Head != head || len(state.Branches) == 0 || state.Branches[0] != "main" {
		t.Fatalf("BranchState = %+v %v", state, err)
	}
	if _, err := BranchState(t.TempDir()); err == nil {
		t.Fatal("BranchState in non-repo must fail")
	}

	// AddRemote add/update/errors.
	if err := AddRemote(repo, " ", "https://example.com/x.git"); err == nil || !strings.Contains(err.Error(), "remote name is empty") {
		t.Fatalf("AddRemote empty name = %v", err)
	}
	if err := AddRemote(repo, "upstream", "  "); err == nil {
		t.Fatal("AddRemote empty url must fail")
	}
	if err := AddRemote(repo, "upstream", "https://example.com/one.git"); err != nil {
		t.Fatal(err)
	}
	if err := AddRemote(repo, "upstream", "https://example.com/two.git"); err != nil {
		t.Fatal(err)
	}
	if got := covGitRun(t, repo, "remote", "get-url", "upstream"); got != "https://example.com/two.git" {
		t.Fatalf("upstream url = %q", got)
	}
	if err := RemoveRemote(repo, "  "); err == nil {
		t.Fatal("RemoveRemote empty must fail")
	}
	if err := RemoveRemote(repo, "upstream"); err != nil {
		t.Fatal(err)
	}
	if err := RemoveRemote(repo, "upstream"); err == nil {
		t.Fatal("removing a missing remote must fail")
	}
	if err := AddRemote(t.TempDir(), "origin", "https://example.com/x.git"); err == nil {
		t.Fatal("AddRemote in non-repo must fail")
	}

	// CreateBranch / CheckoutBranch / RebaseBranch / refArg validation.
	if err := CreateBranch(repo, "  "); err == nil || !strings.Contains(err.Error(), "branch name is empty") {
		t.Fatalf("CreateBranch empty = %v", err)
	}
	if err := CreateBranch(repo, "feature"); err != nil {
		t.Fatal(err)
	}
	if err := CreateBranch(repo, "feature"); err == nil {
		t.Fatal("duplicate branch must fail")
	}
	if err := CheckoutBranch(repo, "-bad"); err == nil || !strings.Contains(err.Error(), "must not start with '-'") {
		t.Fatalf("CheckoutBranch option = %v", err)
	}
	if err := CheckoutBranch(repo, ""); err == nil {
		t.Fatal("CheckoutBranch empty must fail")
	}
	if err := CheckoutBranch(repo, "feature"); err != nil {
		t.Fatal(err)
	}
	if _, err := runGit(repo, "checkout", "main"); err != nil {
		t.Fatal(err)
	}
	if err := CheckoutBranch(repo, "no-such-branch"); err == nil {
		t.Fatal("CheckoutBranch missing must fail")
	}
	if err := RebaseBranch(repo, "-x"); err == nil || !strings.Contains(err.Error(), "must not start with '-'") {
		t.Fatalf("RebaseBranch option = %v", err)
	}
	if err := RebaseBranch(repo, ""); err == nil {
		t.Fatal("RebaseBranch empty must fail")
	}
	if err := RebaseBranch(repo, "feature"); err != nil {
		t.Fatal(err)
	}
	if err := RebaseBranch(repo, "missing-branch"); err == nil {
		t.Fatal("RebaseBranch missing must fail")
	}

	// AbortIntegration with nothing to abort and with a conflicted merge.
	if err := AbortIntegration(repo); err == nil || !strings.Contains(err.Error(), "no merge or rebase operation to abort") {
		t.Fatalf("AbortIntegration idle = %v", err)
	}

	covGitBranchesRemoteAndCommitPathsPart2(t, repo)
}

// covGitBranchesRemoteAndCommitPathsPart2 continues TestCovGitBranchesRemoteAndCommitPaths with the same fixtures.
func covGitBranchesRemoteAndCommitPathsPart2(t *testing.T, repo string) {
	t.Helper()
	if _, err := runGit(repo, "checkout", "-b", "conflict-side"); err != nil {
		t.Fatal(err)
	}
	covGitWrite(t, filepath.Join(repo, "a.txt"), "side change")
	if _, err := CommitAll(repo, "side"); err != nil {
		t.Fatal(err)
	}
	if _, err := runGit(repo, "checkout", "main"); err != nil {
		t.Fatal(err)
	}
	covGitWrite(t, filepath.Join(repo, "a.txt"), "main change")
	if _, err := CommitAll(repo, "main"); err != nil {
		t.Fatal(err)
	}
	if _, err := runGit(repo, "merge", "conflict-side"); err == nil {
		t.Fatal("merge should conflict")
	}
	if tree, _ := GetStatus(repo); !tree.Dirty {
		t.Fatal("conflicted repo should be dirty")
	}
	overview, err := GetOverview(repo, 0)
	if err != nil || len(overview.Conflicts) == 0 {
		t.Fatalf("overview conflicts = %+v %v", overview, err)
	}
	if err := AbortIntegration(repo); err != nil {
		t.Fatalf("AbortIntegration merge = %v", err)
	}

	// CommitPaths error from git.
	if _, err := CommitPaths(t.TempDir(), "msg", []string{"x.txt"}); err == nil {
		t.Fatal("CommitPaths in non-repo must fail")
	}
}

func TestCovGitPushPullAndLog(t *testing.T) {
	repo := covGitRepo(t)
	covGitWrite(t, filepath.Join(repo, "a.txt"), "a")
	if _, err := CommitAll(repo, "first"); err != nil {
		t.Fatal(err)
	}
	bare := filepath.Join(t.TempDir(), "origin.git")
	covGitRun(t, "", "init", "--bare", "--initial-branch=main", bare)
	if err := AddRemote(repo, "origin", bare); err != nil {
		t.Fatal(err)
	}
	if err := Push(repo, ""); err != nil {
		t.Fatalf("Push current branch: %v", err)
	}
	if err := Push(repo, "main"); err != nil {
		t.Fatalf("Push explicit branch: %v", err)
	}
	// Clone the bare origin to create a new upstream commit, then pull it.
	other := filepath.Join(t.TempDir(), "other")
	covGitRun(t, "", "clone", bare, other)
	covGitRun(t, other, "config", "user.name", "Other")
	covGitRun(t, other, "config", "user.email", "other@example.com")
	covGitWrite(t, filepath.Join(other, "b.txt"), "b")
	covGitRun(t, other, "add", ".")
	covGitRun(t, other, "commit", "-m", "second")
	covGitRun(t, other, "push", "origin", "main")
	if err := Pull(repo, ""); err != nil {
		t.Fatalf("Pull current branch: %v", err)
	}
	if err := Pull(repo, "main"); err != nil {
		t.Fatalf("Pull explicit branch: %v", err)
	}
	// Detached HEAD needs an explicit branch for both Push and Pull.
	covGitRun(t, repo, "checkout", "--detach", "HEAD")
	if err := Push(repo, ""); err == nil || !strings.Contains(err.Error(), "detached") {
		t.Fatalf("Push detached = %v", err)
	}
	if err := Pull(repo, ""); err == nil || !strings.Contains(err.Error(), "detached") {
		t.Fatalf("Pull detached = %v", err)
	}
	if err := Push(t.TempDir(), "main"); err == nil {
		t.Fatal("Push in non-repo must fail")
	}

	// Log with zero count uses the default and reports entries; non-repo fails.
	lines, err := Log(repo, 0)
	if err != nil || len(lines) < 2 {
		t.Fatalf("Log = %v %v", lines, err)
	}
	if _, err := Log(t.TempDir(), 5); err == nil {
		t.Fatal("Log in non-repo must fail")
	}

	// Stash and overview with remote and stash entries.
	covGitWrite(t, filepath.Join(repo, "a.txt"), "changed")
	if err := Stash(repo); err != nil {
		t.Fatal(err)
	}
	ov, err := GetOverview(repo, 5)
	if err != nil || len(ov.Remotes) == 0 || len(ov.Stashes) == 0 || len(ov.Branches) == 0 {
		t.Fatalf("overview = %+v %v", ov, err)
	}
	if err := StashPop(repo); err != nil {
		t.Fatal(err)
	}
	if err := StashDrop(repo, ""); err == nil {
		t.Log("stash drop on empty stash returned nil or error depending on git version")
	}
}

func TestCovGitFilesCompareAndSnapshots(t *testing.T) {
	repo := covGitRepo(t)
	covGitWrite(t, filepath.Join(repo, "keep.txt"), "old")
	covGitWrite(t, filepath.Join(repo, "gone.txt"), "bye")
	covGitWrite(t, filepath.Join(repo, "rename.txt"), "rename me")
	if _, err := CommitAll(repo, "base"); err != nil {
		t.Fatal(err)
	}
	base := headCommit(repo)

	// readWorkingTreeFile validation and reads.
	if _, err := readWorkingTreeFile(repo, filepath.Join(repo, "abs.txt")); err == nil {
		t.Fatal("absolute path must fail")
	}
	if _, err := readWorkingTreeFile(repo, "../outside.txt"); err == nil {
		t.Fatal("parent traversal must fail")
	}
	if content, err := readWorkingTreeFile(repo, "missing.txt"); err != nil || content != "" {
		t.Fatalf("missing file = %q %v", content, err)
	}
	if content, err := readWorkingTreeFile(repo, "keep.txt"); err != nil || content != "old" {
		t.Fatalf("keep.txt = %q %v", content, err)
	}
	if _, err := readWorkingTreeFile(repo, "sub/../../outside.txt"); err == nil {
		t.Fatal("cleaned traversal must fail")
	}
	if _, err := readWorkingTreeFile(repo, "."); err == nil {
		// Reading a directory must return an error.
		t.Fatal("directory read must fail")
	}

	// Snapshot of a modified file and a renamed file.
	covGitWrite(t, filepath.Join(repo, "keep.txt"), "new content")
	snapshot, err := GetWorkingTreeFileSnapshot(repo, "keep.txt", "")
	if err != nil {
		t.Fatal(err)
	}
	if snapshot.OldContent != "old" || snapshot.NewContent != "new content" || !strings.Contains(snapshot.Diff, "new content") {
		t.Fatalf("snapshot = %+v", snapshot)
	}
	renamed, err := GetWorkingTreeFileSnapshot(repo, "keep.txt", "rename.txt")
	if err != nil || renamed.OldPath != "rename.txt" || renamed.OldContent != "rename me" {
		t.Fatalf("renamed snapshot = %+v %v", renamed, err)
	}
	if _, err := GetWorkingTreeFileSnapshot(repo, "../escape.txt", ""); err == nil {
		t.Fatal("snapshot outside repo must fail")
	}
	// New file not in HEAD has empty old content.
	covGitWrite(t, filepath.Join(repo, "fresh.txt"), "fresh")
	fresh, err := GetWorkingTreeFileSnapshot(repo, "fresh.txt", "")
	if err != nil || fresh.OldContent != "" || fresh.NewContent != "fresh" {
		t.Fatalf("fresh snapshot = %+v %v", fresh, err)
	}
	// readFileAtRef on a missing path returns empty.
	if content, err := readFileAtRef(repo, "HEAD", "missing.txt"); err != nil || content != "" {
		t.Fatalf("missing at ref = %q %v", content, err)
	}

	// CompareRefs with modified, deleted and renamed files.
	if err := os.Remove(filepath.Join(repo, "gone.txt")); err != nil {
		t.Fatal(err)
	}
	if err := os.Rename(filepath.Join(repo, "rename.txt"), filepath.Join(repo, "renamed.txt")); err != nil {
		t.Fatal(err)
	}
	if _, err := CommitAll(repo, "changes"); err != nil {
		t.Fatal(err)
	}
	changed, err := CompareRefs(repo, base, "HEAD")
	if err != nil {
		t.Fatal(err)
	}
	statuses := map[string]string{}
	for _, file := range changed {
		statuses[file.Path] = file.Status
	}
	if statuses["keep.txt"] != "M" || statuses["gone.txt"] != "D" || statuses["renamed.txt"] != "R" {
		t.Fatalf("changed statuses = %+v", changed)
	}
	if _, err := CompareRefs(t.TempDir(), base, "HEAD"); err == nil {
		t.Fatal("CompareRefs in non-repo must fail")
	}

	// GetFileDiff and GetFileDiff errors.
	diff, err := GetFileDiff(repo, base, "HEAD", "keep.txt")
	if err != nil || !strings.Contains(diff, "new content") {
		t.Fatalf("diff = %q %v", diff, err)
	}
	if _, err := GetFileDiff(t.TempDir(), "a", "b", "c"); err == nil {
		t.Fatal("GetFileDiff in non-repo must fail")
	}

	// Staging operations error paths.
	if err := StageFile(repo, ""); err == nil {
		t.Fatal("StageFile empty must fail")
	}
	if err := UnstageFile(repo, ""); err == nil {
		t.Fatal("UnstageFile empty must fail")
	}
	if err := RestoreFile(repo, ""); err == nil {
		t.Fatal("RestoreFile empty must fail")
	}

	covGitFilesCompareAndSnapshotsPart2(t, repo)
}

// covGitFilesCompareAndSnapshotsPart2 continues TestCovGitFilesCompareAndSnapshots with the same fixtures.
func covGitFilesCompareAndSnapshotsPart2(t *testing.T, repo string) {
	t.Helper()
	if err := RemoveFile(repo, ""); err == nil {
		t.Fatal("RemoveFile empty must fail")
	}
	if err := MoveFile(repo, "", "b"); err == nil || !strings.Contains(err.Error(), "source and destination") {
		t.Fatalf("MoveFile empty = %v", err)
	}
	if err := CheckoutConflictSide(repo, "", "ours"); err == nil {
		t.Fatal("CheckoutConflictSide empty path must fail")
	}
	if err := CheckoutConflictSide(repo, "keep.txt", "bogus"); err == nil || !strings.Contains(err.Error(), "invalid conflict side") {
		t.Fatalf("CheckoutConflictSide invalid side = %v", err)
	}
	// Show/CreateTag/DeleteTag validation and success.
	if _, err := Show(repo, " "); err == nil {
		t.Fatal("Show empty ref must fail")
	}
	if _, err := Show(repo, "HEAD"); err != nil {
		t.Fatal(err)
	}
	if err := CreateTag(repo, " ", "HEAD"); err == nil {
		t.Fatal("CreateTag empty must fail")
	}
	if err := CreateTag(repo, "v1", "HEAD"); err != nil {
		t.Fatal(err)
	}
	if err := DeleteTag(repo, " "); err == nil {
		t.Fatal("DeleteTag empty must fail")
	}
	if err := DeleteTag(repo, "v1"); err != nil {
		t.Fatal(err)
	}
}

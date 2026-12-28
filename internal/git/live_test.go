package git

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestLiveFetchAndReview(t *testing.T) {
	work, bare := newRemotePair(t)
	initial, err := LivePoll(work, nil)
	if err != nil || len(initial.Updates) != 0 {
		t.Fatal(err, initial)
	}
	other := filepath.Join(t.TempDir(), "other")
	if _, err = runGit("", "clone", "-q", bare, other); err != nil {
		t.Fatal(err)
	}
	if err = ConfigureUser(other, "Other", "other@example.com"); err != nil {
		t.Fatal(err)
	}
	for _, dir := range []string{work, other} {
		if err = os.Mkdir(filepath.Join(dir, "payments"), 0755); err != nil {
			t.Fatal(err)
		}
	}
	file := "payments/api.txt"
	head := commit(t, other, file, "new\n", "service update")
	if _, err = runGit(other, "push", "origin", "main", "main:feature"); err != nil {
		t.Fatal(err)
	}
	writeFile(t, filepath.Join(work, file), "local")
	next, err := LivePoll(work, initial.Refs)
	if err != nil || len(next.Updates) != 2 {
		t.Fatal(err, next)
	}
	for _, item := range next.Updates {
		if item.Head != head || item.Author != "Other" || len(item.Files) != 1 || item.Files[0] != file || len(item.Overlap) != 1 || item.New != (item.Branch == "feature") {
			t.Fatal(item)
		}
		diff, err := LiveDetails(work, item.Base, head)
		if err != nil || !strings.Contains(diff, "+new") {
			t.Fatal(diff, err)
		}
	}
	if err = LivePull(work, "main", head); err == nil {
		t.Fatal("dirty pull allowed")
	}
	if err = os.Remove(filepath.Join(work, file)); err != nil {
		t.Fatal(err)
	}
	if err = LivePull(work, "main", head); err != nil {
		t.Fatal(err)
	}
	again, err := LivePoll(work, next.Refs)
	if err != nil || len(again.Updates) > 0 {
		t.Fatal(again, err)
	}
}
func TestLiveActors(t *testing.T) {
	for host, body := range map[string]string{
		"github.com": `[{"type":"PushEvent","actor":{"login":"dev"},"payload":{"head":"abc","ref":"refs/heads/main"}}]`,
		"gitlab.com": `[{"author_username":"dev","push_data":{"ref_type":"branch","ref":"main","commit_to":"abc"}}]`,
	} {
		events := decodeLiveActors(host, strings.NewReader(body))
		if len(events) != 1 || events[0].Login != "dev" || events[0].Head != "abc" || events[0].Branch != "main" {
			t.Fatal(events)
		}
	}
}

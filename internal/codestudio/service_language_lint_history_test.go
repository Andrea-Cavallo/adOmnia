package codestudio

import (
	"fmt"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Andrea-Cavallo/adOmnia/internal/ide/lint"
)

// countingStore counts how often the history is written whole.
type countingStore struct {
	memoryStore
	saves int
}

func (s *countingStore) Save(data []byte) error {
	s.saves++
	return s.memoryStore.Save(data)
}

// applyLargeFix writes a fix of count files, each of size bytes before and after.
func applyLargeFix(t *testing.T, count, size int) (*countingStore, *LocalHistory, LanguageLintFixed) {
	t.Helper()
	store, root := &countingStore{}, t.TempDir()
	history := NewLocalHistory(store)
	fix := lint.Fix{}
	for index := range count {
		name := fmt.Sprintf("src/f%03d.rs", index)
		original := strings.Repeat("a", size)
		writeFixtureFile(t, root, name, original)
		fix.Files = append(fix.Files, lint.FixedFile{Path: filepath.Join(root, filepath.FromSlash(name)), Original: original, Fixed: strings.Repeat("b", size)})
	}
	session := Session{ID: "s1", Project: Project{RootPath: root, RealPath: root}}
	fixed, err := (&Service{history: history}).writeLintFix(session, fix)
	if err != nil {
		t.Fatal(err)
	}
	return store, history, fixed
}

func TestALargeLintFixSavesTheHistoryOnceForTheOriginalsAndOnceForTheFixes(t *testing.T) {
	store, history, fixed := applyLargeFix(t, 20, 1000)
	if store.saves != 2 || len(fixed.Files) != 20 || len(fixed.WithoutHistory) != 0 {
		t.Fatalf("saves = %d, fixed = %+v", store.saves, fixed)
	}
	if revisions, err := history.List("s1", "src/f007.rs"); err != nil || len(revisions) != 2 || revisions[0].Label != "Lint fixes" || revisions[1].Label != "Before lint fixes" {
		t.Fatalf("revisions = %+v, %v", revisions, err)
	}
}

func TestALargeLintFixSaysWhichOriginalsAreNotKept(t *testing.T) {
	const size = maxHistoryRevisionBytes
	for name, test := range map[string]struct{ files, missing int }{
		"originals fit, fixes do not": {files: 10},
		"originals do not fit":        {files: 20, missing: 20 - maxHistoryTotalBytes/size},
	} {
		t.Run(name, func(t *testing.T) {
			_, history, fixed := applyLargeFix(t, test.files, size)
			if len(fixed.WithoutHistory) != test.missing {
				t.Fatalf("without history = %q", fixed.WithoutHistory)
			}
			missing := map[string]bool{}
			for _, file := range fixed.WithoutHistory {
				missing[file] = true
			}
			for _, file := range fixed.Files {
				revisions, err := history.List("s1", file)
				kept := len(revisions) == 1 && revisions[0].Label == "Before lint fixes"
				if err != nil || kept == missing[file] {
					t.Errorf("%s: revisions %+v, missing %v, %v", file, revisions, missing[file], err)
				}
			}
		})
	}
}

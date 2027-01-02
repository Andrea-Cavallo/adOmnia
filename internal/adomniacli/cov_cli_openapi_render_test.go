package adomniacli

import (
	"bytes"
	"encoding/json"
	"errors"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Andrea-Cavallo/adOmnia/internal/oassync"
)

func TestCovCLIOpenAPIRendersEveryDiffSection(t *testing.T) {
	diff := oassync.SpecDiff{
		Collection: "Pets", Source: "current.json",
		Added:   []oassync.Change{{Operation: "GET /new"}},
		Changed: []oassync.Change{{Operation: "GET /pets"}},
		Moved:   []oassync.Change{{Operation: "GET /moved", From: "GET /before"}},
		Removed: []oassync.Change{{Operation: "GET /removed"}},
		Unlinked: []string{
			"Orphan", "Other",
		},
	}
	report, err := renderOpenAPIDiff(diff, "cli")
	if err != nil {
		t.Fatal(err)
	}
	want := "Pets has drifted from current.json\n" +
		"\nNew in the spec (1)\n  + GET /new\n" +
		"\nChanged (1)\n  ~ GET /pets\n" +
		"\nMoved (1)\n  > GET /moved (was GET /before)\n" +
		"\nRemoved from the spec (1)\n  - GET /removed\n" +
		"\nRequests not linked to an operation (2): Orphan, Other\n" +
		"\nReview and apply the changes in adOmnia before committing them.\n"
	if string(report) != want {
		t.Fatalf("report:\n%s\nwant:\n%s", report, want)
	}

	inSync, err := renderOpenAPIDiff(oassync.SpecDiff{Collection: "Pets", Source: "current.json", InSync: true}, "cli")
	if err != nil || string(inSync) != "Pets is in sync with current.json\n" {
		t.Fatalf("in-sync report = %q, %v", inSync, err)
	}
	jsonReport, err := renderOpenAPIDiff(diff, "json")
	if err != nil || !json.Valid(bytes.TrimSpace(jsonReport)) || !bytes.HasSuffix(jsonReport, []byte("\n")) {
		t.Fatalf("JSON report = %q, %v", jsonReport, err)
	}
	if _, err := renderOpenAPIDiff(diff, "xml"); err == nil || !strings.Contains(err.Error(), `unknown reporter "xml"`) {
		t.Fatalf("unknown reporter error = %v", err)
	}
}

type covCLIOpenAPIWriterFunc func([]byte) (int, error)

func (write covCLIOpenAPIWriterFunc) Write(data []byte) (int, error) {
	return write(data)
}

func TestCovCLIOpenAPIEmitReportHandlesFilesAndWriterFailures(t *testing.T) {
	report := []byte("report\n")
	path := filepath.Join(t.TempDir(), "report.txt")
	if err := emitOpenAPIReport(report, path, io.Discard); err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(path)
	if err != nil || !bytes.Equal(data, report) {
		t.Fatalf("file report = %q, %v", data, err)
	}
	if err := emitOpenAPIReport(report, t.TempDir(), io.Discard); err == nil {
		t.Fatal("writing over a directory must fail")
	}

	var stdout bytes.Buffer
	if err := emitOpenAPIReport(report, "", &stdout); err != nil || !bytes.Equal(stdout.Bytes(), report) {
		t.Fatalf("stdout report = %q, %v", stdout.Bytes(), err)
	}
	if err := emitOpenAPIReport(report, "", covCLIOpenAPIWriterFunc(func(data []byte) (int, error) {
		return len(data) - 1, nil
	})); !errors.Is(err, io.ErrShortWrite) {
		t.Fatalf("short write error = %v", err)
	}
	writeErr := errors.New("write failed")
	if err := emitOpenAPIReport(report, "", covCLIOpenAPIWriterFunc(func([]byte) (int, error) {
		return 0, writeErr
	})); !errors.Is(err, writeErr) {
		t.Fatalf("writer error = %v", err)
	}
}

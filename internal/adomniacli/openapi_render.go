package adomniacli

import (
	"fmt"
	"io"
	"os"
	"strings"

	"github.com/Andrea-Cavallo/adOmnia/internal/jsonutil"
	"github.com/Andrea-Cavallo/adOmnia/internal/oassync"
)

const openAPIUsage = `adOmnia OpenAPI tools

Usage:
  adomnia openapi check <collection-folder> [--source <url-or-file> | --spec <file>] [flags]

Exit codes:
  0  the spec matches the last-applied snapshot
  1  the spec differs; the report is still written
  2  the check could not run
`

const openAPICheckUsage = `Usage:
  adomnia openapi check <collection-folder> [--source <url-or-file> | --spec <file>] [flags]

Flags:
  --workspace <dir>       Root for the collection and relative spec paths (default .)
  --collection <target>   Collection folder, or name/ID with a local snapshot
  --source <location>     Current spec URL or file
  --spec <file>           Current local spec file instead of --source
  --source-kind <kind>    file or url; inferred from the location by default
  --pinned-version <rev>  Required revision metadata for a URL source
  --header <row>          Name=Value or Name: Value; repeatable
  --var <KEY=VALUE>       Variable for source and header templates; repeatable
  --reporter <cli|json>   Report format (default cli)
  --out <file>            Write the report to a file instead of stdout
  --insecure              Skip TLS verification for this explicit fetch

The target may be a folder or a collection name/ID with a local snapshot.

Exit codes:
  0  the spec matches the last-applied snapshot; unlinked requests are reported
  1  the spec differs; the report is still written
  2  usage, collection, source, fetch, parse, or report-writing failure

The check is read-only. Apply reviewed changes in adOmnia before committing them.
`

func renderOpenAPIDiff(diff oassync.SpecDiff, reporter string) ([]byte, error) {
	if reporter == "json" {
		data, err := jsonutil.Marshal(diff)
		if err != nil {
			return nil, fmt.Errorf("marshal drift report: %w", err)
		}
		return append(data, '\n'), nil
	}
	if reporter != "cli" {
		return nil, fmt.Errorf("unknown reporter %q (use cli or json)", reporter)
	}
	var output strings.Builder
	if diff.InSync {
		fmt.Fprintf(&output, "%s is in sync with %s\n", diff.Collection, diff.Source)
	} else {
		fmt.Fprintf(&output, "%s has drifted from %s\n", diff.Collection, diff.Source)
	}
	appendOpenAPIChanges(&output, "New in the spec", "+", diff.Added)
	appendOpenAPIChanges(&output, "Changed", "~", diff.Changed)
	appendOpenAPIChanges(&output, "Moved", ">", diff.Moved)
	appendOpenAPIChanges(&output, "Removed from the spec", "-", diff.Removed)
	if len(diff.Unlinked) > 0 {
		fmt.Fprintf(&output, "\nRequests not linked to an operation (%d): %s\n", len(diff.Unlinked), strings.Join(diff.Unlinked, ", "))
	}
	if !diff.InSync {
		fmt.Fprintln(&output, "\nReview and apply the changes in adOmnia before committing them.")
	}
	return []byte(output.String()), nil
}

func appendOpenAPIChanges(output *strings.Builder, title, mark string, changes []oassync.Change) {
	if len(changes) == 0 {
		return
	}
	fmt.Fprintf(output, "\n%s (%d)\n", title, len(changes))
	for _, change := range changes {
		if change.From != "" {
			fmt.Fprintf(output, "  %s %s (was %s)\n", mark, change.Operation, change.From)
			continue
		}
		fmt.Fprintf(output, "  %s %s\n", mark, change.Operation)
	}
}

func emitOpenAPIReport(report []byte, path string, stdout io.Writer) error {
	if path != "" {
		return os.WriteFile(path, report, 0o644) // #nosec G703 -- report path chosen by the CLI user
	}
	written, err := stdout.Write(report)
	if err == nil && written != len(report) {
		return io.ErrShortWrite
	}
	return err
}

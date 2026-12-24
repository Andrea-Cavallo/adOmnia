package remotessh

import (
	"errors"
	"fmt"
	"io/fs"
	"testing"

	"github.com/Andrea-Cavallo/adOmnia/internal/codestudio"
	"github.com/Andrea-Cavallo/adOmnia/internal/ide/sdk"
	"github.com/Andrea-Cavallo/adOmnia/internal/remotessh/protocol"
)

func TestFailureCodes(t *testing.T) {
	for want, err := range map[string]error{
		protocol.CodeConflict:    codestudio.ErrDocumentConflict,
		protocol.CodeMissingTool: fmt.Errorf("start: %w", sdk.MissingTool("no gopls")),
		protocol.CodePermission:  &fs.PathError{Op: "open", Path: "x", Err: fs.ErrPermission},
		"unsupported":            &protocol.Failure{Code: "unsupported", Message: "m"},
		"service_error":          errors.New("other"),
	} {
		if got := failureCode(err); got != want {
			t.Errorf("%v = %s, want %s", err, got, want)
		}
	}
}

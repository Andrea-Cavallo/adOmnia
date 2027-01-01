package main

import (
	"bytes"
	"strings"
	"testing"

	"github.com/Andrea-Cavallo/adOmnia/internal/adomniacli"
)

func TestRunUsageVersionAndUnknownCommand(t *testing.T) {
	tests := []struct {
		name       string
		args       []string
		wantCode   int
		wantOut    string
		wantErrOut string
	}{
		{name: "no arguments", wantCode: 2, wantErrOut: "Usage:"},
		{name: "help", args: []string{"help"}, wantCode: 0, wantOut: "adomnia run"},
		{name: "version", args: []string{"version"}, wantCode: 0, wantOut: "adOmnia " + Version},
		{name: "unknown", args: []string{"unknown"}, wantCode: 2, wantErrOut: `unknown command "unknown"`},
		{name: "lint requires a target", args: []string{"lint"}, wantCode: 2, wantErrOut: "usage: adomnia lint"},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			var stdout, stderr bytes.Buffer
			code := adomniacli.Execute(Version, test.args, strings.NewReader(""), &stdout, &stderr)
			if code != test.wantCode {
				t.Fatalf("code = %d, want %d (stderr %q)", code, test.wantCode, stderr.String())
			}
			if test.wantOut != "" && !strings.Contains(stdout.String(), test.wantOut) {
				t.Errorf("stdout = %q, want substring %q", stdout.String(), test.wantOut)
			}
			if test.wantErrOut != "" && !strings.Contains(stderr.String(), test.wantErrOut) {
				t.Errorf("stderr = %q, want substring %q", stderr.String(), test.wantErrOut)
			}
		})
	}
}

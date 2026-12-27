package k6

import (
	"bytes"
	"cmp"
	jsonv1 "encoding/json"
	"net/url"
	"slices"
	"strings"
)

const (
	maxProcessOutputBytes     = 4 * 1024 * 1024
	maxProcessOutputLineBytes = 64 * 1024
	outputNoticeReserveBytes  = 256
	outputTruncatedNotice     = "[adOmnia] output limit reached; remaining output discarded"
	longLineTruncatedNotice   = "[adOmnia] output line exceeded 64 KiB and was discarded"
)

// exec serializes Write calls for a shared comparable writer, and Cmd.Wait joins the
// copy goroutines before flush, so this buffer needs no lock of its own.
type runOutput struct {
	onLine       func(string)
	redactor     *secretRedactor
	pending      []byte
	rawBytes     int
	emittedBytes int
	discardLine  bool
	truncated    bool
	longLineSeen bool
}

func newRunOutput(onLine func(string), secrets []string) *runOutput {
	return &runOutput{onLine: onLine, redactor: newSecretRedactor(secrets)}
}

func (o *runOutput) Write(data []byte) (int, error) {
	consumed := len(data)
	for _, value := range data {
		if o.rawBytes >= maxProcessOutputBytes {
			o.truncated = true
			o.discardLine = true
			o.pending = nil
			continue
		}
		o.rawBytes++
		if o.discardLine {
			if value == '\n' {
				o.discardLine = false
			}
			continue
		}
		if value == '\n' {
			o.emitPending()
			continue
		}
		if len(o.pending) >= maxProcessOutputLineBytes {
			o.longLineSeen = true
			o.discardLine = true
			o.pending = nil
			continue
		}
		o.pending = append(o.pending, value)
	}
	return consumed, nil
}

func (o *runOutput) flush() {
	if len(o.pending) > 0 {
		o.emitPending()
	}
	o.pending = nil
	if o.longLineSeen {
		o.emit(longLineTruncatedNotice, true)
	}
	if o.truncated {
		o.emit(outputTruncatedNotice, true)
	}
}

func (o *runOutput) emitPending() {
	line := strings.TrimSuffix(string(o.pending), "\r")
	o.pending = nil
	o.emit(line, false)
}

func (o *runOutput) emit(line string, notice bool) {
	if o.onLine == nil || line == "" {
		return
	}
	line = strings.ToValidUTF8(o.redactor.Redact(line), "�")
	limit := maxProcessOutputBytes - outputNoticeReserveBytes
	if notice {
		limit = maxProcessOutputBytes
	}
	if o.emittedBytes+len(line) > limit {
		o.truncated = true
		return
	}
	o.emittedBytes += len(line)
	o.onLine(line)
}

type secretRedactor struct {
	values []string
}

func newSecretRedactor(secrets []string) *secretRedactor {
	unique := make(map[string]struct{}, len(secrets)*3)
	for _, secret := range secrets {
		if secret == "" {
			continue
		}
		for _, value := range []string{secret, url.QueryEscape(secret), url.PathEscape(secret)} {
			unique[value] = struct{}{}
		}
		for _, value := range jsonEscapedForms(secret) {
			unique[value] = struct{}{}
		}
	}
	ordered := make([]string, 0, len(unique))
	for value := range unique {
		if value != "" {
			ordered = append(ordered, value)
		}
	}
	slices.SortFunc(ordered, func(a, b string) int {
		if length := cmp.Compare(len(b), len(a)); length != 0 {
			return length
		}
		return strings.Compare(a, b)
	})
	return &secretRedactor{values: ordered}
}

func (r *secretRedactor) Redact(text string) string {
	for _, value := range r.values {
		text = strings.ReplaceAll(text, value, "[secret]")
	}
	return text
}

// JSON-escaped forms retain the v1 escaping so logs cannot bypass redaction
// through the two different HTML-escaping modes used by existing script output.
func jsonEscapedForms(secret string) []string {
	if !strings.ContainsAny(secret, "\"\\<>&\u2028\u2029") && strings.IndexFunc(secret, func(r rune) bool { return r < 0x20 }) < 0 {
		return nil
	}
	forms := make([]string, 0, 2)
	for _, escapeHTML := range []bool{true, false} {
		var buffer bytes.Buffer
		encoder := jsonv1.NewEncoder(&buffer)
		encoder.SetEscapeHTML(escapeHTML)
		if err := encoder.Encode(secret); err != nil {
			continue
		}
		encoded := strings.TrimSuffix(buffer.String(), "\n")
		forms = append(forms, encoded[1:len(encoded)-1])
	}
	return forms
}

type redactedProcessError struct {
	message string
	cause   error
}

func (e *redactedProcessError) Error() string { return e.message }
func (e *redactedProcessError) Unwrap() error { return e.cause }

func redactRunError(err error, secrets []string) error {
	if err == nil {
		return nil
	}
	message := newSecretRedactor(secrets).Redact(err.Error())
	if message == err.Error() {
		return err
	}
	return &redactedProcessError{message: message, cause: err}
}

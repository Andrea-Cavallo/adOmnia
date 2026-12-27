package agentmode

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"github.com/Andrea-Cavallo/adOmnia/internal/airedact"
)

// adapterRedactor is confined to one adapter call. Resolved credentials are
// process-local inputs and are never fields on an event or history payload.
type adapterRedactor struct {
	values  []string
	secrets []string
	err     error
}

func newAdapterRedactor(secrets []string) *adapterRedactor {
	redactor := &adapterRedactor{}
	redactor.add(secrets)
	return redactor
}

func (r *adapterRedactor) add(secrets []string) {
	if r == nil || r.err != nil {
		return
	}
	nonEmpty := len(r.values)
	for _, secret := range secrets {
		if secret == "" || secret == "[secret]" {
			continue
		}
		nonEmpty++
		if len(secret) > maxSecretBytes {
			r.err = errors.New("resolved secret exceeds the redaction safety limit")
			return
		}
	}
	if nonEmpty > maxSecrets {
		r.err = errors.New("too many resolved secrets for safe redaction")
		return
	}
	for _, secret := range secrets {
		if secret != "" && secret != "[secret]" {
			r.values = append(r.values, secret)
		}
	}
	r.secrets = normalizeSecrets(r.values)
}

func (r *adapterRedactor) validate() error {
	if r == nil {
		return nil
	}
	return r.err
}

func (r *adapterRedactor) text(value string) string {
	if r != nil && r.err != nil {
		return "[secret]"
	}
	value = strings.ToValidUTF8(value, "\uFFFD")
	if r != nil {
		for _, secret := range r.secrets {
			if secret != "" {
				value = strings.ReplaceAll(value, secret, "[secret]")
			}
		}
	}
	return airedact.Redact(value)
}

func redactedAdapterError(redactor *adapterRedactor, err error) error {
	if err == nil {
		return nil
	}
	if errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded) {
		return err
	}
	if redactor != nil && redactor.err != nil {
		return redactor.err
	}
	message := redactor.text(err.Error())
	if message == "" {
		message = "agent adapter call failed"
	}
	for _, sentinel := range []error{ErrAdapterClosed, ErrToolScope, ErrDestinationDenied, ErrApprovalDenied, ErrApprovalNotFound} {
		if errors.Is(err, sentinel) {
			return fmt.Errorf("%w: %s", sentinel, message)
		}
	}
	return errors.New(message)
}

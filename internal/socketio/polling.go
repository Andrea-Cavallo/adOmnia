package socketio

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
)

const maxPollingResponseBytes = 8192

// pollingHandshake performs only the Engine.IO 3 OPEN request. The caller upgrades that sid
// with the probe sequence before any event flows; this package does not implement a
// polling-only event transport.
func pollingHandshake(s *session, transport *http.Transport) (OpenData, *Handshake, error) {
	pollingURL := BuildPollingURL(s.baseURL, s.request.Path)
	mergeQuery(pollingURL, s.baseURL, s.request.Query)
	query := pollingURL.Query()
	query.Set("EIO", "3")
	query.Set("transport", "polling")
	query.Del("sid")
	pollingURL.RawQuery = query.Encode()

	requestCtx, cancel := context.WithTimeout(s.ctx, s.handshakeTimeout())
	defer cancel()
	target := pollingURL.String()
	if !targetURLPattern.MatchString(target) {
		return OpenData{}, nil, errInvalidTargetURL
	}
	request, err := http.NewRequestWithContext(requestCtx, http.MethodGet, target, nil)
	if err != nil {
		return OpenData{}, nil, errors.New(s.redactor.text(err.Error()))
	}
	request.Header = s.headers.Clone()
	client := &http.Client{
		Transport: transport,
		Timeout:   s.handshakeTimeout(),
		Jar:       s.request.Jar,
		CheckRedirect: func(_ *http.Request, _ []*http.Request) error {
			// Handshake credentials must not follow a redirect to another origin.
			return http.ErrUseLastResponse
		},
	}
	response, err := client.Do(request)
	if err != nil {
		handshake := s.handshake(pollingURL, response)
		if response != nil && response.Body != nil {
			_ = response.Body.Close() // a failed polling request has no session body to consume
		}
		if s.ctx.Err() != nil {
			return OpenData{}, handshake, s.ctx.Err()
		}
		message := FormatConnectionError(err, pollingURL, s.handshakeTimeout())
		return OpenData{}, handshake, fmt.Errorf("Socket.IO handshake failed: %s", message)
	}
	defer func() {
		_ = response.Body.Close() // the bounded handshake read is the only body consumer
	}()
	handshake := s.handshake(pollingURL, response)
	body, err := io.ReadAll(io.LimitReader(response.Body, maxPollingResponseBytes+1))
	if err != nil {
		return OpenData{}, handshake, fmt.Errorf("reading Socket.IO polling handshake: %w", err)
	}
	if len(body) > maxPollingResponseBytes {
		return OpenData{}, handshake, errors.New("Socket.IO polling handshake exceeds 8192 bytes")
	}
	if response.StatusCode < http.StatusOK || response.StatusCode >= http.StatusMultipleChoices {
		return OpenData{}, handshake, fmt.Errorf("Socket.IO polling handshake returned HTTP %s", response.Status)
	}
	openJSON := ParseOpenPacket(string(body))
	if openJSON == "" {
		return OpenData{}, handshake, errors.New("Socket.IO polling response contains no valid OPEN packet")
	}
	open, err := ParseOpenData([]byte(openJSON))
	if err != nil {
		return OpenData{}, handshake, err
	}
	if open.SID == "" {
		return OpenData{}, handshake, errors.New("Socket.IO polling OPEN packet has an empty session id")
	}
	return open, nil, nil
}

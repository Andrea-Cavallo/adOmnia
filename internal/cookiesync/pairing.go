package cookiesync

import (
	"context"
	"encoding/json/v2"
	"fmt"
	"net/http"
	"strings"
	"time"

	"github.com/gorilla/websocket"
)

type pairPayload struct {
	Browser     string `json:"browser"`
	ExtensionID string `json:"extensionId"`
}

func (s *Service) handlePairRequest(w http.ResponseWriter, r *http.Request) {
	var payload pairPayload
	if err := json.UnmarshalRead(http.MaxBytesReader(w, r.Body, maxPairingBodyBytes), &payload); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]any{"error": "could not read the pairing request"})
		return
	}
	browser := sanitizeLabel(payload.Browser)
	if browser == "" {
		browser = "A browser"
	}
	extensionID := sanitizeLabel(payload.ExtensionID)
	requestID, err := newRequestID()
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]any{"error": "could not start pairing"})
		return
	}
	approvalCode, err := newApprovalCode()
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]any{"error": "could not start pairing"})
		return
	}
	now := s.now()

	s.mu.Lock()
	if !s.running {
		s.mu.Unlock()
		writeJSON(w, http.StatusServiceUnavailable, map[string]any{"error": "cookie sync is not running"})
		return
	}
	if now.Before(s.cooldownUntil) {
		wait := int(s.cooldownUntil.Sub(now).Seconds()) + 1
		s.mu.Unlock()
		writeJSON(w, http.StatusTooManyRequests, map[string]any{
			"error":      "adOmnia turned down the last request; wait before asking again",
			"retryAfter": wait,
		})
		return
	}
	if s.pending != nil && now.Before(s.pending.expiresAt) {
		s.mu.Unlock()
		writeJSON(w, http.StatusConflict, map[string]any{"error": "a browser is already waiting to be approved; approve or deny it in adOmnia first"})
		return
	}
	pending := &pairing{
		id:          requestID,
		browser:     browser,
		extensionID: extensionID,
		code:        approvalCode,
		requestedAt: now,
		expiresAt:   now.Add(pairingTTL),
	}
	s.pending = pending
	s.lastContactAt = now
	s.mu.Unlock()

	s.record(LogEntry{Timestamp: now.UnixMilli(), Browser: browser, Message: "asked to connect"})
	s.publish()
	writeJSON(w, http.StatusOK, map[string]any{"requestId": requestID, "code": approvalCode, "status": "pending"})
}

func (s *Service) handlePairPoll(w http.ResponseWriter, r *http.Request) {
	requestID := strings.TrimSpace(r.URL.Query().Get("requestId"))
	if len(requestID) > 256 {
		writeJSON(w, http.StatusOK, map[string]any{"status": "expired"})
		return
	}
	now := s.now()
	s.mu.Lock()
	pending := s.pending
	if pending == nil || !constantTimeEqual(requestID, pending.id) {
		s.mu.Unlock()
		writeJSON(w, http.StatusOK, map[string]any{"status": "expired"})
		return
	}
	switch {
	case pending.denied:
		s.pending = nil
		s.mu.Unlock()
		writeJSON(w, http.StatusOK, map[string]any{"status": "denied"})
		s.publish()
	case !now.Before(pending.expiresAt):
		s.pending = nil
		s.mu.Unlock()
		writeJSON(w, http.StatusOK, map[string]any{"status": "expired"})
		s.publish()
	case pending.approved:
		if s.token == "" {
			s.mu.Unlock()
			writeJSON(w, http.StatusInternalServerError, map[string]any{"error": "could not issue the pairing token"})
			return
		}
		token := s.token
		s.pending = nil
		s.paired = true
		s.browser = pending.browser
		s.lastContactAt = now
		s.mu.Unlock()
		writeJSON(w, http.StatusOK, map[string]any{"status": "approved", "token": token})
		s.publish()
	default:
		s.mu.Unlock()
		writeJSON(w, http.StatusOK, map[string]any{"status": "pending"})
	}
}

// ApprovePairing marks the matching pending request as approved. An empty ID
// approves the currently displayed request for the local desktop prompt.
func (s *Service) ApprovePairing(requestID string) Status {
	if s == nil {
		return Status{Error: "cookie sync is unavailable"}
	}
	now := s.now()
	s.mu.Lock()
	if s.pending == nil || (requestID != "" && !constantTimeEqual(requestID, s.pending.id)) {
		status := s.statusLocked()
		s.mu.Unlock()
		return status
	}
	if !now.Before(s.pending.expiresAt) {
		s.pending = nil
		s.startErr = "the pairing request expired before approval"
		status := s.statusLocked()
		s.mu.Unlock()
		s.publish()
		return status
	}
	if !s.pending.denied {
		s.pending.approved = true
	}
	status := s.statusLocked()
	s.mu.Unlock()
	s.publish()
	return status
}

// DenyPairing refuses the matching request and starts the pairing cooldown.
func (s *Service) DenyPairing(requestID string) Status {
	if s == nil {
		return Status{Error: "cookie sync is unavailable"}
	}
	now := s.now()
	s.mu.Lock()
	if s.pending != nil && (requestID == "" || constantTimeEqual(requestID, s.pending.id)) && !s.pending.approved {
		s.pending.denied = true
		s.cooldownUntil = now.Add(pairingCooldown)
	}
	status := s.statusLocked()
	s.mu.Unlock()
	s.publish()
	return status
}

// RevokePairing rotates the capability and disconnects every paired socket.
// The new token is persisted before the result is returned; a storage failure is
// surfaced without restoring the revoked token.
func (s *Service) RevokePairing(ctx context.Context) Status {
	if s == nil {
		return Status{Error: "cookie sync is unavailable"}
	}
	if err := s.ensureHydrated(ctx); err != nil {
		return s.operationError("cookie sync settings could not be loaded")
	}
	nextToken, err := newToken()
	if err != nil {
		return s.operationError("could not rotate the pairing token")
	}
	s.mu.Lock()
	s.token = nextToken
	s.paired = false
	s.browser = ""
	s.extensionVersion = ""
	s.pending = nil
	s.lastContactAt = time.Time{}
	s.unreadable = make([]string, 0)
	sessions := make([]*bridgeSession, 0, len(s.sessions))
	for _, session := range s.sessions {
		sessions = append(sessions, session)
	}
	s.sessions = make(map[string]*bridgeSession)
	status := s.statusLocked()
	s.mu.Unlock()

	for _, session := range sessions {
		session.closeWith(websocket.ClosePolicyViolation, "adOmnia disconnected this browser")
	}
	if err := s.persistToken(ctx, nextToken); err != nil {
		s.setOperationError("the revoked pairing token could not be saved")
		status = s.status()
	}
	s.publish()
	return status
}

func (s *Service) noteSync(session *bridgeSession, accepted int) {
	now := s.now()
	s.mu.Lock()
	s.lastContactAt = now
	s.lastSyncAt = now
	s.lastSyncCount = accepted
	if accepted > 0 && s.syncedTotal <= int(^uint(0)>>1)-accepted {
		s.syncedTotal += accepted
	}
	s.browser = session.browser
	s.mu.Unlock()
}

func pairingSummary(accepted, removed, skipped int) string {
	parts := []string{fmt.Sprintf("%s synced", pluralCookies(accepted))}
	if removed > 0 {
		parts = append(parts, fmt.Sprintf("%d gone from the browser", removed))
	}
	if skipped > 0 {
		parts = append(parts, fmt.Sprintf("%d outside the allowlist", skipped))
	}
	return strings.Join(parts, ", ")
}

func pairingChangeSummary(name string, removed bool, cause string) string {
	action := "updated"
	if removed {
		action = "cleared"
	}
	cause = sanitizeLabel(cause)
	if cause == "" || cause == "explicit" {
		return fmt.Sprintf("%s %s in the browser", name, action)
	}
	return fmt.Sprintf("%s %s in the browser (%s)", name, action, cause)
}

func pluralCookies(count int) string {
	if count == 1 {
		return "1 cookie"
	}
	return fmt.Sprintf("%d cookies", count)
}

package cookiesync

import (
	"context"
	"fmt"
	"strings"
)

func (s *Service) applySnapshot(session *bridgeSession, message wireMessage, payloadBytes int) {
	if payloadBytes > MaxSnapshotBytes {
		sendBestEffort(session, map[string]any{"type": "error", "error": fmt.Sprintf("snapshot is too large; %d bytes is the limit", MaxSnapshotBytes)})
		return
	}
	if len(message.Cookies) > MaxSnapshotCookies {
		sendBestEffort(session, map[string]any{"type": "error", "error": fmt.Sprintf("too many cookies in one snapshot; %d is the limit", MaxSnapshotCookies)})
		return
	}
	if len(message.Domains) > MaxDomains {
		sendBestEffort(session, map[string]any{"type": "error", "error": fmt.Sprintf("too many domains in one snapshot; %d is the limit", MaxDomains)})
		return
	}

	scope, workspaceID, store := s.syncTargets(message.Domains, true)
	if len(scope) == 0 || store == nil {
		sendBestEffort(session, map[string]any{
			"type": "synced", "accepted": 0, "removed": 0, "skipped": len(message.Cookies), "domains": []string{},
		})
		return
	}
	cookies := make([]Cookie, 0, len(message.Cookies))
	skipped := 0
	for _, raw := range message.Cookies {
		cookie := cookieFromWire(raw)
		cookie.Domain = normalizeDomain(cookie.Domain)
		if !validCookie(cookie) || !DomainAllowed(cookie.Domain, scope) {
			skipped++
			continue
		}
		cookies = append(cookies, cookie)
	}

	ctx, cancel := context.WithTimeout(session.ctx, storeTimeout)
	defer cancel()
	result, err := store.ReplaceCookies(ctx, workspaceID, scope, cookies)
	if err != nil {
		s.record(LogEntry{Timestamp: s.now().UnixMilli(), Browser: session.browser, Domain: strings.Join(scope, ", "), Message: "the cookie store rejected the snapshot"})
		sendBestEffort(session, map[string]any{"type": "error", "error": "the cookie store could not apply that snapshot"})
		return
	}
	if result.Accepted < 0 || result.Removed < 0 || result.Accepted > len(cookies) {
		sendBestEffort(session, map[string]any{"type": "error", "error": "the cookie store returned an invalid sync result"})
		return
	}
	s.noteSync(session, result.Accepted)
	s.noteUnreadable(message.Domains)
	s.record(LogEntry{
		Timestamp: s.now().UnixMilli(),
		Browser:   session.browser,
		Domain:    strings.Join(scope, ", "),
		Accepted:  result.Accepted,
		Skipped:   skipped,
		Removed:   result.Removed,
		Message:   pairingSummary(result.Accepted, result.Removed, skipped),
	})
	sendBestEffort(session, map[string]any{
		"type":     "synced",
		"accepted": result.Accepted,
		"removed":  result.Removed,
		"skipped":  skipped,
		"domains":  scope,
	})
	s.publish()
}

func (s *Service) applyChange(session *bridgeSession, message wireMessage) {
	cookie := cookieFromWire(message.Cookie)
	cookie.Domain = normalizeDomain(cookie.Domain)
	if !validCookie(cookie) {
		sendBestEffort(session, map[string]any{"type": "error", "error": "that change carries no valid cookie"})
		return
	}
	scope, workspaceID, store := s.syncTargets(nil, false)
	if store == nil || !DomainAllowed(cookie.Domain, scope) {
		sendBestEffort(session, map[string]any{
			"type": "skipped", "name": redactText(cookie.Name, cookie.Value), "domain": redactText(cookie.Domain, cookie.Value),
		})
		return
	}
	ctx, cancel := context.WithTimeout(session.ctx, storeTimeout)
	defer cancel()
	changed, err := store.ApplyCookieChange(ctx, CookieChange{
		WorkspaceID: workspaceID,
		Domains:     scope,
		Cookie:      cookie,
		Removed:     message.Removed,
	})
	if err != nil {
		s.record(LogEntry{Timestamp: s.now().UnixMilli(), Browser: session.browser, Domain: cookie.Domain, Message: "the cookie store rejected the change"}, cookie.Value)
		sendBestEffort(session, map[string]any{"type": "error", "error": "the cookie store could not apply that change"})
		return
	}
	if !changed {
		sendBestEffort(session, map[string]any{
			"type": "skipped", "name": redactText(cookie.Name, cookie.Value), "domain": redactText(cookie.Domain, cookie.Value),
		})
		return
	}
	accepted, removed := 1, 0
	if message.Removed {
		accepted, removed = 0, 1
	}
	s.noteSync(session, accepted)
	s.record(LogEntry{
		Timestamp: s.now().UnixMilli(),
		Browser:   session.browser,
		Domain:    cookie.Domain,
		Accepted:  accepted,
		Removed:   removed,
		Message:   pairingChangeSummary(cookie.Name, message.Removed, message.Cause),
	}, cookie.Value)
	sendBestEffort(session, map[string]any{
		"type": "synced", "accepted": accepted, "removed": removed, "skipped": 0, "domains": []string{cookie.Domain},
	})
	s.publish()
}

func (s *Service) syncTargets(claimed []string, snapshot bool) ([]string, string, CookieStore) {
	s.mu.RLock()
	allowed := cloneStrings(s.domains)
	workspaceID := s.workspaceID
	store := s.cookies
	s.mu.RUnlock()
	if workspaceID == "" {
		workspaceID = normalizeWorkspaceID(workspaceID)
	}
	narrowed := NormalizeDomains(claimed)
	if snapshot && len(narrowed) == 0 {
		return []string{}, workspaceID, store
	}
	scope := make([]string, 0, len(allowed))
	for _, domain := range allowed {
		if len(narrowed) > 0 && !DomainAllowed(domain, narrowed) && !containsString(narrowed, domain) {
			continue
		}
		scope = append(scope, domain)
	}
	return scope, workspaceID, store
}

func (s *Service) noteUnreadable(claimed []string) {
	readable := NormalizeDomains(claimed)
	if len(readable) == 0 {
		return
	}
	s.mu.Lock()
	unreadable := make([]string, 0)
	for _, domain := range s.domains {
		if !containsString(readable, domain) {
			unreadable = append(unreadable, domain)
		}
	}
	s.unreadable = unreadable
	s.mu.Unlock()
}

func (s *Service) broadcastDomains() {
	s.mu.RLock()
	domains := cloneStrings(s.domains)
	sessions := make([]*bridgeSession, 0, len(s.sessions))
	for _, session := range s.sessions {
		sessions = append(sessions, session)
	}
	s.mu.RUnlock()
	for _, session := range sessions {
		sendBestEffort(session, map[string]any{"type": "domains", "domains": domains})
	}
}

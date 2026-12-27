package cookiesync

import (
	"context"
	"errors"
	"fmt"
	"maps"
	"sort"
	"sync"
	"time"
)

// WorkspaceCookieStore owns the live cookie jar for each workspace. Jar returns
// the same jar used by ReplaceCookies and ApplyCookieChange, so the composition
// root can share it with HTTP transports instead of maintaining a second store.
type WorkspaceCookieStore struct {
	mu   sync.RWMutex
	jars map[string]*WorkspaceCookieJar
	now  func() time.Time
}

var _ CookieStore = (*WorkspaceCookieStore)(nil)

// NewWorkspaceCookieStore creates an empty, concurrency-safe workspace registry.
func NewWorkspaceCookieStore() *WorkspaceCookieStore {
	return &WorkspaceCookieStore{jars: make(map[string]*WorkspaceCookieJar), now: time.Now}
}

// Jar returns the live standard-library-compatible jar for workspaceID. The
// returned value must not be copied; its ownership stays with this registry.
func (s *WorkspaceCookieStore) Jar(workspaceID string) *WorkspaceCookieJar {
	if s == nil {
		return nil
	}
	return s.jar(workspaceID)
}

func (s *WorkspaceCookieStore) jar(workspaceID string) *WorkspaceCookieJar {
	if s == nil {
		return nil
	}
	key := normalizeWorkspaceID(workspaceID)
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.jars == nil {
		s.jars = make(map[string]*WorkspaceCookieJar)
	}
	jar := s.jars[key]
	if jar == nil {
		now := s.now
		if now == nil {
			now = time.Now
		}
		jar = newWorkspaceCookieJar(now)
		s.jars[key] = jar
	}
	return jar
}

// ReplaceCookies atomically replaces the authoritative domain scope in one
// workspace. Cookies outside that scope, including other workspaces, are not
// candidates for removal.
func (s *WorkspaceCookieStore) ReplaceCookies(ctx context.Context, workspaceID string, domains []string, cookies []Cookie) (SyncResult, error) {
	if s == nil {
		return SyncResult{}, errors.New("cookie store is unavailable")
	}
	if err := contextErr(ctx); err != nil {
		return SyncResult{}, err
	}
	scope, err := normalizeCookieScope(domains)
	if err != nil {
		return SyncResult{}, err
	}
	if len(cookies) > MaxSnapshotCookies {
		return SyncResult{}, fmt.Errorf("too many cookies in one snapshot; %d is the limit", MaxSnapshotCookies)
	}
	return s.jar(workspaceID).replace(ctx, scope, cookies)
}

// ApplyCookieChange applies one allowlisted browser update or removal. An
// outside-scope or missing removal is a false result, not a destructive error.
func (s *WorkspaceCookieStore) ApplyCookieChange(ctx context.Context, change CookieChange) (bool, error) {
	if s == nil {
		return false, errors.New("cookie store is unavailable")
	}
	if err := contextErr(ctx); err != nil {
		return false, err
	}
	scope, err := normalizeCookieScope(change.Domains)
	if err != nil {
		return false, err
	}
	return s.jar(change.WorkspaceID).apply(ctx, scope, change)
}

func normalizeCookieScope(domains []string) ([]string, error) {
	if len(domains) == 0 {
		return nil, errors.New("cookie sync scope is empty; refusing to replace the whole jar")
	}
	if len(domains) > MaxDomains {
		return nil, fmt.Errorf("too many domains in one scope; %d is the limit", MaxDomains)
	}
	scope := NormalizeDomains(domains)
	if len(scope) == 0 {
		return nil, errors.New("cookie sync scope has no valid domains")
	}
	for _, domain := range scope {
		if !IsSyncableDomain(domain) {
			return nil, fmt.Errorf("cookie sync domain %q cannot own cookies", domain)
		}
	}
	return scope, nil
}

func (j *WorkspaceCookieJar) replace(ctx context.Context, scope []string, cookies []Cookie) (SyncResult, error) {
	j.mu.Lock()
	defer j.mu.Unlock()
	if err := contextErr(ctx); err != nil {
		return SyncResult{}, err
	}
	now := j.now()
	next := make(map[string]Cookie, len(j.cookies)+len(cookies))
	previous := make(map[string]Cookie)
	for key, existing := range j.cookies {
		if workspaceCookieExpired(existing, now) {
			continue
		}
		if DomainAllowed(existing.Domain, scope) {
			previous[key] = existing
			continue
		}
		next[key] = existing
	}

	accepted := make(map[string]Cookie, len(cookies))
	for _, raw := range cookies {
		if err := contextErr(ctx); err != nil {
			return SyncResult{}, err
		}
		cookie, err := normalizeWorkspaceCookie(raw, now)
		if err != nil || !DomainAllowed(cookie.Domain, scope) || workspaceCookieExpired(cookie, now) {
			continue
		}
		key := workspaceCookieKey(cookie)
		if earlier, ok := previous[key]; ok && earlier.CreatedAt > 0 {
			cookie.CreatedAt = earlier.CreatedAt
		}
		if earlier, ok := accepted[key]; ok && raw.CreatedAt <= 0 {
			cookie.CreatedAt = earlier.CreatedAt
		}
		accepted[key] = cookie
	}
	for key, cookie := range accepted {
		if err := contextErr(ctx); err != nil {
			return SyncResult{}, err
		}
		if !workspaceCookieAccepted(cookie) {
			delete(accepted, key)
			continue
		}
		next[key] = cookie
	}
	removed := 0
	for key := range previous {
		if _, ok := accepted[key]; !ok {
			removed++
		}
	}
	rebuilt, normalized, err := rebuildWorkspaceCookieJar(next, now)
	if err != nil {
		return SyncResult{}, err
	}
	if err := contextErr(ctx); err != nil {
		return SyncResult{}, err
	}
	j.jar = rebuilt
	j.cookies = normalized
	return SyncResult{Accepted: len(accepted), Removed: removed}, nil
}

func (j *WorkspaceCookieJar) apply(ctx context.Context, scope []string, change CookieChange) (bool, error) {
	j.mu.Lock()
	defer j.mu.Unlock()
	if err := contextErr(ctx); err != nil {
		return false, err
	}
	now := j.now()
	cookie, err := normalizeWorkspaceCookie(change.Cookie, now)
	if err != nil {
		return false, err
	}
	if !DomainAllowed(cookie.Domain, scope) {
		return false, nil
	}
	key := workspaceCookieKey(cookie)
	existing, exists := j.cookies[key]
	if exists && workspaceCookieExpired(existing, now) {
		exists = false
	}
	remove := change.Removed || workspaceCookieExpired(cookie, now)
	if remove {
		if !exists || existing.HostOnly != cookie.HostOnly {
			return false, nil
		}
		next := cloneWorkspaceCookies(j.cookies)
		delete(next, key)
		if err := contextErr(ctx); err != nil {
			return false, err
		}
		if err := j.commit(next, now); err != nil {
			return false, err
		}
		return true, nil
	}
	if !workspaceCookieAccepted(cookie) {
		return false, nil
	}
	if exists && existing.CreatedAt > 0 {
		cookie.CreatedAt = existing.CreatedAt
	}
	next := cloneWorkspaceCookies(j.cookies)
	next[key] = cookie
	if err := contextErr(ctx); err != nil {
		return false, err
	}
	if err := j.commit(next, now); err != nil {
		return false, err
	}
	return true, nil
}

func (j *WorkspaceCookieJar) commit(next map[string]Cookie, now time.Time) error {
	rebuilt, normalized, err := rebuildWorkspaceCookieJar(next, now)
	if err != nil {
		return err
	}
	j.jar = rebuilt
	j.cookies = normalized
	return nil
}

func (j *WorkspaceCookieJar) pruneExpiredLocked(now time.Time) error {
	next := cloneWorkspaceCookies(j.cookies)
	changed := false
	for key, cookie := range next {
		if workspaceCookieExpired(cookie, now) {
			delete(next, key)
			changed = true
		}
	}
	if !changed {
		return nil
	}
	return j.commit(next, now)
}

func cloneWorkspaceCookies(source map[string]Cookie) map[string]Cookie {
	clone := make(map[string]Cookie, len(source))
	maps.Copy(clone, source)
	return clone
}

func workspaceCookieKey(cookie Cookie) string {
	return cookie.Domain + "\x1f" + cookie.Path + "\x1f" + cookie.Name
}

func workspaceCookieExpired(cookie Cookie, now time.Time) bool {
	return !cookie.Session && cookie.ExpiresAt > 0 && !time.UnixMilli(cookie.ExpiresAt).After(now)
}

func (s *WorkspaceCookieStore) snapshot(workspaceID string) []Cookie {
	jar := s.jar(workspaceID)
	if jar == nil {
		return nil
	}
	return jar.snapshot()
}

func (j *WorkspaceCookieJar) snapshot() []Cookie {
	j.mu.Lock()
	defer j.mu.Unlock()
	now := j.now()
	out := make([]Cookie, 0, len(j.cookies))
	for _, cookie := range j.cookies {
		if !workspaceCookieExpired(cookie, now) {
			out = append(out, cookie)
		}
	}
	sort.Slice(out, func(i, k int) bool {
		if out[i].Domain != out[k].Domain {
			return out[i].Domain < out[k].Domain
		}
		if out[i].Path != out[k].Path {
			return out[i].Path < out[k].Path
		}
		return out[i].Name < out[k].Name
	})
	return out
}

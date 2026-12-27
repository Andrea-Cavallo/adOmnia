package secrets

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"maps"
	"net/http"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

const (
	passworkRefreshPath = "/api/v1/sessions/refresh"
	passworkSearchPath  = "/api/v1/items/search"
	passworkExpiredBody = `{"errors":[{"code":"accessTokenExpired","message":"private-response"}]}`
	passworkRotatedBody = `{"accessToken":"new-access+/=","refreshToken":"new-refresh+/=","accessTokenExpiredAt":1893456000,"refreshTokenExpiredAt":1893556000}`
)

func passworkSessionProvider(t *testing.T, method string) *passworkProvider {
	t.Helper()
	p := newPassworkTestProvider(t, passworkTestConfig(t, method), func(string) (string, bool) { panic("separate credential read") }, Environment{})
	current := PassworkCredentials{AccessToken: passworkTestToken, RefreshToken: "private-refresh+/="}
	if method == "token-master-key" {
		current.MasterKey = passworkTestMaster
	}
	var mu sync.Mutex
	p.device = &PassworkDevice{
		Read: func() PassworkCredentials {
			mu.Lock()
			defer mu.Unlock()
			return current
		},
		Save: func(previous, next PassworkCredentials) error {
			mu.Lock()
			defer mu.Unlock()
			if current != previous || next.MasterKey != current.MasterKey {
				return errors.New("stale update")
			}
			current = next
			return nil
		},
	}
	return p
}

func checkPassworkPOST(t *testing.T, req *http.Request, encrypted bool, key, value string) {
	t.Helper()
	body, err := io.ReadAll(req.Body)
	var fields map[string]string
	if err != nil || json.Unmarshal(body, &fields) != nil || !maps.Equal(fields, map[string]string{key: value}) {
		t.Error("unexpected Passwork request body")
	}
	if req.Method != http.MethodPost || req.URL.RawQuery != "" || req.Header.Get("Content-Type") != "application/json" || req.Header.Get("X-Response-Format") != "raw" {
		t.Error("incorrect POST request")
	}
	if encrypted && req.Header.Get("X-Master-Key-Hash") != passworkMasterKeyHash(passworkTestMaster) || !encrypted && req.Header.Get("X-Master-Key-Hash") != "" {
		t.Error("incorrect master key hash")
	}
}

func TestPassworkRotateAndRetry(t *testing.T) {
	keys, encrypted := passworkEncryptedFixture(t)
	for _, method := range []string{"token", "token-master-key"} {
		for _, path := range []string{passworkInfoPath, passworkItemsPath + passworkOfficialItemID, passworkSearchPath, passworkKeysPath} {
			withKey := method == "token-master-key"
			if !withKey && path == passworkKeysPath {
				continue
			}
			t.Run(method+path, func(t *testing.T) {
				p := passworkSessionProvider(t, method)
				var paths []string
				rotated := false
				p.client.Transport = passworkTransport(func(req *http.Request) (*http.Response, error) {
					paths = append(paths, req.URL.Path)
					want := "Bearer " + passworkTestToken
					if rotated {
						want = "Bearer new-access+/="
					}
					if req.Header.Get("Authorization") != want || strings.Contains(req.URL.String(), "private") {
						t.Error("incorrect authorization")
					}
					if req.URL.Path == passworkSearchPath {
						checkPassworkPOST(t, req, withKey, "query", "Jenkins")
					}
					if req.URL.Path == path && !rotated {
						return passworkHTTP(401, passworkEnvelope(passworkExpiredBody)), nil
					}
					switch req.URL.Path {
					case passworkRefreshPath:
						checkPassworkPOST(t, req, withKey, "refreshToken", "private-refresh+/=")
						rotated = true
						return passworkHTTP(200, passworkEnvelope(passworkRotatedBody)), nil
					case passworkInfoPath, passworkKeysPath:
						return passworkHTTP(200, keys), nil
					case passworkSearchPath:
						return passworkHTTP(200, `{"items":[{"id":"123","name":"Jenkins"}]}`), nil
					default:
						if withKey {
							return passworkHTTP(200, passworkJSON(t, encrypted)), nil
						}
						return passworkHTTP(200, passworkOfficialItem), nil
					}
				})
				expected := []string{path, passworkRefreshPath, path}
				switch path {
				case passworkInfoPath:
					if _, err := p.Check(t.Context()); err != nil {
						t.Fatal(err)
					}
				case passworkSearchPath:
					if items, err := p.List(t.Context(), "Jenkins"); err != nil || len(items) != 1 {
						t.Fatalf("search failed: %v", err)
					}
				default:
					if withKey {
						if path == passworkKeysPath {
							expected = append(expected, passworkItemsPath+passworkOfficialItemID)
						} else {
							expected = append([]string{passworkKeysPath}, expected...)
						}
					}
					if got, err := p.Fetch(t.Context(), passworkOfficialItemID, ""); err != nil || !maps.Equal(got.Fields, passworkExpectedFields()) {
						t.Fatalf("fetch failed: %v", err)
					}
				}
				if !slices.Equal(paths, expected) || p.device.Read().RefreshToken != "new-refresh+/=" {
					t.Fatalf("incorrect rotation sequence: %v", paths)
				}
				if _, err := p.Check(t.Context()); err != nil || len(paths) != len(expected)+1 {
					t.Fatal("next operation did not reuse the rotated tokens")
				}
			})
		}
	}
}

func TestPassworkRotationFailure(t *testing.T) {
	for _, tc := range []struct {
		name   string
		first  int
		issue  string
		status int
		body   string
		kind   Kind
	}{
		{"wrong token", 401, `{"errors":["invalidAccessToken"]}`, 0, "", KindNotAuthenticated},
		{"unauthorized", 401, "", 0, "", KindNotAuthenticated},
		{"revoked", 401, `{"errors":["accessTokenRevoked"]}`, 0, "", KindNotAuthenticated},
		{"forbidden", 403, passworkExpiredBody, 0, "", KindForbidden},
		{"rate limit", 429, passworkExpiredBody, 0, "", KindUnavailable},
		{"server error", 500, passworkExpiredBody, 0, "", KindUnavailable},
		{"refresh expired", 401, passworkExpiredBody, 401, `{"errors":["refreshTokenExpired"]}`, KindNotAuthenticated},
		{"bad refresh", 401, passworkExpiredBody, 400, `{"errors":[{"code":"invalidRefreshToken"}]}`, KindNotAuthenticated},
		{"another expiration", 401, passworkExpiredBody, 401, passworkExpiredBody, KindNotAuthenticated},
		{"no access", 401, passworkExpiredBody, 200, `{"refreshToken":"private-response"}`, KindUnavailable},
		{"no refresh", 401, passworkExpiredBody, 200, `{"accessToken":"private-response"}`, KindUnavailable},
		{"whitespace", 401, passworkExpiredBody, 200, `{"accessToken":"private-response","refreshToken":"private refresh"}`, KindUnavailable},
		{"unchanged", 401, passworkExpiredBody, 200, `{"accessToken":"private-access-token","refreshToken":"new"}`, KindUnavailable},
		{"redirect", 401, passworkExpiredBody, 307, "", KindUnavailable},
		{"server unavailable", 401, passworkExpiredBody, 503, "private-response", KindUnavailable},
		{"save failed", 401, passworkExpiredBody, 200, passworkRotatedBody, KindUnavailable},
		{"retry expired", 401, passworkExpiredBody, 200, passworkRotatedBody, KindNotAuthenticated},
	} {
		t.Run(tc.name, func(t *testing.T) {
			p := passworkSessionProvider(t, "token")
			original := p.device.Read()
			calls := 0
			if tc.name == "save failed" {
				p.device.Save = func(PassworkCredentials, PassworkCredentials) error { return errors.New("private-response") }
			}
			p.client.Transport = passworkTransport(func(req *http.Request) (*http.Response, error) {
				calls++
				if req.URL.Path == passworkRefreshPath {
					if tc.status == 0 || calls != 2 {
						t.Fatal("unexpected refresh")
					}
					return passworkHTTP(tc.status, tc.body), nil
				}
				return passworkHTTP(tc.first, tc.issue), nil
			})
			_, err := p.Check(t.Context())
			requirePassworkError(t, err, tc.kind, "")
			expected := 1
			if tc.status != 0 {
				expected++
			}
			if tc.name == "retry expired" {
				expected++
			} else if p.device.Read() != original {
				t.Fatal("failed refresh changed credentials")
			}
			if calls != expected || strings.Contains(err.Error(), "private-refresh") || strings.Contains(err.Error(), "new-access") {
				t.Fatal("unexpected retry or disclosure")
			}
		})
	}
}

func TestPassworkConcurrentRotation(t *testing.T) {
	p := passworkSessionProvider(t, "token")
	const n = 12
	started := make(chan struct{}, n)
	release := make(chan struct{})
	var refresh, retried atomic.Int32
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()
	p.client.Transport = passworkTransport(func(req *http.Request) (*http.Response, error) {
		if req.URL.Path == passworkRefreshPath {
			refresh.Add(1)
			return passworkHTTP(200, passworkRotatedBody), nil
		}
		if req.Header.Get("Authorization") == "Bearer "+passworkTestToken {
			started <- struct{}{}
			select {
			case <-release:
			case <-ctx.Done():
				return nil, ctx.Err()
			}
			return passworkHTTP(401, passworkExpiredBody), nil
		}
		if req.Header.Get("Authorization") != "Bearer new-access+/=" {
			t.Error("wrong renewed token")
		}
		retried.Add(1)
		return passworkHTTP(200, `{"id":"user"}`), nil
	})
	done := make(chan error, n)
	for range n {
		go func() { _, err := p.Check(ctx); done <- err }()
	}
	for range n {
		select {
		case <-started:
		case <-ctx.Done():
			t.Fatal(ctx.Err())
		}
	}
	close(release)
	for range n {
		if err := <-done; err != nil {
			t.Fatal(err)
		}
	}
	if refresh.Load() != 1 || retried.Load() != n {
		t.Fatal("concurrent access did not share a single renewal")
	}
}

func TestPassworkRotationOutlivesCancelledReader(t *testing.T) {
	p := passworkSessionProvider(t, "token")
	started, release := make(chan struct{}), make(chan struct{})
	unblock := sync.OnceFunc(func() { close(release) })
	defer unblock()
	var rotations, successes atomic.Int32
	p.client.Transport = passworkTransport(func(req *http.Request) (*http.Response, error) {
		if req.URL.Path == passworkRefreshPath {
			if rotations.Add(1) == 1 {
				close(started)
			}
			select {
			case <-req.Context().Done():
				return nil, req.Context().Err()
			case <-release:
				return passworkHTTP(200, passworkRotatedBody), nil
			}
		}
		if req.Header.Get("Authorization") == "Bearer "+passworkTestToken {
			return passworkHTTP(401, passworkExpiredBody), nil
		}
		successes.Add(1)
		return passworkHTTP(200, `{"id":"user"}`), nil
	})
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	done := make(chan error, 1)
	go func() {
		_, err := p.Check(ctx)
		done <- err
	}()
	select {
	case <-started:
	case <-time.After(5 * time.Second):
		t.Fatal("refresh did not start")
	}
	cancel()
	select {
	case err := <-done:
		requirePassworkError(t, err, KindUnavailable, "cancelled")
	case <-time.After(2 * time.Second):
		t.Fatal("cancelled reader blocked on rotation")
	}
	unblock()
	if _, err := p.Check(t.Context()); err != nil || p.device.Read().RefreshToken != "new-refresh+/=" || rotations.Load() != 1 || successes.Load() != 1 {
		t.Fatalf("cancelled reader discarded a rotated token or retried: %v", err)
	}
}

package secrets

import (
	"context"
	"encoding/json"
	"errors"
	"sync"
)

type PassworkCredentials struct {
	AccessToken  string `json:"-"`
	RefreshToken string `json:"-"`
	MasterKey    string `json:"-"`
}

type PassworkDeviceSource interface {
	PassworkDevice(workspaceID string, config Config) *PassworkDevice
}

type PassworkDevice struct {
	Read    func() PassworkCredentials
	Save    func(previous, next PassworkCredentials) error
	Observe func(language string, items []Entry) bool
	mu      sync.Mutex
	pending *passworkRefresh
}

type passworkRefresh struct {
	done chan struct{}
	err  error
}

type passworkAuth struct {
	PassworkCredentials
	retried bool
}

var errPassworkExpired = errors.New("Passwork access token expired")

func (p *passworkProvider) request(ctx context.Context, auth *passworkAuth, path string, body []byte) (*passworkResponse, error) {
	result, err := p.call(ctx, auth.PassworkCredentials, path, body)
	if err == nil {
		return result, nil
	}
	expired := errors.Is(err, errPassworkExpired)
	if expired {
		err = newError(KindNotAuthenticated, p.config.ID, "the Passwork access token has expired")
	}
	if auth.retried || p.device == nil || auth.RefreshToken == "" || KindOf(err) != KindNotAuthenticated {
		return nil, err
	}
	if err := p.renew(ctx, auth.PassworkCredentials, expired); err != nil {
		return nil, err
	}
	next := p.device.Read()
	if next.AccessToken == "" || next.AccessToken == auth.AccessToken || next.MasterKey != auth.MasterKey {
		return nil, err
	}
	auth.PassworkCredentials = next
	auth.retried = true
	return p.request(ctx, auth, path, body)
}

func (p *passworkProvider) renew(ctx context.Context, previous PassworkCredentials, expired bool) error {
	device := p.device
	device.mu.Lock()
	pending := device.pending
	if pending == nil {
		if !expired || device.Read() != previous {
			device.mu.Unlock()
			return nil
		}
		if err := ctx.Err(); err != nil {
			device.mu.Unlock()
			return transportError(p.config.ID, err)
		}
		pending = &passworkRefresh{done: make(chan struct{})}
		device.pending = pending
		go func() {
			refreshCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), p.config.CallTimeout())
			defer cancel()
			pending.err = p.rotate(refreshCtx, previous)
			device.mu.Lock()
			device.pending = nil
			close(pending.done)
			device.mu.Unlock()
		}()
	}
	device.mu.Unlock()
	select {
	case <-ctx.Done():
		return transportError(p.config.ID, ctx.Err())
	case <-pending.done:
		return pending.err
	}
}

func (p *passworkProvider) rotate(ctx context.Context, previous PassworkCredentials) error {
	body, err := json.Marshal(map[string]string{"refreshToken": previous.RefreshToken})
	if err != nil {
		return newError(KindNotAuthenticated, p.config.ID, "invalid Passwork refresh token")
	}
	result, err := p.call(ctx, previous, "sessions/refresh", body)
	if err != nil {
		if errors.Is(err, errPassworkExpired) || KindOf(err) == KindNotAuthenticated || KindOf(err) == KindForbidden {
			return newError(KindNotAuthenticated, p.config.ID, "Passwork could not renew the session. Save a new access and refresh token pair")
		}
		return err
	}
	if result.AccessToken == "" || result.RefreshToken == "" || result.AccessToken == previous.AccessToken ||
		result.RefreshToken == previous.RefreshToken || result.AccessToken == result.RefreshToken ||
		CredentialProblem("passworkToken", result.AccessToken) != "" || CredentialProblem("passworkRefreshToken", result.RefreshToken) != "" {
		return newError(KindUnavailable, p.config.ID, "Passwork did not return a valid new token pair")
	}
	next := PassworkCredentials{AccessToken: result.AccessToken, RefreshToken: result.RefreshToken, MasterKey: previous.MasterKey}
	if err := p.device.Save(previous, next); err != nil {
		return newError(KindUnavailable, p.config.ID, "could not save the renewed Passwork session on this device. Check the connection settings and save a new token pair")
	}
	return nil
}

package secrets

import (
	"context"
	"sort"
	"sync"
	"time"
)

const maxConcurrentFetches = 4

type Source interface {
	Providers(workspaceID string) ([]Config, error)
	Trusted(workspaceID string, config Config) bool
	Credentials(workspaceID, providerID string) Credentials
}

type ConfigCredentialsSource interface {
	CredentialsFor(workspaceID string, config Config) Credentials
}

type cacheKey struct {
	instanceKey
	path    string
	version string
}

type cacheEntry struct {
	secret  Secret
	expires time.Time
}

type pendingFetch struct {
	done        chan struct{}
	cancel      context.CancelFunc
	secret      Secret
	err         error
	invalidated bool
}

func (p *pendingFetch) invalidate() {
	p.invalidated = true
	p.cancel()
}

type instanceKey struct {
	workspaceID string
	providerID  string
	configHash  string
	cacheTTL    time.Duration
	timeout     time.Duration
}

func runtimeKey(workspaceID string, config Config) instanceKey {
	return instanceKey{
		workspaceID: workspaceID,
		providerID:  config.ID,
		configHash:  config.Hash(),
		cacheTTL:    config.CacheTTL,
		timeout:     config.Timeout,
	}
}

// Resolver resolves secret refs through configured providers and caches instances and values.
type Resolver struct {
	source Source
	env    Environment

	mu        sync.Mutex
	cache     map[cacheKey]cacheEntry
	instances map[instanceKey]Provider
	limits    map[instanceKey]chan struct{}
	pending   map[cacheKey]*pendingFetch
	active    map[*pendingFetch]cacheKey
}

// NewResolver returns a ready-to-use Resolver backed by source and env.
func NewResolver(source Source, env Environment) *Resolver {
	return &Resolver{
		source:    source,
		env:       env.withDefaults(),
		cache:     map[cacheKey]cacheEntry{},
		instances: map[instanceKey]Provider{},
		limits:    map[instanceKey]chan struct{}{},
		pending:   map[cacheKey]*pendingFetch{},
		active:    map[*pendingFetch]cacheKey{},
	}
}

// SetBrowserOpener changes the browser used for interactive provider login and
// invalidates providers and reads created with the previous opener.
func (r *Resolver) SetBrowserOpener(open func(string) error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.env.OpenBrowser = open
	for pending := range r.active {
		pending.invalidate()
	}
	r.pending = map[cacheKey]*pendingFetch{}
	r.cache = map[cacheKey]cacheEntry{}
	r.instances = map[instanceKey]Provider{}
	r.limits = map[instanceKey]chan struct{}{}
}

func (r *Resolver) ClearCache() int {
	r.mu.Lock()
	defer r.mu.Unlock()
	count := len(r.cache)
	for pending := range r.active {
		pending.invalidate()
	}
	r.pending = map[cacheKey]*pendingFetch{}
	r.cache = map[cacheKey]cacheEntry{}
	r.instances = map[instanceKey]Provider{}
	return count
}

func (r *Resolver) CachedCount() int {
	r.mu.Lock()
	defer r.mu.Unlock()
	now := r.env.Now()
	count := 0
	for _, entry := range r.cache {
		if entry.expires.IsZero() || now.Before(entry.expires) {
			count++
		}
	}
	return count
}

func (r *Resolver) Config(workspaceID, providerID string) (Config, error) {
	configs, err := r.source.Providers(workspaceID)
	if err != nil {
		return Config{}, newError(KindUnavailable, providerID, "cannot read secret providers: %v", err)
	}
	for _, config := range configs {
		if config.ID == providerID {
			return config, nil
		}
	}
	return Config{}, newError(KindInvalidRef, providerID, "no secret provider with this id in the workspace settings")
}

func (r *Resolver) provider(workspaceID string, config Config) (Provider, chan struct{}, error) {
	key := runtimeKey(workspaceID, config)
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.providerLocked(key, config)
}

func (r *Resolver) providerLocked(key instanceKey, config Config) (Provider, chan struct{}, error) {
	if instance, ok := r.instances[key]; ok {
		return instance, r.limits[key], nil
	}
	var credentials Credentials
	if config.Type != TypePasswork || !r.env.PassworkCLI {
		if bound, ok := r.source.(ConfigCredentialsSource); ok {
			credentials = bound.CredentialsFor(key.workspaceID, config)
		} else {
			credentials = r.source.Credentials(key.workspaceID, config.ID)
		}
	}
	instance, err := NewProvider(config, credentials, r.env)
	if err != nil {
		return nil, nil, err
	}
	if p, ok := instance.(*passworkProvider); ok && !r.env.PassworkCLI {
		if source, ok := r.source.(PassworkDeviceSource); ok {
			p.device = source.PassworkDevice(key.workspaceID, config)
		}
	}
	r.forgetProviderLocked(key.workspaceID, config.ID, &key)
	r.instances[key] = instance
	if _, ok := r.limits[key]; !ok {
		r.limits[key] = make(chan struct{}, maxConcurrentFetches)
	}
	return instance, r.limits[key], nil
}

func (r *Resolver) ForgetProvider(workspaceID, providerID string) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.forgetProviderLocked(workspaceID, providerID, nil)
}

func (r *Resolver) forgetProviderLocked(workspaceID, providerID string, keep *instanceKey) {
	discard := func(key instanceKey) bool {
		return key.workspaceID == workspaceID && key.providerID == providerID && (keep == nil || key != *keep)
	}
	for key := range r.instances {
		if discard(key) {
			delete(r.instances, key)
			if keep != nil {
				delete(r.limits, key)
			}
		}
	}
	for pending, key := range r.active {
		if discard(key.instanceKey) {
			pending.invalidate()
			delete(r.pending, key)
		}
	}
	for key := range r.cache {
		if discard(key.instanceKey) {
			delete(r.cache, key)
		}
	}
}

func (r *Resolver) Check(ctx context.Context, workspaceID, providerID string) (Status, error) {
	config, err := r.Config(workspaceID, providerID)
	if err != nil {
		return Status{}, err
	}
	if !r.source.Trusted(workspaceID, config) {
		return Status{}, untrusted(config)
	}
	instance, _, err := r.provider(workspaceID, config)
	if err != nil {
		return Status{}, err
	}
	ctx, cancel := context.WithTimeout(ctx, config.CallTimeout())
	defer cancel()
	return instance.Check(ctx)
}

type Associator interface {
	Associate(ctx context.Context) (map[string]string, error)
}

func (r *Resolver) Associate(ctx context.Context, workspaceID, providerID string) (map[string]string, error) {
	config, err := r.Config(workspaceID, providerID)
	if err != nil {
		return nil, err
	}
	if !r.source.Trusted(workspaceID, config) {
		return nil, untrusted(config)
	}
	instance, _, err := r.provider(workspaceID, config)
	if err != nil {
		return nil, err
	}
	associator, ok := instance.(Associator)
	if !ok {
		return nil, newError(KindInvalidRef, config.ID, "%s does not connect this way", config.DisplayName())
	}
	ctx, cancel := context.WithTimeout(ctx, config.Timeout+keepassxcAssociateTimeout)
	defer cancel()
	return associator.Associate(ctx)
}

func (r *Resolver) List(ctx context.Context, workspaceID, providerID, prefix string) ([]Entry, error) {
	config, err := r.Config(workspaceID, providerID)
	if err != nil {
		return nil, err
	}
	if !r.source.Trusted(workspaceID, config) {
		return nil, untrusted(config)
	}
	instance, _, err := r.provider(workspaceID, config)
	if err != nil {
		return nil, err
	}
	lister, ok := instance.(Lister)
	if !ok {
		return nil, newError(KindInvalidRef, config.ID, "%s cannot list its secrets; type the path", config.DisplayName())
	}
	ctx, cancel := context.WithTimeout(ctx, config.CallTimeout())
	defer cancel()
	entries, err := lister.List(ctx, prefix)
	if err != nil {
		return nil, err
	}
	if entries == nil {
		entries = []Entry{}
	}
	return entries, nil
}

func untrusted(config Config) *Error {
	if config.Type == TypeCommand {
		return newError(KindUntrusted, config.ID, "%s runs a command on this computer; trust it in the adOmnia app, or pass --allow-secret-commands to the CLI", config.DisplayName())
	}
	return newError(KindUntrusted, config.ID, "%s is not trusted on this device; review its settings and trust it first", config.DisplayName())
}

func (r *Resolver) Fetch(ctx context.Context, workspaceID string, ref Ref) (Secret, Config, error) {
	return r.fetch(ctx, workspaceID, ref, false)
}

func (r *Resolver) Refresh(ctx context.Context, workspaceID string, ref Ref) (Secret, Config, error) {
	return r.fetch(ctx, workspaceID, ref, true)
}

func (r *Resolver) fetch(ctx context.Context, workspaceID string, ref Ref, refresh bool) (Secret, Config, error) {
	config, err := r.Config(workspaceID, ref.Provider)
	if err != nil {
		return Secret{}, config, err
	}
	return r.fetchForConfig(ctx, workspaceID, config, ref, refresh)
}

func (r *Resolver) fetchForConfig(ctx context.Context, workspaceID string, config Config, ref Ref, refresh bool) (Secret, Config, error) {
	if !r.source.Trusted(workspaceID, config) {
		return Secret{}, config, untrusted(config)
	}
	key := cacheKey{instanceKey: runtimeKey(workspaceID, config), path: ref.Path, version: ref.Version}
	r.mu.Lock()
	if !refresh {
		if entry, ok := r.cache[key]; ok && (entry.expires.IsZero() || r.env.Now().Before(entry.expires)) {
			r.mu.Unlock()
			return entry.secret, config, nil
		}
		if pending := r.pending[key]; pending != nil {
			r.mu.Unlock()
			select {
			case <-pending.done:
				return pending.secret, config, pending.err
			case <-ctx.Done():
				return Secret{}, config, transportError(config.ID, ctx.Err())
			}
		}
	}
	delete(r.cache, key)
	instance, limit, err := r.providerLocked(key.instanceKey, config)
	if err != nil {
		r.mu.Unlock()
		return Secret{}, config, err
	}
	readCtx, cancel := context.WithCancel(ctx)
	pending := &pendingFetch{done: make(chan struct{}), cancel: cancel}
	r.pending[key] = pending
	r.active[pending] = key
	r.mu.Unlock()

	pending.secret, pending.err = r.read(readCtx, instance, limit, config, ref)
	cancel()
	trusted := r.source.Trusted(workspaceID, config)
	r.mu.Lock()
	delete(r.active, pending)
	if !trusted {
		pending.secret, pending.err = Secret{}, untrusted(config)
	} else if pending.invalidated {
		pending.secret, pending.err = Secret{}, newError(KindUnavailable, config.ID, "secret read was invalidated, try again")
	}
	if r.pending[key] == pending {
		delete(r.pending, key)
		if pending.err == nil {
			r.store(key, config, pending.secret)
		}
	}
	close(pending.done)
	r.mu.Unlock()
	return pending.secret, config, pending.err
}

func (r *Resolver) read(ctx context.Context, instance Provider, limit chan struct{}, config Config, ref Ref) (Secret, error) {
	select {
	case limit <- struct{}{}:
	case <-ctx.Done():
		return Secret{}, transportError(config.ID, ctx.Err())
	}
	defer func() { <-limit }()
	r.mu.Lock()
	err := ctx.Err()
	r.mu.Unlock()
	if err != nil {
		return Secret{}, transportError(config.ID, err)
	}
	fetchCtx, cancel := context.WithTimeout(ctx, config.CallTimeout())
	defer cancel()
	return instance.Fetch(fetchCtx, ref.Path, ref.Version)
}

func (r *Resolver) store(key cacheKey, config Config, secret Secret) {
	if config.CacheTTL == 0 {
		return
	}
	entry := cacheEntry{secret: secret}
	if config.CacheTTL > 0 {
		entry.expires = r.env.Now().Add(config.CacheTTL)
	}
	if !secret.ExpiresAt.IsZero() && (entry.expires.IsZero() || secret.ExpiresAt.Before(entry.expires)) {
		entry.expires = secret.ExpiresAt
	}
	r.cache[key] = entry
}

func (r *Resolver) Value(ctx context.Context, workspaceID string, ref Ref) (string, error) {
	config, err := r.Config(workspaceID, ref.Provider)
	if err != nil {
		return "", err
	}
	if err := ValidateRefForConfig(config, ref); err != nil {
		return "", err
	}
	secret, _, err := r.fetchForConfig(ctx, workspaceID, config, ref, false)
	if err != nil {
		return "", err
	}
	return secret.Value(config.ID, ref)
}

func (r *Resolver) Resolve(ctx context.Context, workspaceID string, refs []Ref) (map[Ref]string, error) {
	unique := make([]Ref, 0, len(refs))
	seen := map[Ref]bool{}
	for _, ref := range refs {
		if !seen[ref] {
			seen[ref] = true
			unique = append(unique, ref)
		}
	}
	values := make(map[Ref]string, len(unique))
	if len(unique) == 0 {
		return values, nil
	}
	var mu sync.Mutex
	var failures []Failure
	var wg sync.WaitGroup
	for _, ref := range unique {
		wg.Add(1)
		go func(ref Ref) {
			defer wg.Done()
			value, err := r.Value(ctx, workspaceID, ref)
			mu.Lock()
			defer mu.Unlock()
			if err != nil {
				failures = append(failures, Failure{Ref: ref, Err: err})
				return
			}
			values[ref] = value
		}(ref)
	}
	wg.Wait()
	if len(failures) > 0 {
		sort.Slice(failures, func(i, j int) bool { return failures[i].Ref.String() < failures[j].Ref.String() })
		return values, &ResolveError{Failures: failures}
	}
	return values, nil
}

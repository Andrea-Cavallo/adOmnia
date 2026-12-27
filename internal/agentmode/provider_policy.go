package agentmode

import (
	"context"
	"errors"
	"fmt"

	"github.com/Andrea-Cavallo/adOmnia/internal/netpolicy"
)

// ProjectProviderAuthorizer applies the project policy after the scoped thread
// checks pass. Implementations map Thread.Workspace to their project root and
// can use aipolicy.Allows(policy, destination.Local()) without copying host rules.
type ProjectProviderAuthorizer interface {
	AuthorizeProjectProvider(ctx context.Context, thread Thread, destination ProviderDestination) error
}

// ScopedProviderAuthorizer combines History, thread connection and host policy,
// and the parent's project AI policy into the ProviderAuthorizer contract.
type ScopedProviderAuthorizer struct {
	history *History
	project ProjectProviderAuthorizer
}

// NewScopedProviderAuthorizer constructs the production provider policy adapter.
func NewScopedProviderAuthorizer(history *History, project ProjectProviderAuthorizer) (*ScopedProviderAuthorizer, error) {
	if history == nil {
		return nil, errors.New("agent provider history is required")
	}
	if project == nil {
		return nil, errors.New("agent project provider authorizer is required")
	}
	return &ScopedProviderAuthorizer{history: history, project: project}, nil
}

// AuthorizeProvider fails closed when scope, connection or destination cannot be verified.
func (a *ScopedProviderAuthorizer) AuthorizeProvider(ctx context.Context, destination ProviderDestination) error {
	if ctx == nil {
		return errors.New("provider authorization context is required")
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	ref, err := prepareRef(destination.Ref)
	if err != nil || ref.ThreadID != destination.ThreadID {
		return fmt.Errorf("%w: provider turn scope is required", ErrDestinationDenied)
	}
	thread, err := a.history.Thread(ref)
	if err != nil {
		return fmt.Errorf("%w: load provider thread", ErrDestinationDenied)
	}
	if thread.ArchivedAt != 0 {
		return fmt.Errorf("%w: thread is archived", ErrDestinationDenied)
	}
	if thread.ConnectionID != destination.RequestedConnectionID {
		return fmt.Errorf("%w: connection differs from the thread", ErrDestinationDenied)
	}
	if destination.ConnectionID == "" || (destination.RequestedConnectionID != "" && destination.ConnectionID != destination.RequestedConnectionID) {
		return fmt.Errorf("%w: resolved connection is ambiguous", ErrDestinationDenied)
	}
	if err := validateAdapterURL(destination.Endpoint); err != nil {
		return fmt.Errorf("%w: %w", ErrDestinationDenied, err)
	}
	if !hostAllowed(destinationHost(destination.Endpoint), thread.AllowedHosts) {
		return fmt.Errorf("%w: provider host is not allowed by this thread", ErrDestinationDenied)
	}
	if err := a.project.AuthorizeProjectProvider(ctx, thread, destination); err != nil {
		return fmt.Errorf("project AI policy: %w", err)
	}
	return nil
}

// Local reports whether the provider endpoint is loopback according to adOmnia network policy.
func (d ProviderDestination) Local() bool {
	return netpolicy.IsLocalHost(destinationHost(d.Endpoint))
}

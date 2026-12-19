package devsession

import (
	"context"
	"encoding/json/v2"
	"strings"
	"sync"
	"time"

	"github.com/Andrea-Cavallo/adOmnia/internal/jsonutil"
	"github.com/Andrea-Cavallo/adOmnia/internal/nettools"
	"github.com/Andrea-Cavallo/adOmnia/internal/storage"
)

const (
	servicesBucket = "devsession"
	servicesKey    = "services"
)

// ServiceNames maps a project root to its declared service name
// ("users-service"), persisted in the local DB.
type ServiceNames struct {
	mu     sync.Mutex
	names  map[string]string
	loaded bool
}

// LoadServiceNames is called while main() builds the services, before
// OnStartup opens the DB, so the names are read on first use instead.
func LoadServiceNames() *ServiceNames {
	return &ServiceNames{names: map[string]string{}}
}

// load reads the persisted names once the DB is open; callers hold s.mu.
func (s *ServiceNames) load() {
	if s.loaded {
		return
	}
	data, err := storage.Get(servicesBucket, servicesKey)
	if err != nil {
		return // DB not open yet: retry on the next call
	}
	s.loaded = true
	if len(data) > 0 {
		_ = json.Unmarshal(data, &s.names)
	}
}

func (s *ServiceNames) Get(root string) string {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.load()
	return s.names[root]
}

// Set declares (or, with an empty name, forgets) the service name of a root.
func (s *ServiceNames) Set(root, name string) error {
	name = strings.TrimSpace(name)
	s.mu.Lock()
	s.load()
	if name == "" {
		delete(s.names, root)
	} else {
		s.names[root] = name
	}
	data, _ := jsonutil.Marshal(s.names)
	s.mu.Unlock()
	return storage.Put(servicesBucket, servicesKey, data)
}

// ListLocalPorts returns the listening sockets of the machine.
func ListLocalPorts() ([]Port, error) {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	entries, err := nettools.ListListeningPorts(ctx)
	if err != nil {
		return nil, err
	}
	ports := make([]Port, 0, len(entries))
	for _, entry := range entries {
		ports = append(ports, Port{Port: entry.Port, PID: entry.PID, Process: entry.Process})
	}
	return ports, nil
}

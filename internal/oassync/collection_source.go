package oassync

import (
	"encoding/json/v2"
	"errors"
	"fmt"
	"sort"
	"strings"

	"github.com/Andrea-Cavallo/adOmnia/internal/collectionfs"
	"github.com/Andrea-Cavallo/adOmnia/internal/requestcontract"
)

const maxCollectionMappingDepth = 128

// MapCollectionSource combines adOmnia's collection identity and folder with
// an explicit spec source. It does not persist credentials or modify the
// collection; the caller retains control of source storage and fetch options.
func MapCollectionSource(collection collectionfs.Collection, root, collectionDir string, source Source) (DriftRequest, error) {
	if strings.TrimSpace(collectionDir) == "" {
		return DriftRequest{}, errors.New("the collection directory is empty")
	}
	if err := source.Validate(); err != nil {
		return DriftRequest{}, err
	}
	return DriftRequest{
		Root:          root,
		CollectionDir: collectionDir,
		Collection:    defaultString(collection.Name, collection.ID),
		Source:        source,
	}, nil
}

// UnlinkedCollectionRequests returns sorted request names whose method/path do
// not identify an operation in current. Requests without an _openapiPath are
// included; non-HTTP protocol requests are ignored.
func UnlinkedCollectionRequests(collection collectionfs.Collection, current map[string]any) ([]string, error) {
	operations, err := fingerprintsOf(current)
	if err != nil {
		return nil, fmt.Errorf("indexing current spec operations: %w", err)
	}
	names := map[string]bool{}
	if err := walkCollectionRequests(collection.Children, 0, func(node collectionfs.Node, request requestcontract.Request) error {
		if !isHTTPCollectionRequest(request) {
			return nil
		}
		key := OperationKey(request.Method, request.OpenAPIPath)
		if request.OpenAPIPath != "" {
			if _, linked := operations[key]; linked {
				return nil
			}
		}
		name := defaultString(request.Name, node.Name)
		name = defaultString(name, request.ID)
		name = defaultString(name, node.ID)
		if name != "" {
			names[name] = true
		}
		return nil
	}); err != nil {
		return nil, err
	}
	unlinked := make([]string, 0, len(names))
	for name := range names {
		unlinked = append(unlinked, name)
	}
	sort.Strings(unlinked)
	return unlinked, nil
}

func walkCollectionRequests(nodes []collectionfs.Node, depth int, visit func(collectionfs.Node, requestcontract.Request) error) error {
	if depth > maxCollectionMappingDepth {
		return errors.New("the collection nesting is too deep")
	}
	for _, node := range nodes {
		if node.Type == "request" {
			request, err := decodeCollectionRequest(node)
			if err != nil {
				return err
			}
			if err := visit(node, request); err != nil {
				return err
			}
		}
		if len(node.Children) > 0 {
			if err := walkCollectionRequests(node.Children, depth+1, visit); err != nil {
				return err
			}
		}
	}
	return nil
}

func decodeCollectionRequest(node collectionfs.Node) (requestcontract.Request, error) {
	if len(node.Raw) == 0 {
		return requestcontract.Request{}, fmt.Errorf("request %s has no payload", node.ID)
	}
	var request requestcontract.Request
	if err := json.Unmarshal(node.Raw, &request); err != nil {
		return requestcontract.Request{}, fmt.Errorf("decode request %s: %w", node.ID, err)
	}
	return request, nil
}

func isHTTPCollectionRequest(request requestcontract.Request) bool {
	kind := strings.ToLower(strings.TrimSpace(request.Type))
	if kind != "" && kind != "request" && kind != "http" {
		return false
	}
	switch strings.ToUpper(strings.TrimSpace(request.Method)) {
	case "WS", "WEBSOCKET", "GRPC", "SOAP", "KAFKA", "MQTT", "NATS", "RABBITMQ":
		return false
	default:
		return true
	}
}

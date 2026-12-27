package oassync

import (
	"errors"
	"fmt"

	"gopkg.in/yaml.v3"
)

func parseSpecText(content string) (*yaml.Node, error) {
	if len(content) > maxSpecReadBytes {
		return nil, fmt.Errorf("the spec is larger than %d MB", maxSpecReadBytes/(1024*1024))
	}
	return ParseSpecNode([]byte(content))
}

func specDocumentKind(content string) (string, error) {
	root, err := parseSpecText(content)
	if err != nil {
		return "", err
	}
	kind := SpecKind(root)
	if kind == "" {
		return "", errors.New(`the document has no "openapi", "swagger" or "asyncapi" version field`)
	}
	return kind, nil
}

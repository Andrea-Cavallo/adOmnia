package secrets

import (
	"context"
	"encoding/json"
	"strings"
	"unicode"
	"unicode/utf8"
)

type passworkSearchItem struct {
	ID        string `json:"id"`
	Name      string `json:"name"`
	IsDeleted bool   `json:"isDeleted"`
	Path      []struct {
		Name string `json:"name"`
	} `json:"path"`
}

func passworkLabel(name string) string {
	name = strings.TrimSpace(name)
	if len(name) > 1024 || strings.IndexFunc(name, unicode.IsControl) != -1 {
		return ""
	}
	return name
}

func (p *passworkProvider) observe(language string, items []Entry) error {
	if p.device != nil && p.device.Observe != nil && !p.device.Observe(language, items) {
		return newError(KindUnavailable, p.config.ID, "Passwork connection changed, try again")
	}
	return nil
}

func (p *passworkProvider) List(ctx context.Context, query string) ([]Entry, error) {
	query = strings.TrimSpace(query)
	if query == "" || len(query) > 1024 || !utf8.ValidString(query) || strings.IndexFunc(query, unicode.IsControl) >= 0 {
		return nil, newError(KindInvalidRef, p.config.ID, "enter a Passwork item name to search")
	}
	ctx, cancel := context.WithTimeout(ctx, p.config.CallTimeout())
	defer cancel()
	auth, err := p.auth()
	if err != nil {
		return nil, err
	}
	body, err := json.Marshal(map[string]string{"query": query})
	if err != nil {
		return nil, newError(KindInvalidRef, p.config.ID, "invalid Passwork search")
	}
	result, err := p.request(ctx, &auth, "items/search", body)
	if err != nil {
		return nil, err
	}
	if result.Items == nil {
		return nil, newError(KindUnavailable, p.config.ID, "unexpected Passwork search response")
	}
	entries := make([]Entry, 0, len(result.Items))
	seen := make(map[string]bool)
	for _, item := range result.Items {
		name := passworkLabel(item.Name)
		if item.IsDeleted || name == "" || seen[item.ID] || ValidatePassworkItemID(item.ID) != nil {
			continue
		}
		seen[item.ID] = true
		var parts []string
		for _, folder := range item.Path {
			if label := passworkLabel(folder.Name); label != "" {
				parts = append(parts, label)
			}
		}
		entries = append(entries, Entry{Name: name, Path: item.ID, Detail: strings.Join(parts, " / ")})
		if len(entries) == maxEntries {
			break
		}
	}
	if err := p.observe("", entries); err != nil {
		return nil, err
	}
	return entries, nil
}

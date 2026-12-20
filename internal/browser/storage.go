package browser

import (
	jsonv1 "encoding/json"
	"encoding/json/v2"
	"fmt"
	"log"
)

// =============================================================================
// Storage Viewer
// =============================================================================

// CookieEntry represents a browser cookie.
type CookieEntry struct {
	Name     string  `json:"name"`
	Value    string  `json:"value"`
	Domain   string  `json:"domain"`
	Path     string  `json:"path"`
	Expires  float64 `json:"expires"`
	Size     int     `json:"size"`
	HttpOnly bool    `json:"httpOnly"`
	Secure   bool    `json:"secure"`
	SameSite string  `json:"sameSite"`
}

// StorageItem represents a key-value pair from web storage.
type StorageItem struct {
	Key   string `json:"key"`
	Value string `json:"value"`
}

// GetCookies returns all cookies for the current page.
func (b *BrowserDebug) GetCookies() ([]CookieEntry, error) {
	b.mu.Lock()
	if !b.connected {
		b.mu.Unlock()
		return nil, fmt.Errorf("not connected to CDP")
	}
	b.mu.Unlock()

	result, err := b.sendCommandWithResult("Network.getCookies", nil)
	if err != nil {
		return nil, fmt.Errorf("failed to get cookies: %w", err)
	}

	var resp struct {
		Cookies []struct {
			Name     string  `json:"name"`
			Value    string  `json:"value"`
			Domain   string  `json:"domain"`
			Path     string  `json:"path"`
			Expires  float64 `json:"expires"`
			Size     int     `json:"size"`
			HttpOnly bool    `json:"httpOnly"`
			Secure   bool    `json:"secure"`
			SameSite string  `json:"sameSite"`
		} `json:"cookies"`
	}
	if err := json.Unmarshal(result, &resp); err != nil {
		return nil, fmt.Errorf("failed to parse cookies response: %w", err)
	}

	cookies := make([]CookieEntry, len(resp.Cookies))
	for i, c := range resp.Cookies {
		cookies[i] = CookieEntry{
			Name:     c.Name,
			Value:    c.Value,
			Domain:   c.Domain,
			Path:     c.Path,
			Expires:  c.Expires,
			Size:     c.Size,
			HttpOnly: c.HttpOnly,
			Secure:   c.Secure,
			SameSite: c.SameSite,
		}
	}
	return cookies, nil
}

// DeleteCookie deletes a cookie by name and domain.
func (b *BrowserDebug) DeleteCookie(name string, domain string) error {
	b.mu.Lock()
	if !b.connected {
		b.mu.Unlock()
		return fmt.Errorf("not connected to CDP")
	}
	b.mu.Unlock()

	if err := b.sendCommand("Network.deleteCookies", map[string]any{
		"name":   name,
		"domain": domain,
	}); err != nil {
		return fmt.Errorf("failed to delete cookie: %w", err)
	}

	log.Printf("[debug] deleted cookie: name=%s domain=%s", name, domain)
	return nil
}

// GetLocalStorage returns localStorage key-value pairs.
func (b *BrowserDebug) GetLocalStorage() ([]StorageItem, error) {
	return b.getWebStorage("localStorage")
}

// GetSessionStorage returns sessionStorage key-value pairs.
func (b *BrowserDebug) GetSessionStorage() ([]StorageItem, error) {
	return b.getWebStorage("sessionStorage")
}

// GetIndexedDBDatabases returns a list of IndexedDB database names.
func (b *BrowserDebug) GetIndexedDBDatabases() ([]string, error) {
	b.mu.Lock()
	if !b.connected {
		b.mu.Unlock()
		return nil, fmt.Errorf("not connected to CDP")
	}
	b.mu.Unlock()

	expression := `(async()=>{const dbs=await indexedDB.databases(); return JSON.stringify(dbs.map(d=>d.name))})()`
	result, err := b.sendCommandWithResult("Runtime.evaluate", map[string]any{
		"expression":    expression,
		"returnByValue": true,
		"awaitPromise":  true,
	})
	if err != nil {
		return nil, fmt.Errorf("failed to get IndexedDB databases: %w", err)
	}

	var resp struct {
		Result struct {
			Value jsonv1.RawMessage `json:"value"`
		} `json:"result"`
		ExceptionDetails *struct {
			Text string `json:"text"`
		} `json:"exceptionDetails"`
	}
	if err := json.Unmarshal(result, &resp); err != nil {
		return nil, fmt.Errorf("failed to parse IndexedDB response: %w", err)
	}

	if resp.ExceptionDetails != nil {
		return nil, fmt.Errorf("IndexedDB query failed: %s", resp.ExceptionDetails.Text)
	}

	var names []string
	if resp.Result.Value != nil {
		if err := json.Unmarshal(resp.Result.Value, &names); err != nil {
			return nil, fmt.Errorf("failed to parse IndexedDB database names: %w", err)
		}
	}
	return names, nil
}

// getWebStorage retrieves key-value pairs from localStorage or sessionStorage.
func (b *BrowserDebug) getWebStorage(storageType string) ([]StorageItem, error) {
	b.mu.Lock()
	if !b.connected {
		b.mu.Unlock()
		return nil, fmt.Errorf("not connected to CDP")
	}
	b.mu.Unlock()

	expression := fmt.Sprintf(`JSON.stringify(Object.entries(%s))`, storageType)
	result, err := b.sendCommandWithResult("Runtime.evaluate", map[string]any{
		"expression":    expression,
		"returnByValue": true,
	})
	if err != nil {
		return nil, fmt.Errorf("failed to get %s: %w", storageType, err)
	}

	var resp struct {
		Result struct {
			Value jsonv1.RawMessage `json:"value"`
		} `json:"result"`
		ExceptionDetails *struct {
			Text string `json:"text"`
		} `json:"exceptionDetails"`
	}
	if err := json.Unmarshal(result, &resp); err != nil {
		return nil, fmt.Errorf("failed to parse %s response: %w", storageType, err)
	}

	if resp.ExceptionDetails != nil {
		return nil, fmt.Errorf("%s query failed: %s", storageType, resp.ExceptionDetails.Text)
	}

	// The value is a JSON string containing the array
	var rawStr string
	if resp.Result.Value != nil {
		if err := json.Unmarshal(resp.Result.Value, &rawStr); err != nil {
			return nil, fmt.Errorf("failed to unwrap %s value: %w", storageType, err)
		}
	}

	var entries [][]string
	if rawStr != "" {
		if err := json.Unmarshal([]byte(rawStr), &entries); err != nil {
			return nil, fmt.Errorf("failed to parse %s entries: %w", storageType, err)
		}
	}

	items := make([]StorageItem, 0, len(entries))
	for _, entry := range entries {
		if len(entry) >= 2 {
			items = append(items, StorageItem{
				Key:   entry[0],
				Value: entry[1],
			})
		}
	}
	return items, nil
}

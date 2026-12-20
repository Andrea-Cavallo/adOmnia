package browser

import (
	"fmt"
	"log"
)

// =============================================================================
// Network Throttling
// =============================================================================

// ThrottleProfile defines a named network throttling configuration.
type ThrottleProfile struct {
	Name         string  `json:"name"`
	DownloadKbps float64 `json:"downloadKbps"`
	UploadKbps   float64 `json:"uploadKbps"`
	LatencyMs    float64 `json:"latencyMs"`
}

// ThrottleProfiles contains predefined network throttling profiles.
var ThrottleProfiles = []ThrottleProfile{
	{Name: "No Throttling", DownloadKbps: 0, UploadKbps: 0, LatencyMs: 0},
	{Name: "Slow 3G", DownloadKbps: 400, UploadKbps: 400, LatencyMs: 2000},
	{Name: "Fast 3G", DownloadKbps: 1500, UploadKbps: 750, LatencyMs: 563},
	{Name: "Regular 4G", DownloadKbps: 4000, UploadKbps: 3000, LatencyMs: 170},
	{Name: "WiFi", DownloadKbps: 30000, UploadKbps: 15000, LatencyMs: 2},
	{Name: "Offline", DownloadKbps: 0.001, UploadKbps: 0.001, LatencyMs: 0},
}

// SetThrottling applies a network throttling profile.
func (b *BrowserDebug) SetThrottling(downloadKbps, uploadKbps, latencyMs float64) error {
	b.mu.Lock()
	if !b.connected {
		b.mu.Unlock()
		return fmt.Errorf("not connected to CDP")
	}
	b.mu.Unlock()

	offline := downloadKbps < 1
	downloadThroughput := downloadKbps * 1024 / 8
	uploadThroughput := uploadKbps * 1024 / 8

	if err := b.sendCommand("Network.emulateNetworkConditions", map[string]any{
		"offline":            offline,
		"downloadThroughput": downloadThroughput,
		"uploadThroughput":   uploadThroughput,
		"latency":            latencyMs,
	}); err != nil {
		return fmt.Errorf("failed to set network throttling: %w", err)
	}

	log.Printf("[debug] network throttling set: download=%.0f kbps, upload=%.0f kbps, latency=%.0f ms, offline=%v",
		downloadKbps, uploadKbps, latencyMs, offline)
	return nil
}

// ClearThrottling removes network throttling.
func (b *BrowserDebug) ClearThrottling() error {
	b.mu.Lock()
	if !b.connected {
		b.mu.Unlock()
		return fmt.Errorf("not connected to CDP")
	}
	b.mu.Unlock()

	if err := b.sendCommand("Network.emulateNetworkConditions", map[string]any{
		"offline":            false,
		"downloadThroughput": -1,
		"uploadThroughput":   -1,
		"latency":            0,
	}); err != nil {
		return fmt.Errorf("failed to clear network throttling: %w", err)
	}

	log.Printf("[debug] network throttling cleared")
	return nil
}

// GetThrottleProfiles returns the list of predefined throttle profiles.
func (b *BrowserDebug) GetThrottleProfiles() []ThrottleProfile {
	result := make([]ThrottleProfile, len(ThrottleProfiles))
	copy(result, ThrottleProfiles)
	return result
}

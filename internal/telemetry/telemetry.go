// Package telemetry sends anonymous, opt-outable startup usage pings
// (capped at MaxPings per installation) to weatherwidget-gateway without any
// device or installation identifier.
package telemetry

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"runtime"
	"strings"
	"sync"
	"time"

	"weatherwidget/internal/config"
	"weatherwidget/winres"
)

const (
	// DefaultEndpoint is the public write-only telemetry endpoint on weatherwidget-gateway.
	DefaultEndpoint = "https://weather-gateway-ricardo.web.app/api/v1/telemetry"
	// MaxPings is the maximum number of anonymous startup pings sent per installation.
	MaxPings = 5
)

var (
	versionMu  sync.RWMutex
	appVersion string
)

// SetAppVersion records the build-time -ldflags version when it is non-empty
// and not the development placeholder "dev".
func SetAppVersion(v string) {
	trimmed := strings.TrimPrefix(strings.TrimSpace(v), "v")
	if trimmed == "" || strings.EqualFold(trimmed, "dev") {
		return
	}
	versionMu.Lock()
	appVersion = trimmed
	versionMu.Unlock()
}

// ResolveVersion returns the effective application version, preferring override,
// then the build-time version set via SetAppVersion, and falling back to winres.Version().
func ResolveVersion(override string) string {
	clean := func(s string) string {
		s = strings.TrimSpace(s)
		s = strings.TrimPrefix(s, "v")
		s = strings.TrimPrefix(s, "V")
		return strings.TrimSpace(s)
	}

	if v := clean(override); v != "" && !strings.EqualFold(v, "dev") {
		return v
	}

	versionMu.RLock()
	pkgVer := appVersion
	versionMu.RUnlock()
	if v := clean(pkgVer); v != "" && !strings.EqualFold(v, "dev") {
		return v
	}

	if v := clean(winres.Version()); v != "" {
		return v
	}
	return "unknown"
}

// Payload defines the anonymous startup ping JSON sent to the gateway.
// It intentionally excludes install_id and any identifying metadata.
type Payload struct {
	AppVersion string `json:"app_version"`
	AppStyle   string `json:"app_style"`
	AppMode    string `json:"app_mode"`
	AppOS      string `json:"app_os"`
	AppStart   int64  `json:"app_start"`
}

// ResolveStyle maps the configured ViewMode to the gateway's allowed app_style values.
func ResolveStyle(cfg *config.Config) string {
	if cfg == nil {
		return string(config.ViewModeEnhanced)
	}
	if strings.EqualFold(strings.TrimSpace(string(cfg.ViewMode)), "classic") {
		return "classic"
	}
	mode := config.NormalizeViewMode(cfg.ViewMode)
	if mode == config.ViewModeHealth && !cfg.AllowsHealthView() {
		return string(config.ViewModeEnhanced)
	}
	return string(mode)
}

// ResolveMode classifies the active license tier as "demo", "free", or "pro".
func ResolveMode(cfg *config.Config) string {
	if cfg == nil || !cfg.HasLicense() {
		return "demo"
	}
	if cfg.APIConfig != nil && cfg.APIConfig.Provider == "easyweatherwidget" && strings.EqualFold(cfg.APIKeyValue(), "free") {
		return "free"
	}
	if cfg.IsPro() {
		return "pro"
	}
	return "free"
}

// ResolveOS maps a Go GOOS string to the gateway's allowed app_os values.
func ResolveOS(goos string) string {
	switch strings.ToLower(strings.TrimSpace(goos)) {
	case "windows":
		return "windows"
	case "darwin":
		return "macos"
	case "linux":
		return "linux"
	default:
		return "linux"
	}
}

// Client sends anonymous startup telemetry pings to weatherwidget-gateway.
type Client struct {
	Endpoint   string
	HTTPClient *http.Client
	NowFunc    func() time.Time
	GOOS       string
}

// NewClient constructs a Client configured with DefaultEndpoint and an 8-second timeout.
func NewClient() *Client {
	return &Client{
		Endpoint: DefaultEndpoint,
		HTTPClient: &http.Client{
			Timeout: 8 * time.Second,
		},
		NowFunc: time.Now,
		GOOS:    runtime.GOOS,
	}
}

// ShouldSend reports whether cfg is eligible to send another startup ping.
func (c *Client) ShouldSend(cfg *config.Config) bool {
	return cfg != nil && !cfg.TelemetryOptOut && cfg.TelemetryPingsSent < MaxPings
}

// BuildPayload constructs a Payload from cfg and an optional version override.
func (c *Client) BuildPayload(cfg *config.Config, version string) Payload {
	nowFn := c.NowFunc
	if nowFn == nil {
		nowFn = time.Now
	}
	goos := c.GOOS
	if goos == "" {
		goos = runtime.GOOS
	}
	return Payload{
		AppVersion: ResolveVersion(version),
		AppStyle:   ResolveStyle(cfg),
		AppMode:    ResolveMode(cfg),
		AppOS:      ResolveOS(goos),
		AppStart:   nowFn().Unix(),
	}
}

// Send posts payload as JSON to the configured Endpoint.
func (c *Client) Send(ctx context.Context, payload Payload) error {
	body, err := json.Marshal(payload)
	if err != nil {
		return fmt.Errorf("marshal telemetry payload: %w", err)
	}

	endpoint := c.Endpoint
	if endpoint == "" {
		endpoint = DefaultEndpoint
	}
	httpClient := c.HTTPClient
	if httpClient == nil {
		httpClient = &http.Client{Timeout: 8 * time.Second}
	}

	req, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint, bytes.NewReader(body))
	if err != nil {
		return fmt.Errorf("create telemetry request: %w", err)
	}
	req.Header.Set("Content-Type", "application/json")

	resp, err := httpClient.Do(req)
	if err != nil {
		return fmt.Errorf("send telemetry request: %w", err)
	}
	defer resp.Body.Close()
	_, _ = io.Copy(io.Discard, resp.Body)

	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return fmt.Errorf("telemetry endpoint returned status %d", resp.StatusCode)
	}
	return nil
}

// SendStartupPing sends an anonymous startup ping when cfg is eligible and invokes
// onSent with the incremented ping count only if delivery succeeds.
func (c *Client) SendStartupPing(ctx context.Context, cfg *config.Config, version string, onSent func(newCount int)) (bool, error) {
	if !c.ShouldSend(cfg) {
		return false, nil
	}
	payload := c.BuildPayload(cfg, version)
	if err := c.Send(ctx, payload); err != nil {
		return false, err
	}
	newCount := cfg.TelemetryPingsSent + 1
	if onSent != nil {
		onSent(newCount)
	}
	return true, nil
}

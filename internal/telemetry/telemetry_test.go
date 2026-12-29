package telemetry

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"weatherwidget/internal/config"
	"weatherwidget/winres"
)

func TestPayloadJSON_ExcludesInstallID(t *testing.T) {
	c := &Client{
		NowFunc: func() time.Time { return time.Unix(1796032213, 0).UTC() },
		GOOS:    "windows",
	}
	cfg := config.DefaultConfig()
	cfg.ViewMode = config.ViewModeEnhanced
	cfg.APIConfig = &config.APIConfig{Provider: "easyweatherwidget", APIKey: "free"}

	payload := c.BuildPayload(cfg, "2.3.5")
	raw, err := json.Marshal(payload)
	if err != nil {
		t.Fatalf("json.Marshal failed: %v", err)
	}

	var decoded map[string]any
	if err := json.Unmarshal(raw, &decoded); err != nil {
		t.Fatalf("json.Unmarshal failed: %v", err)
	}

	if _, exists := decoded["install_id"]; exists {
		t.Fatalf("payload must NOT include install_id, got %s", string(raw))
	}
	if len(decoded) != 5 {
		t.Fatalf("expected exactly 5 JSON fields, got %d (%s)", len(decoded), string(raw))
	}
	if decoded["app_version"] != "2.3.5" ||
		decoded["app_style"] != "enhanced" ||
		decoded["app_mode"] != "free" ||
		decoded["app_os"] != "windows" ||
		decoded["app_start"] != float64(1796032213) {
		t.Fatalf("unexpected payload values: %s", string(raw))
	}
}

func TestResolveVersion(t *testing.T) {
	versionMu.Lock()
	orig := appVersion
	appVersion = ""
	versionMu.Unlock()
	t.Cleanup(func() {
		versionMu.Lock()
		appVersion = orig
		versionMu.Unlock()
	})

	// Fallback to winres.Version() when both override and appVersion are empty or "dev".
	if got := ResolveVersion("dev"); got != winres.Version() {
		t.Errorf("ResolveVersion(dev) = %q, want %q", got, winres.Version())
	}

	// SetAppVersion ignores "dev" and empty.
	SetAppVersion("dev")
	if got := ResolveVersion(""); got != winres.Version() {
		t.Errorf("ResolveVersion('') after SetAppVersion(dev) = %q, want %q", got, winres.Version())
	}

	// SetAppVersion trims leading "v".
	SetAppVersion("v2.3.5b")
	if got := ResolveVersion(""); got != "2.3.5b" {
		t.Errorf("ResolveVersion('') after SetAppVersion(v2.3.5b) = %q, want 2.3.5b", got)
	}

	// Explicit override takes precedence.
	if got := ResolveVersion("v2.4.0"); got != "2.4.0" {
		t.Errorf("ResolveVersion(v2.4.0) = %q, want 2.4.0", got)
	}
}

func TestResolveStyleModeOS(t *testing.T) {
	if got := ResolveStyle(nil); got != "enhanced" {
		t.Errorf("ResolveStyle(nil) = %q, want enhanced", got)
	}
	if got := ResolveStyle(&config.Config{ViewMode: config.ViewModeSimple}); got != "simple" {
		t.Errorf("ResolveStyle(simple) = %q, want simple", got)
	}
	if got := ResolveStyle(&config.Config{ViewMode: "classic"}); got != "classic" {
		t.Errorf("ResolveStyle(classic) = %q, want classic", got)
	}
	if got := ResolveStyle(&config.Config{ViewMode: config.ViewModeHealth}); got != "health" {
		t.Errorf("ResolveStyle(health demo) = %q, want health", got)
	}
	if got := ResolveStyle(&config.Config{
		ViewMode:  config.ViewModeHealth,
		APIConfig: &config.APIConfig{Provider: "easyweatherwidget", APIKey: "pro-uuid-key"},
	}); got != "health" {
		t.Errorf("ResolveStyle(health pro) = %q, want health", got)
	}
	if got := ResolveStyle(&config.Config{
		ViewMode:  config.ViewModeHealth,
		APIConfig: &config.APIConfig{Provider: "openweathermap", APIKey: "owm-key"},
	}); got != "enhanced" {
		t.Errorf("ResolveStyle(health free) = %q, want enhanced", got)
	}
	if got := ResolveStyle(&config.Config{ViewMode: "unknown"}); got != "enhanced" {
		t.Errorf("ResolveStyle(unknown) = %q, want enhanced", got)
	}

	// Mode resolution
	if got := ResolveMode(nil); got != "demo" {
		t.Errorf("ResolveMode(nil) = %q, want demo", got)
	}
	if got := ResolveMode(config.DefaultConfig()); got != "demo" {
		t.Errorf("ResolveMode(unlicensed) = %q, want demo", got)
	}
	if got := ResolveMode(&config.Config{APIConfig: &config.APIConfig{Provider: "openweathermap", APIKey: "owm-key"}}); got != "free" {
		t.Errorf("ResolveMode(owm) = %q, want free", got)
	}
	if got := ResolveMode(&config.Config{APIConfig: &config.APIConfig{Provider: "easyweatherwidget", APIKey: "FREE"}}); got != "free" {
		t.Errorf("ResolveMode(eww free) = %q, want free", got)
	}
	if got := ResolveMode(&config.Config{APIConfig: &config.APIConfig{Provider: "easyweatherwidget", APIKey: "pro-uuid-key"}}); got != "pro" {
		t.Errorf("ResolveMode(eww pro) = %q, want pro", got)
	}
	if got := ResolveMode(&config.Config{DatabaseConfig: &config.DatabaseConfig{Host: "localhost"}}); got != "free" {
		t.Errorf("ResolveMode(local_db) = %q, want free", got)
	}

	// OS resolution
	if got := ResolveOS("windows"); got != "windows" {
		t.Errorf("ResolveOS(windows) = %q, want windows", got)
	}
	if got := ResolveOS("darwin"); got != "macos" {
		t.Errorf("ResolveOS(darwin) = %q, want macos", got)
	}
	if got := ResolveOS("linux"); got != "linux" {
		t.Errorf("ResolveOS(linux) = %q, want linux", got)
	}
}

func TestSendStartupPing_MaxFiveAndOptOutAndErrors(t *testing.T) {
	var requests atomic.Int32
	var statusToReturn atomic.Int32
	statusToReturn.Store(http.StatusAccepted)
	var lastBody string

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		requests.Add(1)
		b, _ := io.ReadAll(r.Body)
		lastBody = string(b)
		w.WriteHeader(int(statusToReturn.Load()))
	}))
	defer srv.Close()

	c := &Client{
		Endpoint:   srv.URL,
		HTTPClient: srv.Client(),
		NowFunc:    func() time.Time { return time.Unix(1796032213, 0).UTC() },
		GOOS:       "darwin",
	}

	cfg := config.DefaultConfig()

	// Opted-out config never sends.
	cfg.TelemetryOptOut = true
	sent, err := c.SendStartupPing(context.Background(), cfg, "2.3.5", func(int) {
		t.Fatal("onSent must not be called when opted out")
	})
	if err != nil || sent {
		t.Fatalf("expected (false, nil) when opted out, got (%v, %v)", sent, err)
	}
	if requests.Load() != 0 {
		t.Fatalf("expected 0 HTTP requests when opted out, got %d", requests.Load())
	}

	// Error response does NOT increment TelemetryPingsSent.
	cfg.TelemetryOptOut = false
	statusToReturn.Store(http.StatusTooManyRequests)
	sent, err = c.SendStartupPing(context.Background(), cfg, "2.3.5", func(int) {
		t.Fatal("onSent must not be called on HTTP error")
	})
	if err == nil || sent {
		t.Fatalf("expected (false, err) on 429, got (%v, %v)", sent, err)
	}
	if cfg.TelemetryPingsSent != 0 {
		t.Fatalf("expected TelemetryPingsSent to remain 0 after error, got %d", cfg.TelemetryPingsSent)
	}

	// Sends 5 successful pings and stops on the 6th.
	requests.Store(0)
	statusToReturn.Store(http.StatusAccepted)
	for i := 1; i <= MaxPings; i++ {
		var callbackCount int
		sent, err := c.SendStartupPing(context.Background(), cfg, "2.3.5", func(newCount int) {
			callbackCount = newCount
			cfg.TelemetryPingsSent = newCount
		})
		if err != nil || !sent {
			t.Fatalf("ping %d expected (true, nil), got (%v, %v)", i, sent, err)
		}
		if callbackCount != i {
			t.Fatalf("ping %d expected newCount=%d, got %d", i, i, callbackCount)
		}
	}
	if !strings.Contains(lastBody, `"app_os":"macos"`) || strings.Contains(lastBody, "install_id") {
		t.Fatalf("unexpected request body: %s", lastBody)
	}

	// 6th call makes 0 HTTP requests.
	sent, err = c.SendStartupPing(context.Background(), cfg, "2.3.5", func(int) {
		t.Fatal("onSent must not be called after MaxPings reached")
	})
	if err != nil || sent {
		t.Fatalf("6th call expected (false, nil), got (%v, %v)", sent, err)
	}
	if requests.Load() != MaxPings {
		t.Fatalf("expected exactly %d HTTP requests total, got %d", MaxPings, requests.Load())
	}
}

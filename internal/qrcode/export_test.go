package qrcode

import (
	"bytes"
	"encoding/json"
	"strings"
	"testing"

	"weatherwidget/internal/config"
)

func TestBuildPayloadJSON(t *testing.T) {
	cities := []config.CityConfig{
		{Name: "New York", Region: "US", Latitude: 40.7128, Longitude: -74.006, Timezone: "America/New_York"},
		{Name: "Beijing", Region: "CN", Latitude: 39.906217, Longitude: 116.391276, Timezone: "Asia/Shanghai"},
	}
	got, err := BuildPayloadJSON("en-GB", cities, "425cbaa0-9019-428b-8356-6c69ec71d668")
	if err != nil {
		t.Fatalf("BuildPayloadJSON: %v", err)
	}

	var decoded ExportPayload
	if err := json.Unmarshal([]byte(got), &decoded); err != nil {
		t.Fatalf("unmarshal payload %q: %v", got, err)
	}
	if decoded.Locale != "en-GB" {
		t.Fatalf("locale = %q, want en-GB", decoded.Locale)
	}
	if len(decoded.Cities) != 2 || decoded.Cities[0].Name != "New York" || decoded.Cities[1].Name != "Beijing" {
		t.Fatalf("unexpected cities: %+v", decoded.Cities)
	}
	if decoded.APIConfig.APIKey != "425cbaa0-9019-428b-8356-6c69ec71d668" {
		t.Fatalf("apiKey = %q, want 425cbaa0-9019-428b-8356-6c69ec71d668", decoded.APIConfig.APIKey)
	}
}

func TestGeneratePNGAndDataURI(t *testing.T) {
	cities := []config.CityConfig{
		{Name: "London", Region: "GB", Latitude: 51.5074, Longitude: -0.1278, Timezone: "Europe/London"},
	}
	png, err := GeneratePNG("", cities, "425cbaa0-9019-428b-8356-6c69ec71d668", 200)
	if err != nil {
		t.Fatalf("GeneratePNG: %v", err)
	}
	if !bytes.HasPrefix(png, []byte{0x89, 'P', 'N', 'G'}) {
		t.Fatalf("expected PNG signature, got %x", png[:4])
	}
	uri, err := GenerateDataURI("en-GB", cities, "425cbaa0-9019-428b-8356-6c69ec71d668", 200)
	if err != nil {
		t.Fatalf("GenerateDataURI: %v", err)
	}
	if !strings.HasPrefix(uri, "data:image/png;base64,") {
		t.Fatalf("expected PNG data URI prefix, got %q", uri[:30])
	}
}

func TestGenerateSVGDataURI(t *testing.T) {
	cities := []config.CityConfig{
		{Name: "London", Region: "GB", Latitude: 51.5074, Longitude: -0.1278, Timezone: "Europe/London"},
	}
	uri, err := GenerateSVGDataURI("en-GB", cities, "425cbaa0-9019-428b-8356-6c69ec71d668")
	if err != nil {
		t.Fatalf("GenerateSVGDataURI: %v", err)
	}
	if !strings.HasPrefix(uri, "data:image/svg+xml;base64,") {
		t.Fatalf("expected SVG data URI prefix, got %q", uri[:30])
	}
}

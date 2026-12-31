// Package qrcode builds the Android settings import payload and renders it as a QR code PNG.
package qrcode

import (
	"encoding/base64"
	"encoding/json"
	"fmt"
	"strings"

	goqrcode "github.com/skip2/go-qrcode"

	"weatherwidget/internal/config"
)

// ExportCity matches the compact city schema expected by the Android app QR import.
type ExportCity struct {
	Name      string  `json:"name"`
	Region    string  `json:"region"`
	Latitude  float64 `json:"latitude"`
	Longitude float64 `json:"longitude"`
	Timezone  string  `json:"timezone,omitempty"`
}

// ExportAPIConfig holds only the API key for QR import.
type ExportAPIConfig struct {
	APIKey string `json:"apiKey"`
}

// ExportPayload is the compact JSON encoded into the import QR code.
type ExportPayload struct {
	Locale    string          `json:"locale"`
	Cities    []ExportCity    `json:"cities"`
	APIConfig ExportAPIConfig `json:"apiConfig"`
}

// BuildPayloadJSON serializes the locale, cities, and API key as compact JSON.
func BuildPayloadJSON(locale string, cities []config.CityConfig, apiKey string) (string, error) {
	if locale == "" {
		locale = "en-GB"
	}
	exportCities := make([]ExportCity, 0, len(cities))
	for _, c := range cities {
		exportCities = append(exportCities, ExportCity{
			Name:      c.Name,
			Region:    c.Region,
			Latitude:  c.Latitude,
			Longitude: c.Longitude,
			Timezone:  c.Timezone,
		})
	}
	payload := ExportPayload{
		Locale: locale,
		Cities: exportCities,
		APIConfig: ExportAPIConfig{
			APIKey: apiKey,
		},
	}
	data, err := json.Marshal(payload)
	if err != nil {
		return "", fmt.Errorf("marshal qr payload: %w", err)
	}
	return string(data), nil
}

// GeneratePNG encodes the import payload into a PNG QR code of the given pixel size.
func GeneratePNG(locale string, cities []config.CityConfig, apiKey string, size int) ([]byte, error) {
	payload, err := BuildPayloadJSON(locale, cities, apiKey)
	if err != nil {
		return nil, err
	}
	if size <= 0 {
		size = 256
	}
	qr, err := goqrcode.New(payload, goqrcode.Medium)
	if err != nil {
		return nil, fmt.Errorf("encode qr code: %w", err)
	}
	png, err := qr.PNG(size)
	if err != nil {
		return nil, fmt.Errorf("render qr png: %w", err)
	}
	return png, nil
}

// GenerateDataURI returns a base64 PNG data URI ready for use in an <img> element.
func GenerateDataURI(locale string, cities []config.CityConfig, apiKey string, size int) (string, error) {
	png, err := GeneratePNG(locale, cities, apiKey, size)
	if err != nil {
		return "", err
	}
	return "data:image/png;base64," + base64.StdEncoding.EncodeToString(png), nil
}

// GenerateSVGDataURI returns a base64 SVG data URI so WebView/browser <img>
// elements render razor-sharp QR modules at any DPI or display size.
func GenerateSVGDataURI(locale string, cities []config.CityConfig, apiKey string) (string, error) {
	payload, err := BuildPayloadJSON(locale, cities, apiKey)
	if err != nil {
		return "", err
	}
	qr, err := goqrcode.New(payload, goqrcode.Medium)
	if err != nil {
		return "", fmt.Errorf("encode qr code: %w", err)
	}
	qr.DisableBorder = true
	bitmap := qr.Bitmap()
	n := len(bitmap)
	if n == 0 {
		return "", fmt.Errorf("empty qr bitmap")
	}

	const quiet = 2
	total := n + quiet*2

	var b strings.Builder
	b.Grow(n*n*4 + 256)
	fmt.Fprintf(&b, `<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 %d %d" shape-rendering="crispEdges">`, total, total)
	fmt.Fprintf(&b, `<rect width="%d" height="%d" fill="#ffffff"/>`, total, total)
	b.WriteString(`<path fill="#000000" d="`)
	for y, row := range bitmap {
		for x, dark := range row {
			if dark {
				fmt.Fprintf(&b, "M%d,%dh1v1h-1z", x+quiet, y+quiet)
			}
		}
	}
	b.WriteString(`"/></svg>`)

	return "data:image/svg+xml;base64," + base64.StdEncoding.EncodeToString([]byte(b.String())), nil
}

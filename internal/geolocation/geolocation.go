// Package geolocation locates the current device on explicit user request.
package geolocation

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"math"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"weatherwidget/internal/tzlookup"
)

type coordinates struct {
	Latitude  float64
	Longitude float64
}

// Result contains a city and whether it was estimated from the public IP.
type Result struct {
	City City `json:"city"`
	IP   bool `json:"ip"`
}

// City includes coordinates even when either value is zero.
type City struct {
	Name      string  `json:"name"`
	Region    string  `json:"region"`
	Latitude  float64 `json:"latitude"`
	Longitude float64 `json:"longitude"`
	Timezone  string  `json:"timezone"`
}

type locator struct {
	client     *http.Client
	system     func(context.Context) (coordinates, error)
	reverseURL string
	ipURL      string
}

// Locate first uses the system location service, falling back to IP location
// only if the system location is unavailable.
func Locate(ctx context.Context) (Result, error) {
	l := locator{
		client:     &http.Client{Timeout: 10 * time.Second},
		system:     systemLocation,
		reverseURL: "https://api.bigdatacloud.net/data/reverse-geocode-client",
		ipURL:      "https://ipwho.is/",
	}
	return l.locate(ctx)
}

func (l locator) locate(ctx context.Context) (Result, error) {
	systemCtx, cancel := context.WithTimeout(ctx, 30*time.Second)
	pos, systemErr := l.system(systemCtx)
	cancel()
	if systemErr == nil && !validCoordinates(pos) {
		systemErr = fmt.Errorf("invalid system coordinates")
	}
	if systemErr != nil {
		if ctx.Err() != nil {
			return Result{}, ctx.Err()
		}
		result, err := l.locateIP(ctx)
		if err != nil {
			return Result{}, fmt.Errorf("system location: %v; IP location: %w", systemErr, err)
		}
		return result, nil
	}

	u, err := url.Parse(l.reverseURL)
	if err != nil {
		return Result{}, err
	}
	q := u.Query()
	q.Set("latitude", strconv.FormatFloat(pos.Latitude, 'f', -1, 64))
	q.Set("longitude", strconv.FormatFloat(pos.Longitude, 'f', -1, 64))
	q.Set("localityLanguage", "en")
	u.RawQuery = q.Encode()
	var response struct {
		City                 string `json:"city"`
		Locality             string `json:"locality"`
		CountryCode          string `json:"countryCode"`
		PrincipalSubdivision string `json:"principalSubdivision"`
	}
	if err := l.getJSON(ctx, u.String(), &response); err != nil {
		return Result{}, fmt.Errorf("reverse geocoding: %w", err)
	}
	name := response.City
	if strings.TrimSpace(name) == "" {
		name = response.Locality
	}
	city, err := makeCity(name, response.PrincipalSubdivision, response.CountryCode, pos)
	return Result{City: city}, err
}

func (l locator) locateIP(ctx context.Context) (Result, error) {
	var response struct {
		Success     bool     `json:"success"`
		Message     string   `json:"message"`
		City        string   `json:"city"`
		Region      string   `json:"region"`
		CountryCode string   `json:"country_code"`
		Latitude    *float64 `json:"latitude"`
		Longitude   *float64 `json:"longitude"`
	}
	if err := l.getJSON(ctx, l.ipURL, &response); err != nil {
		return Result{}, err
	}
	if !response.Success {
		return Result{}, fmt.Errorf("IP lookup failed: %s", response.Message)
	}
	if response.Latitude == nil || response.Longitude == nil {
		return Result{}, fmt.Errorf("IP lookup returned no coordinates")
	}
	city, err := makeCity(response.City, response.Region, response.CountryCode, coordinates{*response.Latitude, *response.Longitude})
	return Result{City: city, IP: true}, err
}

func makeCity(name, region, country string, pos coordinates) (City, error) {
	name, region, country = strings.TrimSpace(name), strings.TrimSpace(region), strings.TrimSpace(country)
	if name == "" || country == "" || !validCoordinates(pos) {
		return City{}, fmt.Errorf("location response is incomplete")
	}
	if region != "" && !strings.EqualFold(region, country) {
		country = region + ", " + country
	}
	tz := tzlookup.Lookup(pos.Latitude, pos.Longitude)
	if tz == "" {
		return City{}, fmt.Errorf("could not determine timezone")
	}
	if _, err := time.LoadLocation(tz); err != nil {
		return City{}, fmt.Errorf("invalid timezone: %w", err)
	}
	return City{Name: name, Region: country, Latitude: pos.Latitude, Longitude: pos.Longitude, Timezone: tz}, nil
}

func validCoordinates(pos coordinates) bool {
	return !math.IsNaN(pos.Latitude) && !math.IsNaN(pos.Longitude) &&
		!math.IsInf(pos.Latitude, 0) && !math.IsInf(pos.Longitude, 0) &&
		math.Abs(pos.Latitude) <= 90 && math.Abs(pos.Longitude) <= 180
}

func (l locator) getJSON(ctx context.Context, endpoint string, out interface{}) error {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, endpoint, nil)
	if err != nil {
		return err
	}
	req.Header.Set("Accept", "application/json")
	req.Header.Set("User-Agent", "WeatherWidget geolocation")
	resp, err := l.client.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("location service returned HTTP %d", resp.StatusCode)
	}
	if err := json.NewDecoder(io.LimitReader(resp.Body, 1<<20)).Decode(out); err != nil {
		return fmt.Errorf("invalid location response: %w", err)
	}
	return nil
}

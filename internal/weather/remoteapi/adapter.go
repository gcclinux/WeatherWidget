// Package remoteapi implements the WeatherProvider interface for remote weather APIs.
package remoteapi

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"log"
	"math"
	"net/http"
	"net/url"
	"strings"
	"time"

	"weatherwidget/internal/config"
	"weatherwidget/internal/tzlookup"
	"weatherwidget/internal/weather"
)

// CitySearchErrorKind classifies the failure stage of a city search request
// so UI layers can format localized messages appropriately.
type CitySearchErrorKind int

const (
	SearchErrInvalidProvider CitySearchErrorKind = iota + 1
	SearchErrRequest
	SearchErrAPIStatus
	SearchErrDecode
	SearchErrNotFound
)

// CitySearchError represents a structured error from SearchCity.
type CitySearchError struct {
	Kind       CitySearchErrorKind
	StatusCode int
	Query      string
	Err        error
}

func (e *CitySearchError) Error() string {
	switch e.Kind {
	case SearchErrInvalidProvider:
		return "unsupported provider for city search"
	case SearchErrRequest:
		if e.Err != nil {
			return e.Err.Error()
		}
		return "city search request failed"
	case SearchErrAPIStatus:
		return fmt.Sprintf("city search API error (status %d)", e.StatusCode)
	case SearchErrDecode:
		return fmt.Sprintf("invalid city search response: %v", e.Err)
	case SearchErrNotFound:
		return fmt.Sprintf("no city found matching %q", e.Query)
	default:
		return "city search failed"
	}
}

func (e *CitySearchError) Unwrap() error { return e.Err }

const (
	defaultOWMBaseURL       = "https://api.openweathermap.org"
	defaultWUBaseURL        = "https://api.weather.com"
	defaultEWWBaseURL       = "https://weather-gateway-ricardo.web.app"
	defaultOpenMeteoBaseURL = "https://api.open-meteo.com"
)

// RemoteAPIAdapter implements weather.WeatherProvider for remote weather APIs.
// It supports OpenWeatherMap, Weather Underground, EasyWeatherWidget, and Open-Meteo providers.
type RemoteAPIAdapter struct {
	client   *http.Client
	provider string // "openweathermap" | "weatherunderground" | "easyweatherwidget" | "openmeteo"
	apiKey   string
	BaseURL  string // Exported so tests can point to a mock server
}

// NewRemoteAPIAdapter creates a new RemoteAPIAdapter for the given provider and API key.
// The HTTP client is configured with a 10-second timeout.
func NewRemoteAPIAdapter(provider, apiKey string) *RemoteAPIAdapter {
	baseURL := defaultOWMBaseURL
	switch provider {
	case "weatherunderground":
		baseURL = defaultWUBaseURL
	case "easyweatherwidget":
		baseURL = defaultEWWBaseURL
	case "openmeteo":
		baseURL = defaultOpenMeteoBaseURL
	}
	var transport http.RoundTripper
	if http.DefaultClient != nil {
		transport = http.DefaultClient.Transport
	}
	return &RemoteAPIAdapter{
		client: &http.Client{
			Timeout:   10 * time.Second,
			Transport: transport,
		},
		provider: provider,
		apiKey:   apiKey,
		BaseURL:  baseURL,
	}
}

// SearchCity looks up city metadata (canonical name, region/country, coordinates,
// and offline IANA timezone) using the configured remote provider.
func (r *RemoteAPIAdapter) SearchCity(ctx context.Context, name, region string) (config.CityConfig, error) {
	name, region = normalizeSearchLocation(name, region)
	key := strings.TrimSpace(r.apiKey)

	var endpoint string
	switch r.provider {
	case "easyweatherwidget":
		if key == "" {
			key = "free"
		}
		query := name
		if region != "" {
			query = name + "," + region
		}
		endpoint = fmt.Sprintf("%s/api/v1/weather-news/key=%s/%s",
			strings.TrimRight(r.BaseURL, "/"), url.PathEscape(key), url.PathEscape(query))
	case "openweathermap":
		q := name
		if region != "" {
			q = name + "," + region
		}
		params := url.Values{"q": {q}, "limit": {"1"}, "appid": {key}}
		endpoint = strings.TrimRight(r.BaseURL, "/") + "/geo/1.0/direct?" + params.Encode()
	default:
		return config.CityConfig{}, &CitySearchError{Kind: SearchErrInvalidProvider, Query: name}
	}

	req, err := http.NewRequestWithContext(ctx, http.MethodGet, endpoint, nil)
	if err != nil {
		return config.CityConfig{}, &CitySearchError{Kind: SearchErrRequest, Query: name, Err: err}
	}
	resp, err := r.client.Do(req)
	if err != nil {
		return config.CityConfig{}, &CitySearchError{Kind: SearchErrRequest, Query: name, Err: err}
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		return config.CityConfig{}, &CitySearchError{Kind: SearchErrAPIStatus, StatusCode: resp.StatusCode, Query: name}
	}

	var city config.CityConfig
	if r.provider == "easyweatherwidget" {
		var result struct {
			CityName     string  `json:"city_name"`
			CountryCode  string  `json:"country_code"`
			Neighborhood string  `json:"Neighborhood"`
			Country      string  `json:"Country"`
			Lat          float64 `json:"lat"`
			Lon          float64 `json:"lon"`
		}
		if err := json.NewDecoder(resp.Body).Decode(&result); err != nil {
			return city, &CitySearchError{Kind: SearchErrDecode, Query: name, Err: err}
		}
		cityName := result.CityName
		if cityName == "" {
			cityName = result.Neighborhood
		}
		countryCode := result.CountryCode
		if countryCode == "" {
			countryCode = result.Country
		}
		city = config.CityConfig{
			Name:      cityName,
			Region:    countryCode,
			Latitude:  result.Lat,
			Longitude: result.Lon,
		}
	} else {
		var results []struct {
			Name    string  `json:"name"`
			Country string  `json:"country"`
			State   string  `json:"state"`
			Lat     float64 `json:"lat"`
			Lon     float64 `json:"lon"`
		}
		if err := json.NewDecoder(resp.Body).Decode(&results); err != nil {
			return city, &CitySearchError{Kind: SearchErrDecode, Query: name, Err: err}
		}
		if len(results) > 0 {
			res := results[0]
			city = config.CityConfig{
				Name:      res.Name,
				Region:    res.Country,
				Latitude:  res.Lat,
				Longitude: res.Lon,
			}
			if res.State != "" {
				city.Region = res.State + ", " + city.Region
			}
		}
	}

	if city.Name == "" {
		return city, &CitySearchError{Kind: SearchErrNotFound, Query: name}
	}
	city.Timezone = tzlookup.Lookup(city.Latitude, city.Longitude)
	return city, nil
}

// FetchWeather retrieves current weather data for the given city from the configured provider.
func (r *RemoteAPIAdapter) FetchWeather(ctx context.Context, city config.CityConfig) (*weather.WeatherData, error) {
	switch r.provider {
	case "openweathermap":
		return r.fetchOWM(ctx, city)
	case "weatherunderground":
		return r.fetchWU(ctx, city)
	case "easyweatherwidget":
		return r.fetchEWW(ctx, city)
	case "openmeteo":
		return r.fetchOpenMeteo(ctx, city)
	default:
		return nil, fmt.Errorf("unsupported provider: %s", r.provider)
	}
}

// TestConnection performs a lightweight API call to verify the credentials are valid.
func (r *RemoteAPIAdapter) TestConnection(ctx context.Context) error {
	switch r.provider {
	case "openweathermap":
		return r.testOWM(ctx)
	case "weatherunderground":
		return r.testWU(ctx)
	case "easyweatherwidget":
		return r.testEWW(ctx)
	case "openmeteo":
		return r.testOpenMeteo(ctx)
	default:
		return fmt.Errorf("unsupported provider: %s", r.provider)
	}
}

// --- OpenWeatherMap implementation ---

// owmPrecip represents OpenWeatherMap precipitation volume objects ("rain" or "snow").
type owmPrecip struct {
	OneHour   *float64 `json:"1h"` // mm in the last 1 hour (mm/h)
	ThreeHour *float64 `json:"3h"` // mm in the last 3 hours
}

// owmResponse represents the relevant fields from the OpenWeatherMap current weather API.
type owmResponse struct {
	Name       string  `json:"name"`
	Timezone   int     `json:"timezone"`   // offset in seconds from UTC
	Visibility float64 `json:"visibility"` // visibility in meters
	Main       struct {
		Temp      float64 `json:"temp"`
		FeelsLike float64 `json:"feels_like"`
		Humidity  int     `json:"humidity"`
		DewPoint  float64 `json:"dew_point"`
		Pressure  float64 `json:"pressure"` // hPa
	} `json:"main"`
	Wind struct {
		Speed float64 `json:"speed"` // m/s
		Deg   int     `json:"deg"`   // degrees
		Gust  float64 `json:"gust"`  // m/s; optional
	} `json:"wind"`
	Clouds struct {
		All int `json:"all"` // cloudiness %
	} `json:"clouds"`
	Rain    *owmPrecip `json:"rain"`
	Snow    *owmPrecip `json:"snow"`
	Weather []struct {
		ID          int    `json:"id"`
		Description string `json:"description"`
	} `json:"weather"`
	Sys struct {
		Sunrise int64 `json:"sunrise"` // Unix UTC timestamp
		Sunset  int64 `json:"sunset"`  // Unix UTC timestamp
	} `json:"sys"`
	Uvi     float64     `json:"uvi"` // UV index (not in standard current endpoint, but present in One Call)
	Cod     interface{} `json:"cod"` // can be int or string
	Message string      `json:"message"`
}

// owmPrecipRate derives total precipitation rate in mm/h from OWM rain/snow
// objects, preferring 1h volume and falling back to 3h/3. Returns nil if neither
// is present.
func owmPrecipRate(rain, snow *owmPrecip) *float64 {
	var total float64
	hasRate := false
	for _, p := range []*owmPrecip{rain, snow} {
		if p == nil {
			continue
		}
		if p.OneHour != nil {
			total += *p.OneHour
			hasRate = true
		} else if p.ThreeHour != nil {
			total += *p.ThreeHour / 3.0
			hasRate = true
		}
	}
	if !hasRate {
		return nil
	}
	return floatPtr(total)
}

func (r *RemoteAPIAdapter) fetchOWM(ctx context.Context, city config.CityConfig) (*weather.WeatherData, error) {
	u, err := url.Parse(r.BaseURL + "/data/2.5/weather")
	if err != nil {
		return nil, fmt.Errorf("parse URL: %w", err)
	}

	q := u.Query()
	if city.Latitude != 0 || city.Longitude != 0 {
		q.Set("lat", fmt.Sprintf("%f", city.Latitude))
		q.Set("lon", fmt.Sprintf("%f", city.Longitude))
	} else {
		q.Set("q", city.Name+","+city.Region)
	}
	q.Set("appid", r.apiKey)
	q.Set("units", "metric")
	u.RawQuery = q.Encode()

	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u.String(), nil)
	if err != nil {
		return nil, fmt.Errorf("create request: %w", err)
	}

	log.Printf("fetching weather from OWM for %s (%f, %f)...", city.Name, city.Latitude, city.Longitude)
	resp, err := r.client.Do(req)
	if err != nil {
		log.Printf("OWM network error for %s: %v", city.Name, err)
		return nil, fmt.Errorf("execute request: %w", err)
	}
	defer resp.Body.Close()

	body, err := io.ReadAll(resp.Body)
	if err != nil {
		return nil, fmt.Errorf("read response: %w", err)
	}

	if resp.StatusCode != http.StatusOK {
		log.Printf("OWM API error for %s: status %d, body: %s", city.Name, resp.StatusCode, string(body))
		return nil, fmt.Errorf("OWM API error (status %d): %s", resp.StatusCode, string(body))
	}

	var owm owmResponse
	if err := json.Unmarshal(body, &owm); err != nil {
		return nil, fmt.Errorf("parse OWM response: %w", err)
	}

	if len(owm.Weather) == 0 {
		return nil, fmt.Errorf("OWM response missing weather data")
	}

	now := time.Now().UTC()
	var localTime time.Time
	if loc, err := time.LoadLocation(city.Timezone); err == nil && city.Timezone != "" {
		localTime = now.In(loc)
	} else if owm.Timezone != 0 {
		localTime = now.In(time.FixedZone("CityZone", owm.Timezone))
	} else {
		localTime = now
	}

	temp := int(math.Round(owm.Main.Temp))
	log.Printf("successfully fetched weather for %s from OWM: %d°C, %s", city.Name, temp, owm.Weather[0].Description)

	// OWM returns wind speed in m/s; convert to km/h.
	windSpeedKmh := owm.Wind.Speed * 3.6
	windGustKmh := owm.Wind.Gust * 3.6

	return &weather.WeatherData{
		CityName:      city.Name,
		Region:        city.Region,
		Temperature:   temp,
		Description:   owm.Weather[0].Description,
		IconCode:      mapOWMConditionToIcon(owm.Weather[0].ID),
		LocalTime:     localTime,
		FetchedAt:     now,
		Humidity:      owm.Main.Humidity,
		WindSpeed:     windSpeedKmh,
		WindDirection: owm.Wind.Deg,
		WindGust:      windGustKmh,
		DewPoint:      owm.Main.DewPoint,
		Pressure:      owm.Main.Pressure,
		UVIndex:       owm.Uvi,
		FeelsLike:     floatPtr(owm.Main.FeelsLike),
		Clouds:        owm.Clouds.All,
		Visibility:    owm.Visibility,
		Sunrise:       owm.Sys.Sunrise,
		Sunset:        owm.Sys.Sunset,
		PrecipRate:    owmPrecipRate(owm.Rain, owm.Snow),
	}, nil
}

func (r *RemoteAPIAdapter) testOWM(ctx context.Context) error {
	key := strings.TrimSpace(r.apiKey)
	if key == "" {
		return fmt.Errorf("API key is required")
	}

	// Use a lightweight call with a known city to verify the API key.
	u, err := url.Parse(r.BaseURL + "/data/2.5/weather")
	if err != nil {
		return fmt.Errorf("parse URL: %w", err)
	}

	q := u.Query()
	q.Set("q", "London")
	q.Set("appid", key)
	q.Set("units", "metric")
	u.RawQuery = q.Encode()

	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u.String(), nil)
	if err != nil {
		return fmt.Errorf("create request: %w", err)
	}

	resp, err := r.client.Do(req)
	if err != nil {
		return fmt.Errorf("connection test failed: %w", err)
	}
	defer resp.Body.Close()

	if resp.StatusCode == http.StatusUnauthorized {
		return fmt.Errorf("invalid API key")
	}
	if resp.StatusCode != http.StatusOK {
		body, _ := io.ReadAll(resp.Body)
		return fmt.Errorf("API test failed (status %d): %s", resp.StatusCode, string(body))
	}

	return nil
}

// mapOWMConditionToIcon maps OpenWeatherMap condition IDs to internal icon codes.
// See: https://openweathermap.org/weather-conditions
func mapOWMConditionToIcon(id int) string {
	switch {
	case id >= 200 && id <= 299:
		return weather.IconStorm
	case id >= 300 && id <= 399:
		return weather.IconRain
	case id == 502 || id == 503 || id == 504:
		return weather.IconHeavyRain
	case id >= 500 && id <= 599:
		return weather.IconRain
	case id >= 600 && id <= 699:
		return weather.IconSnow
	case id >= 700 && id <= 799:
		return weather.IconFog
	case id == 800:
		return weather.IconClear
	case id >= 801 && id <= 803:
		return weather.IconPartlyCloudy
	case id == 804:
		return weather.IconCloudy
	default:
		return weather.IconCloudy
	}
}

// --- Weather Underground implementation ---

// wuResponse represents the relevant fields from the Weather Underground PWS API.
type wuResponse struct {
	Observations []wuObservation `json:"observations"`
}

type wuObservation struct {
	StationID    string   `json:"stationID"`
	Neighborhood string   `json:"neighborhood"`
	Humidity     float64  `json:"humidity"`
	WindDir      int      `json:"winddir"`
	Metric       wuMetric `json:"metric"`
}

type wuMetric struct {
	Temp       float64 `json:"temp"`
	WindSpeed  float64 `json:"windSpeed"`
	WindGust   float64 `json:"windGust"`
	PrecipRate float64 `json:"precipRate"`
	DewPoint   float64 `json:"dewpt"`
	Pressure   float64 `json:"pressure"`
}

func (r *RemoteAPIAdapter) fetchWU(ctx context.Context, city config.CityConfig) (*weather.WeatherData, error) {
	u, err := url.Parse(r.BaseURL + "/v2/pws/observations/current")
	if err != nil {
		return nil, fmt.Errorf("parse URL: %w", err)
	}

	q := u.Query()
	q.Set("stationId", city.Name)
	q.Set("format", "json")
	q.Set("units", "m")
	q.Set("apiKey", r.apiKey)
	u.RawQuery = q.Encode()

	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u.String(), nil)
	if err != nil {
		return nil, fmt.Errorf("create request: %w", err)
	}

	resp, err := r.client.Do(req)
	if err != nil {
		return nil, fmt.Errorf("execute request: %w", err)
	}
	defer resp.Body.Close()

	body, err := io.ReadAll(resp.Body)
	if err != nil {
		return nil, fmt.Errorf("read response: %w", err)
	}

	if resp.StatusCode == http.StatusNoContent {
		return nil, fmt.Errorf("WU station %q not found or has no recent data (status 204) — ensure city Name is a valid PWS station ID (e.g. KLAX, IWARSAW123)", city.Name)
	}
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("WU API error (status %d): %s", resp.StatusCode, string(body))
	}

	var wu wuResponse
	if err := json.Unmarshal(body, &wu); err != nil {
		return nil, fmt.Errorf("parse WU response: %w", err)
	}

	if len(wu.Observations) == 0 {
		return nil, fmt.Errorf("WU response missing observation data")
	}

	obs := wu.Observations[0]
	now := time.Now().UTC()

	// Load the city's timezone for local time calculation.
	loc, err := time.LoadLocation(city.Timezone)
	if err != nil {
		loc = time.UTC
	}

	temp := int(math.Round(obs.Metric.Temp))
	icon, description := deriveWUCondition(obs)
	return &weather.WeatherData{
		CityName:      city.Name,
		Region:        city.Region,
		Temperature:   temp,
		Description:   description,
		IconCode:      icon,
		LocalTime:     now.In(loc),
		FetchedAt:     now,
		Humidity:      int(obs.Humidity),
		WindSpeed:     obs.Metric.WindSpeed,
		WindDirection: obs.WindDir,
		WindGust:      obs.Metric.WindGust,
		DewPoint:      obs.Metric.DewPoint,
		Pressure:      obs.Metric.Pressure,
	}, nil
}

func (r *RemoteAPIAdapter) testWU(ctx context.Context) error {
	u, err := url.Parse(r.BaseURL + "/v2/pws/observations/current")
	if err != nil {
		return fmt.Errorf("parse URL: %w", err)
	}

	q := u.Query()
	q.Set("stationId", "KLAX") // well-known station for testing
	q.Set("format", "json")
	q.Set("units", "m")
	q.Set("apiKey", r.apiKey)
	u.RawQuery = q.Encode()

	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u.String(), nil)
	if err != nil {
		return fmt.Errorf("create request: %w", err)
	}

	resp, err := r.client.Do(req)
	if err != nil {
		return fmt.Errorf("connection test failed: %w", err)
	}
	defer resp.Body.Close()

	if resp.StatusCode == http.StatusUnauthorized {
		return fmt.Errorf("invalid API key")
	}
	if resp.StatusCode != http.StatusOK && resp.StatusCode != http.StatusNoContent {
		body, _ := io.ReadAll(resp.Body)
		return fmt.Errorf("API test failed (status %d): %s", resp.StatusCode, string(body))
	}

	return nil
}

// deriveWUCondition infers a human-readable description and icon from PWS sensor
// readings, since the PWS current-conditions endpoint does not return a condition
// string or icon code.
func deriveWUCondition(obs wuObservation) (icon, description string) {
	switch {
	case obs.Metric.PrecipRate > 5:
		return weather.IconHeavyRain, "Heavy Rain"
	case obs.Metric.PrecipRate > 0:
		return weather.IconRain, "Rain"
	case obs.Metric.WindSpeed > 50:
		return weather.IconCloudy, "Very Windy"
	case obs.Metric.WindSpeed > 30:
		return weather.IconCloudy, "Windy"
	case obs.Humidity > 90:
		return weather.IconFog, "Foggy"
	case obs.Humidity > 70:
		return weather.IconCloudy, "Cloudy"
	case obs.Humidity > 50:
		return weather.IconPartlyCloudy, "Partly Cloudy"
	default:
		return weather.IconClear, "Clear"
	}
}

// mapWUConditionToIcon maps Weather Underground icon codes to internal icon codes.
// WU uses numeric icon codes; we map common ranges to our internal set.
func mapWUConditionToIcon(code int) string {
	switch {
	case code == 0 || code == 1 || code == 2:
		return weather.IconStorm
	case code >= 3 && code <= 4:
		return weather.IconStorm
	case code >= 5 && code <= 8:
		return weather.IconSnow
	case code >= 9 && code <= 12:
		return weather.IconRain
	case code >= 13 && code <= 18:
		return weather.IconSnow
	case code >= 19 && code <= 22:
		return weather.IconFog
	case code >= 23 && code <= 24:
		return weather.IconCloudy // windy
	case code >= 25 && code <= 26:
		return weather.IconCloudy
	case code >= 27 && code <= 30:
		return weather.IconPartlyCloudy
	case code >= 31 && code <= 34:
		return weather.IconClear
	case code >= 35 && code <= 40:
		return weather.IconRain
	case code >= 41 && code <= 43:
		return weather.IconSnow
	case code == 44:
		return weather.IconPartlyCloudy
	case code >= 45 && code <= 47:
		return weather.IconStorm
	default:
		return weather.IconCloudy
	}
}

// --- EasyWeatherWidget implementation ---

// ewwWeather represents the nested weather object from the EasyWeatherWidget weather-news API.
type ewwWeather struct {
	Temp           float64  `json:"Temp"`
	FeelsLike      *float64 `json:"FeelsLike"`
	FreeText       string   `json:"FreeText"`
	Humidity       int      `json:"Humidity"`
	WindSpeed      float64  `json:"WindSpeed"`
	WindDir        int      `json:"WindDir"`
	WindGust       float64  `json:"WindGust"`
	DewPt          float64  `json:"DewPt"`
	Pressure       float64  `json:"Pressure"`
	UV             float64  `json:"UV"`
	Clouds         int      `json:"Clouds"`
	Visibility     float64  `json:"Visibility"`
	Sunrise        int64    `json:"-"`
	Sunset         int64    `json:"-"`
	PrecipRate     *float64 `json:"PrecipRate"`
	PrecipTotal    *float64 `json:"PrecipTotal"`
	SolarRadiation *float64 `json:"SolarRadiation"`
	HeatIndex      *float64 `json:"HeatIndex"`
	WindChill      *float64 `json:"WindChill"`
}

// ewwWeatherSnake mirrors the snake_case keys emitted by the gateway
// (e.g. "wind_speed", "feels_like"), which the PascalCase tags cannot match.
type ewwWeatherSnake struct {
	Temp           *float64        `json:"temp"`
	FeelsLike      *float64        `json:"feels_like"`
	FreeText       *string         `json:"description"`
	WindSpeed      *float64        `json:"wind_speed"`
	WindDir        *int            `json:"wind_dir"`
	WindGust       *float64        `json:"wind_gust"`
	DewPt          *float64        `json:"dewpt"`
	Sunrise        json.RawMessage `json:"sunrise"`
	Sunset         json.RawMessage `json:"sunset"`
	PrecipRate     *float64        `json:"precip_rate"`
	PrecipTotal    *float64        `json:"precip_total"`
	SolarRadiation *float64        `json:"solar_radiation"`
	HeatIndex      *float64        `json:"heat_index"`
	WindChill      *float64        `json:"wind_chill"`
}

// UnmarshalJSON accepts both PascalCase and snake_case keys. Sunrise/sunset may
// be Unix timestamps or RFC3339 strings.
func (w *ewwWeather) UnmarshalJSON(b []byte) error {
	type plain ewwWeather
	var p plain
	if err := json.Unmarshal(b, &p); err != nil {
		return err
	}
	var s ewwWeatherSnake
	if err := json.Unmarshal(b, &s); err != nil {
		return err
	}
	setF := func(dst *float64, src *float64) {
		if src != nil {
			*dst = *src
		}
	}
	setP := func(dst **float64, src *float64) {
		if src != nil && *dst == nil {
			*dst = src
		}
	}
	setF(&p.Temp, s.Temp)
	setF(&p.WindSpeed, s.WindSpeed)
	setF(&p.WindGust, s.WindGust)
	setF(&p.DewPt, s.DewPt)
	if s.FeelsLike != nil {
		p.FeelsLike = s.FeelsLike
	}
	if s.FreeText != nil && p.FreeText == "" {
		p.FreeText = *s.FreeText
	}
	if s.WindDir != nil {
		p.WindDir = *s.WindDir
	}
	setP(&p.PrecipRate, s.PrecipRate)
	setP(&p.PrecipTotal, s.PrecipTotal)
	setP(&p.SolarRadiation, s.SolarRadiation)
	setP(&p.HeatIndex, s.HeatIndex)
	setP(&p.WindChill, s.WindChill)
	var err error
	if p.Sunrise, err = parseUnixOrTime(s.Sunrise); err != nil {
		return fmt.Errorf("sunrise: %w", err)
	}
	if p.Sunset, err = parseUnixOrTime(s.Sunset); err != nil {
		return fmt.Errorf("sunset: %w", err)
	}
	*w = ewwWeather(p)
	return nil
}

func parseUnixOrTime(raw json.RawMessage) (int64, error) {
	if len(raw) == 0 || string(raw) == "null" {
		return 0, nil
	}
	var n int64
	if err := json.Unmarshal(raw, &n); err == nil {
		return n, nil
	}
	var str string
	if err := json.Unmarshal(raw, &str); err != nil {
		return 0, fmt.Errorf("expected Unix timestamp or RFC3339 string: %w", err)
	}
	t, err := time.Parse(time.RFC3339Nano, str)
	if err != nil {
		return 0, fmt.Errorf("invalid RFC3339 timestamp %q: %w", str, err)
	}
	return t.Unix(), nil
}

type ewwForecast struct {
	TodayTempMax       *float64 `json:"today_temp_max"`
	TodayTempMin       *float64 `json:"today_temp_min"`
	TodayWeatherCode   int      `json:"today_weather_code"`
	TodayPrecipProbMax int      `json:"today_precip_prob_max"`
	TodayPrecipSumMM   *float64 `json:"today_precip_sum_mm"`
	TodayUVMax         *float64 `json:"today_uv_max"`
	TodayGustMax       *float64 `json:"today_gust_max"`
	TodaySummary       string   `json:"today_summary"`

	TomorrowTempMax       *float64 `json:"tomorrow_temp_max"`
	TomorrowTempMin       *float64 `json:"tomorrow_temp_min"`
	TomorrowWeatherCode   int      `json:"tomorrow_weather_code"`
	TomorrowPrecipProbMax int      `json:"tomorrow_precip_prob_max"`
	TomorrowPrecipSumMM   *float64 `json:"tomorrow_precip_sum_mm"`
	TomorrowUVMax         *float64 `json:"tomorrow_uv_max"`
	TomorrowGustMax       *float64 `json:"tomorrow_gust_max"`
	TomorrowSummary       string   `json:"tomorrow_summary"`
}

type ewwAlert struct {
	Sender      string `json:"sender"`
	Event       string `json:"event"`
	Description string `json:"description"`
	Start       int64  `json:"start"`
	End         int64  `json:"end"`
}

type ewwNewsItem struct {
	Category    string `json:"category"`
	Symbol      string `json:"symbol"`
	FullName    string `json:"full_name"`
	StatusText  string `json:"status_text"`
	StatusLevel int    `json:"status_level"`
	SourcesText string `json:"sources_text"`
}

// ewwResponse represents the relevant fields from the EasyWeatherWidget weather-news API.
type ewwResponse struct {
	CityName     string                `json:"city_name"`
	CountryCode  string                `json:"country_code"`
	Lat          float64               `json:"lat"`
	Lon          float64               `json:"lon"`
	ObsTimeUTC   string                `json:"obstimeutc"`
	ObsTimeLocal string                `json:"obstimelocal"`
	Weather      ewwWeather            `json:"weather"`
	Pollution    *ewwPollutionResponse `json:"pollution"`
	Forecast     *ewwForecast          `json:"forecast"`
	Alert        *ewwAlert             `json:"alert"`
	NewsItems    []ewwNewsItem         `json:"news_items"`
}

// ewwPollutionResponse represents the pollution object returned by the
// EWW weather-news endpoint. AQI is an integer index 1-5; the rest are float64
// concentrations in µg/m³.
type ewwPollutionResponse struct {
	AQI  int     `json:"aqi"`
	CO   float64 `json:"co"`
	NO   float64 `json:"no"`
	NO2  float64 `json:"no2"`
	O3   float64 `json:"o3"`
	SO2  float64 `json:"so2"`
	PM25 float64 `json:"pm2_5"`
	PM10 float64 `json:"pm10"`
	NH3  float64 `json:"nh3"`
}

// intPtr and floatPtr return pointers to copies of their arguments, used to
// mark a pollution reading as present (Requirement 1.3).
func intPtr(v int) *int           { return &v }
func floatPtr(v float64) *float64 { return &v }

func (r *RemoteAPIAdapter) fetchEWW(ctx context.Context, city config.CityConfig) (*weather.WeatherData, error) {
	// When no API key is set, only default cities are allowed.
	if r.apiKey == "" {
		if !config.IsDefaultCity(city) {
			return nil, fmt.Errorf("no API key configured — only default cities are available without a license")
		}
	}

	key := r.apiKey
	if key == "" {
		key = "free"
	}
	reqURL := fmt.Sprintf("%s/api/v1/weather-news/key=%s/%s,%s", r.BaseURL, key, city.Name, city.Region)

	req, err := http.NewRequestWithContext(ctx, http.MethodGet, reqURL, nil)
	if err != nil {
		return nil, fmt.Errorf("create request: %w", err)
	}

	log.Printf("fetching weather-news from EWW for %s,%s...", city.Name, city.Region)
	resp, err := r.client.Do(req)
	if err != nil {
		log.Printf("EWW network error for %s: %v", city.Name, err)
		return nil, fmt.Errorf("execute request: %w", err)
	}
	defer resp.Body.Close()

	body, err := io.ReadAll(resp.Body)
	if err != nil {
		return nil, fmt.Errorf("read response: %w", err)
	}

	if resp.StatusCode != http.StatusOK {
		log.Printf("EWW API error for %s: status %d, body: %s", city.Name, resp.StatusCode, string(body))
		return nil, fmt.Errorf("EWW API error (status %d): %s", resp.StatusCode, string(body))
	}

	var eww ewwResponse
	if err := json.Unmarshal(body, &eww); err != nil {
		return nil, fmt.Errorf("parse EWW response: %w", err)
	}

	loc, err := time.LoadLocation(city.Timezone)
	if err != nil {
		loc = time.UTC
	}

	now := time.Now()
	localTime := now.In(loc)

	// Parse ObsTimeLocal as the local observation time if provided.
	if eww.ObsTimeLocal != "" {
		for _, layout := range []string{
			time.RFC3339,
			time.RFC3339Nano,
			"2006-01-02 15:04:05",
			"2006-01-02T15:04:05",
			"2006-01-02 15:04",
		} {
			if parsed, err := time.ParseInLocation(layout, eww.ObsTimeLocal, loc); err == nil {
				localTime = parsed.In(loc)
				break
			}
		}
	}

	temp := int(math.Round(eww.Weather.Temp))
	log.Printf("successfully fetched weather for %s from EWW: %d°C, %s", city.Name, temp, eww.Weather.FreeText)

	data := &weather.WeatherData{
		CityName:       city.Name,
		Region:         city.Region,
		Temperature:    temp,
		Description:    eww.Weather.FreeText,
		IconCode:       mapEWWFreeTextToIcon(eww.Weather.FreeText),
		LocalTime:      localTime,
		FetchedAt:      now.UTC(),
		Humidity:       eww.Weather.Humidity,
		WindSpeed:      eww.Weather.WindSpeed * 3.6,
		WindDirection:  eww.Weather.WindDir,
		WindGust:       eww.Weather.WindGust * 3.6,
		DewPoint:       eww.Weather.DewPt,
		Pressure:       eww.Weather.Pressure,
		UVIndex:        eww.Weather.UV,
		FeelsLike:      eww.Weather.FeelsLike,
		Clouds:         eww.Weather.Clouds,
		Visibility:     eww.Weather.Visibility,
		Sunrise:        eww.Weather.Sunrise,
		Sunset:         eww.Weather.Sunset,
		PrecipRate:     eww.Weather.PrecipRate,
		PrecipTotal:    eww.Weather.PrecipTotal,
		SolarRadiation: eww.Weather.SolarRadiation,
		HeatIndex:      eww.Weather.HeatIndex,
		WindChill:      eww.Weather.WindChill,
	}

	if fc := eww.Forecast; fc != nil {
		data.Forecast = &weather.ForecastData{
			TodayTempMax:          fc.TodayTempMax,
			TodayTempMin:          fc.TodayTempMin,
			TodayWeatherCode:      fc.TodayWeatherCode,
			TodayPrecipProbMax:    fc.TodayPrecipProbMax,
			TodayPrecipSumMM:      fc.TodayPrecipSumMM,
			TodayUVMax:            fc.TodayUVMax,
			TodayGustMax:          fc.TodayGustMax,
			TodaySummary:          fc.TodaySummary,
			TomorrowTempMax:       fc.TomorrowTempMax,
			TomorrowTempMin:       fc.TomorrowTempMin,
			TomorrowWeatherCode:   fc.TomorrowWeatherCode,
			TomorrowPrecipProbMax: fc.TomorrowPrecipProbMax,
			TomorrowPrecipSumMM:   fc.TomorrowPrecipSumMM,
			TomorrowUVMax:         fc.TomorrowUVMax,
			TomorrowGustMax:       fc.TomorrowGustMax,
			TomorrowSummary:       fc.TomorrowSummary,
		}
	}

	if al := eww.Alert; al != nil {
		data.Alert = &weather.AlertData{
			Sender:      al.Sender,
			Event:       al.Event,
			Description: al.Description,
			Start:       al.Start,
			End:         al.End,
		}
	}

	if len(eww.NewsItems) > 0 {
		items := make([]weather.NewsItem, len(eww.NewsItems))
		for i, ni := range eww.NewsItems {
			items[i] = weather.NewsItem{
				Category:    ni.Category,
				Symbol:      ni.Symbol,
				FullName:    ni.FullName,
				StatusText:  ni.StatusText,
				StatusLevel: ni.StatusLevel,
				SourcesText: ni.SourcesText,
			}
		}
		data.NewsItems = items
	}

	if pol := eww.Pollution; pol != nil {
		data.AQI = intPtr(pol.AQI)
		data.CO = floatPtr(pol.CO)
		data.NO = floatPtr(pol.NO)
		data.NO2 = floatPtr(pol.NO2)
		data.O3 = floatPtr(pol.O3)
		data.SO2 = floatPtr(pol.SO2)
		data.NH3 = floatPtr(pol.NH3)
		data.PM25 = floatPtr(pol.PM25)
		data.PM10 = floatPtr(pol.PM10)
	}

	return data, nil
}

func (r *RemoteAPIAdapter) testEWW(ctx context.Context) error {
	key := strings.TrimSpace(r.apiKey)
	if key == "" {
		return fmt.Errorf("API key is required")
	}
	testCity := "London,GB"
	reqURL := fmt.Sprintf("%s/api/v1/weather-news/key=%s/%s", r.BaseURL, key, testCity)

	req, err := http.NewRequestWithContext(ctx, http.MethodGet, reqURL, nil)
	if err != nil {
		return fmt.Errorf("create request: %w", err)
	}

	resp, err := r.client.Do(req)
	if err != nil {
		return fmt.Errorf("connection test failed: %w", err)
	}
	defer resp.Body.Close()

	if resp.StatusCode == http.StatusUnauthorized {
		return fmt.Errorf("invalid API key")
	}
	if resp.StatusCode != http.StatusOK {
		body, _ := io.ReadAll(resp.Body)
		return fmt.Errorf("API test failed (status %d): %s", resp.StatusCode, string(body))
	}

	return nil
}

// mapEWWFreeTextToIcon maps EasyWeatherWidget FreeText descriptions to internal icon codes.
// It performs case-insensitive keyword matching with the following priority order:
// storm/thunder → snow → heavy rain → rain/drizzle → fog/mist/haze → partly/scattered/few/broken clouds → cloud/overcast → clear → default partly_cloudy.
func mapEWWFreeTextToIcon(freeText string) string {
	lower := strings.ToLower(freeText)
	switch {
	case strings.Contains(lower, "storm"), strings.Contains(lower, "thunder"):
		return weather.IconStorm
	case strings.Contains(lower, "snow"):
		return weather.IconSnow
	case strings.Contains(lower, "heavy") && strings.Contains(lower, "rain"):
		return weather.IconHeavyRain
	case strings.Contains(lower, "rain"), strings.Contains(lower, "drizzle"):
		return weather.IconRain
	case strings.Contains(lower, "fog"), strings.Contains(lower, "mist"), strings.Contains(lower, "haze"):
		return weather.IconFog
	case strings.Contains(lower, "partly"), strings.Contains(lower, "scattered"), strings.Contains(lower, "few"), strings.Contains(lower, "broken"):
		return weather.IconPartlyCloudy
	case strings.Contains(lower, "cloud"), strings.Contains(lower, "overcast"):
		return weather.IconCloudy
	case strings.Contains(lower, "clear"):
		return weather.IconClear
	default:
		return weather.IconPartlyCloudy
	}
}

// --- Open-Meteo implementation (Demo Mode) ---

// openMeteoResponse represents the relevant fields from the Open-Meteo current forecast API.
type openMeteoResponse struct {
	Current struct {
		Time               string  `json:"time"`
		Temperature2m      float64 `json:"temperature_2m"`
		RelativeHumidity2m int     `json:"relative_humidity_2m"`
		ApparentTemp       float64 `json:"apparent_temperature"`
		WeatherCode        int     `json:"weather_code"`
		SurfacePressure    float64 `json:"surface_pressure"`
		WindSpeed10m       float64 `json:"wind_speed_10m"`
		WindDirection10m   int     `json:"wind_direction_10m"`
		WindGusts10m       float64 `json:"wind_gusts_10m"`
		DewPoint2m         float64 `json:"dew_point_2m"`
		UVIndex            float64 `json:"uv_index"`
	} `json:"current"`
}

func (r *RemoteAPIAdapter) fetchOpenMeteo(ctx context.Context, city config.CityConfig) (*weather.WeatherData, error) {
	if !config.IsDefaultCity(city) && city.Latitude == 0 && city.Longitude == 0 {
		return nil, fmt.Errorf("open-meteo requires coordinates for %s,%s", city.Name, city.Region)
	}

	lat, lon := city.Latitude, city.Longitude
	if lat == 0 && lon == 0 {
		for _, dc := range config.DefaultCities() {
			if dc.Name == city.Name && dc.Region == city.Region {
				lat, lon = dc.Latitude, dc.Longitude
				break
			}
		}
	}

	u, err := url.Parse(r.BaseURL + "/v1/forecast")
	if err != nil {
		return nil, fmt.Errorf("parse URL: %w", err)
	}

	q := u.Query()
	q.Set("latitude", fmt.Sprintf("%f", lat))
	q.Set("longitude", fmt.Sprintf("%f", lon))
	q.Set("current", "temperature_2m,relative_humidity_2m,apparent_temperature,weather_code,surface_pressure,wind_speed_10m,wind_direction_10m,wind_gusts_10m,dew_point_2m,uv_index")
	q.Set("wind_speed_unit", "kmh")
	u.RawQuery = q.Encode()

	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u.String(), nil)
	if err != nil {
		return nil, fmt.Errorf("create request: %w", err)
	}

	log.Printf("fetching weather from Open-Meteo (demo mode) for %s,%s (%f, %f)...", city.Name, city.Region, lat, lon)
	resp, err := r.client.Do(req)
	if err != nil {
		log.Printf("Open-Meteo network error for %s: %v", city.Name, err)
		return nil, fmt.Errorf("execute request: %w", err)
	}
	defer resp.Body.Close()

	body, err := io.ReadAll(resp.Body)
	if err != nil {
		return nil, fmt.Errorf("read response: %w", err)
	}

	if resp.StatusCode != http.StatusOK {
		log.Printf("Open-Meteo API error for %s: status %d, body: %s", city.Name, resp.StatusCode, string(body))
		return nil, fmt.Errorf("Open-Meteo API error (status %d): %s", resp.StatusCode, string(body))
	}

	var om openMeteoResponse
	if err := json.Unmarshal(body, &om); err != nil {
		return nil, fmt.Errorf("parse Open-Meteo response: %w", err)
	}

	loc, err := time.LoadLocation(city.Timezone)
	if err != nil || city.Timezone == "" {
		loc = time.UTC
	}
	now := time.Now().UTC()
	localTime := now.In(loc)

	temp := int(math.Round(om.Current.Temperature2m))
	iconCode, description := mapWMOCodeToWeather(om.Current.WeatherCode)
	log.Printf("successfully fetched weather for %s from Open-Meteo: %d°C, %s", city.Name, temp, description)

	return &weather.WeatherData{
		CityName:      city.Name,
		Region:        city.Region,
		Temperature:   temp,
		Description:   description,
		IconCode:      iconCode,
		LocalTime:     localTime,
		FetchedAt:     now,
		Humidity:      om.Current.RelativeHumidity2m,
		WindSpeed:     om.Current.WindSpeed10m,
		WindDirection: om.Current.WindDirection10m,
		WindGust:      om.Current.WindGusts10m,
		DewPoint:      om.Current.DewPoint2m,
		Pressure:      om.Current.SurfacePressure,
		UVIndex:       om.Current.UVIndex,
		FeelsLike:     floatPtr(om.Current.ApparentTemp),
	}, nil
}

func (r *RemoteAPIAdapter) testOpenMeteo(ctx context.Context) error {
	u, err := url.Parse(r.BaseURL + "/v1/forecast?latitude=51.5074&longitude=-0.1278&current=temperature_2m")
	if err != nil {
		return fmt.Errorf("parse URL: %w", err)
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u.String(), nil)
	if err != nil {
		return fmt.Errorf("create request: %w", err)
	}
	resp, err := r.client.Do(req)
	if err != nil {
		return fmt.Errorf("connection test failed: %w", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		body, _ := io.ReadAll(resp.Body)
		return fmt.Errorf("API test failed (status %d): %s", resp.StatusCode, string(body))
	}
	return nil
}

// mapWMOCodeToWeather maps WMO Weather interpretation codes (WW) from Open-Meteo
// to internal icon codes and standard descriptions that match i18n weather.condition.* keys.
func mapWMOCodeToWeather(code int) (icon, description string) {
	return weather.MapWMOCodeToWeather(code)
}

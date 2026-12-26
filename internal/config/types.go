package config

import "strings"

// TemperatureUnit represents the display unit for temperature values.
type TemperatureUnit string

const (
	TemperatureUnitCelsius    TemperatureUnit = "celsius"
	TemperatureUnitFahrenheit TemperatureUnit = "fahrenheit"
	TemperatureUnitKelvin     TemperatureUnit = "kelvin"
)

// NormalizeTemperatureUnit returns the unit unchanged if it is a known value,
// otherwise returns TemperatureUnitCelsius as the safe default.
func NormalizeTemperatureUnit(u TemperatureUnit) TemperatureUnit {
	switch u {
	case TemperatureUnitCelsius, TemperatureUnitFahrenheit, TemperatureUnitKelvin:
		return u
	default:
		return TemperatureUnitCelsius
	}
}

// WindSpeedUnit represents the display unit for wind speed values.
type WindSpeedUnit string

const (
	WindSpeedUnitKmh   WindSpeedUnit = "kmh"
	WindSpeedUnitMph   WindSpeedUnit = "mph"
	WindSpeedUnitKnots WindSpeedUnit = "knots"
)

// NormalizeWindSpeedUnit returns the unit unchanged if it is a known value,
// otherwise returns WindSpeedUnitKmh as the safe default.
func NormalizeWindSpeedUnit(u WindSpeedUnit) WindSpeedUnit {
	switch u {
	case WindSpeedUnitKmh, WindSpeedUnitMph, WindSpeedUnitKnots:
		return u
	default:
		return WindSpeedUnitKmh
	}
}

// IconTheme represents the icon set/style to display for weather conditions.
type IconTheme string

const (
	IconThemeNew      IconTheme = "new"      // Modern day/night icons from assets/icons/day and assets/icons/night
	IconThemeOriginal IconTheme = "original" // Original icons from assets/icons/original
)

// NormalizeIconTheme returns the theme unchanged if it is a known value,
// otherwise returns IconThemeNew as the safe default.
func NormalizeIconTheme(t IconTheme) IconTheme {
	switch t {
	case IconThemeNew, IconThemeOriginal:
		return t
	default:
		return IconThemeNew
	}
}

// ViewMode represents the layout style for displaying city weather panels.
type ViewMode string

const (
	// ViewModeEnhanced displays cities stacked vertically with a horizontal
	// metrics grid beside the weather icon (modern layout).
	ViewModeEnhanced ViewMode = "enhanced"
	// ViewModeSimple displays cities side-by-side with a vertical list of
	// weather data (classic layout).
	ViewModeSimple ViewMode = "simple"
	// ViewModeHealth displays cities stacked vertically with a human body
	// pollution-impact illustration, pollutant breakdown, and health profiles.
	ViewModeHealth ViewMode = "health"
)

// NormalizeViewMode returns the mode unchanged if it is a known value,
// otherwise returns ViewModeEnhanced as the safe default.
func NormalizeViewMode(m ViewMode) ViewMode {
	switch m {
	case ViewModeEnhanced, ViewModeSimple, ViewModeHealth:
		return m
	default:
		return ViewModeEnhanced
	}
}

// TimeFormat represents the clock format for displaying times.
type TimeFormat string

const (
	TimeFormat24h TimeFormat = "24h"
	TimeFormat12h TimeFormat = "12h"
)

// NormalizeTimeFormat returns the format unchanged if it is a known value,
// otherwise returns TimeFormat24h as the safe default.
func NormalizeTimeFormat(f TimeFormat) TimeFormat {
	switch f {
	case TimeFormat24h, TimeFormat12h:
		return f
	default:
		return TimeFormat24h
	}
}

// DateFormat represents the date ordering format for displaying dates.
type DateFormat string

const (
	DateFormatLocale    DateFormat = ""           // Use the active language's default date format
	DateFormatDMY       DateFormat = "dd/mm/yyyy" // 31/12/2026
	DateFormatMDY       DateFormat = "mm/dd/yyyy" // 12/31/2026
	DateFormatYMD       DateFormat = "yyyy/mm/dd" // 2026/12/31
	DateFormatYMDHyphen DateFormat = "yyyy-mm-dd" // 2026-12-31
	DateFormatDMYDot    DateFormat = "dd.mm.yyyy" // 31.12.2026
)

// NormalizeDateFormat returns the format unchanged if it is a known value,
// otherwise returns DateFormatLocale as the safe default.
func NormalizeDateFormat(f DateFormat) DateFormat {
	switch f {
	case DateFormatLocale, DateFormatDMY, DateFormatMDY, DateFormatYMD, DateFormatYMDHyphen, DateFormatDMYDot:
		return f
	default:
		return DateFormatLocale
	}
}

// DataSourceType represents the type of weather data source.
type DataSourceType string

const (
	DataSourceRemoteAPI     DataSourceType = "remote_api"
	DataSourceLocalDatabase DataSourceType = "local_database"
)

// Config holds the complete application configuration.
type Config struct {
	DataSource      DataSourceType   `json:"dataSource"`
	Cities          []CityConfig     `json:"cities"`
	RefreshInterval int              `json:"refreshInterval"` // minutes, 1–60, default 10
	CornerPosition  string           `json:"cornerPosition"`  // "top-left"|"top-right"|"bottom-left"|"bottom-right"
	MonitorIndex    int              `json:"monitorIndex"`    // 0-based monitor index; 0 = primary
	CustomX         *int             `json:"customX,omitempty"`
	CustomY         *int             `json:"customY,omitempty"`
	Opacity         int              `json:"opacity"`                // 25, 50, 75, or 100 (percent)
	NoBackground    bool             `json:"noBackground,omitempty"` // remove panel background (GTK Linux)
	NoBorder        bool             `json:"noBorder,omitempty"`     // remove window decorations (GTK Linux)
	Locale          string           `json:"locale"`
	TemperatureUnit TemperatureUnit  `json:"temperatureUnit,omitempty"`
	WindSpeedUnit   WindSpeedUnit    `json:"windSpeedUnit,omitempty"`
	TimeFormat      TimeFormat       `json:"timeFormat,omitempty"`
	DateFormat      DateFormat       `json:"dateFormat,omitempty"`
	IconTheme       IconTheme        `json:"iconTheme,omitempty"`
	ViewMode        ViewMode         `json:"viewMode,omitempty"` // "enhanced" or "simple" layout
	DisplayFields   *DisplayFields   `json:"displayFields,omitempty"`
	PollutionFields *PollutionFields `json:"pollutionFields,omitempty"`
	APIConfig       *APIConfig       `json:"apiConfig,omitempty"`
	DatabaseConfig  *DatabaseConfig  `json:"databaseConfig,omitempty"`

	// FontSizeCityTime controls the font size (px) for the city name and time row.
	// Defaults to 14px (city) / 16px (time) when 0.
	FontSizeCityTime int `json:"fontSizeCityTime,omitempty"`
	// FontSizeTempIcon controls the font size (px) for the temperature value.
	// Defaults to 32px when 0.
	FontSizeTempIcon int `json:"fontSizeTempIcon,omitempty"`
	// FontSizeConditions controls the font size (px) for weather conditions
	// (description, humidity, wind, and all rows below temperature).
	// Defaults to 10px when 0.
	FontSizeConditions int `json:"fontSizeConditions,omitempty"`

	// WidgetScale controls the display scaling (percent) for the desktop weather widget.
	// 0 means "auto" (match monitor DPI / resolution).
	// Positive values (e.g. 100, 125, 150, 175, 200, 250) set an explicit scale percentage.
	WidgetScale int `json:"widgetScale,omitempty"`

	// TelemetryOptOut disables anonymous startup usage pings when true.
	TelemetryOptOut bool `json:"telemetryOptOut,omitempty"`
	// TelemetryPingsSent tracks how many anonymous startup usage pings have been
	// successfully delivered by this installation (capped at 5).
	TelemetryPingsSent int `json:"telemetryPingsSent,omitempty"`
}

// DisplayFields controls which elements are visible on each city panel.
// All fields default to true (show everything).
type DisplayFields struct {
	ShowCity     bool `json:"showCity"`
	ShowIcon     bool `json:"showIcon"`
	ShowTemp     bool `json:"showTemp"`
	ShowDesc     bool `json:"showDesc"`
	ShowHumidity bool `json:"showHumidity"`
	ShowWind     bool `json:"showWind"` // wind speed + wind direction together
	ShowTime     bool `json:"showTime"`
	ShowDate     bool `json:"showDate"`
	ShowWindGust bool `json:"showWindGust"`
	ShowDewPoint bool `json:"showDewPoint"`
	ShowPressure bool `json:"showPressure"`
	ShowUVIndex  bool `json:"showUVIndex"`

	// Extended live weather metrics for the 6-tile grid
	ShowSunrise    bool `json:"showSunrise,omitempty"`
	ShowSunset     bool `json:"showSunset,omitempty"`
	ShowClouds     bool `json:"showClouds,omitempty"`
	ShowVisibility bool `json:"showVisibility,omitempty"`
	ShowPrecipRate bool `json:"showPrecipRate,omitempty"`

	// Grid content mode: "live" (default), "today", "tomorrow"
	GridMode string `json:"gridMode,omitempty"`

	// Today's forecast tile toggles
	TodayShowTempMax      bool `json:"todayShowTempMax,omitempty"`
	TodayShowTempMin      bool `json:"todayShowTempMin,omitempty"`
	TodayShowPrecipProb   bool `json:"todayShowPrecipProb,omitempty"`
	TodayShowPrecipAmount bool `json:"todayShowPrecipAmount,omitempty"`
	TodayShowUVMax        bool `json:"todayShowUVMax,omitempty"`
	TodayShowGustMax      bool `json:"todayShowGustMax,omitempty"`

	// Tomorrow's forecast tile toggles
	TomorrowShowTempMax      bool `json:"tomorrowShowTempMax,omitempty"`
	TomorrowShowTempMin      bool `json:"tomorrowShowTempMin,omitempty"`
	TomorrowShowPrecipProb   bool `json:"tomorrowShowPrecipProb,omitempty"`
	TomorrowShowPrecipAmount bool `json:"tomorrowShowPrecipAmount,omitempty"`
	TomorrowShowUVMax        bool `json:"tomorrowShowUVMax,omitempty"`
	TomorrowShowGustMax      bool `json:"tomorrowShowGustMax,omitempty"`
}

// NormalizeGridMode returns mode if it is "live", "today" or "tomorrow",
// otherwise "live".
func NormalizeGridMode(mode string) string {
	switch mode {
	case "live", "today", "tomorrow":
		return mode
	default:
		return "live"
	}
}

// DefaultDisplayFields returns a DisplayFields with all elements visible.
func DefaultDisplayFields() *DisplayFields {
	return &DisplayFields{
		ShowCity:                 true,
		ShowIcon:                 true,
		ShowTemp:                 true,
		ShowDesc:                 true,
		ShowHumidity:             true,
		ShowWind:                 true,
		ShowTime:                 true,
		ShowDate:                 true,
		ShowWindGust:             true,
		ShowDewPoint:             true,
		ShowPressure:             true,
		ShowUVIndex:              true,
		ShowSunrise:              false,
		ShowSunset:               false,
		ShowClouds:               false,
		ShowVisibility:           false,
		ShowPrecipRate:           false,
		GridMode:                 "live",
		TodayShowTempMax:         true,
		TodayShowTempMin:         true,
		TodayShowPrecipProb:      true,
		TodayShowPrecipAmount:    true,
		TodayShowUVMax:           true,
		TodayShowGustMax:         true,
		TomorrowShowTempMax:      true,
		TomorrowShowTempMin:      true,
		TomorrowShowPrecipProb:   true,
		TomorrowShowPrecipAmount: true,
		TomorrowShowUVMax:        true,
		TomorrowShowGustMax:      true,
	}
}

// GetDisplayFields returns the config's DisplayFields, or defaults if nil.
func (c *Config) GetDisplayFields() *DisplayFields {
	if c.DisplayFields != nil {
		return c.DisplayFields
	}
	return DefaultDisplayFields()
}

// TickerProfile controls how cautious the environmental ticker should be when
// turning pollution levels into practical guidance. It is a local preference,
// not health information, and is only used by the Pro pollution ticker.
type TickerProfile string

const (
	TickerProfileEveryday    TickerProfile = "everyday"
	TickerProfileActive      TickerProfile = "active"
	TickerProfileFamily      TickerProfile = "family"
	TickerProfileSensitive   TickerProfile = "sensitive"
	TickerProfileVentilation TickerProfile = "ventilation"
)

// NormalizeTickerProfile returns a safe default for missing or invalid values.
// The empty value intentionally maps to Everyday Outdoors so existing saved
// configurations gain the enhanced ticker without a migration step.
func NormalizeTickerProfile(p TickerProfile) TickerProfile {
	switch p {
	case TickerProfileEveryday, TickerProfileActive, TickerProfileFamily, TickerProfileSensitive, TickerProfileVentilation:
		return p
	default:
		return TickerProfileEveryday
	}
}

// PollutionFields controls which air quality and pollution metrics are visible.
type PollutionFields struct {
	ShowCO        bool          `json:"showCO"`
	ShowNO        bool          `json:"showNO"`
	ShowNO2       bool          `json:"showNO2"`
	ShowO3        bool          `json:"showO3"`
	ShowSO2       bool          `json:"showSO2"`
	ShowNH3       bool          `json:"showNH3"`
	ShowPM25      bool          `json:"showPM25"`
	ShowPM10      bool          `json:"showPM10"`
	ShowAQI       bool          `json:"showAQI,omitempty"`
	ShowTicker    bool          `json:"showTicker,omitempty"`
	TickerProfile TickerProfile `json:"tickerProfile,omitempty"`
	TickerAQI     bool          `json:"tickerAQI,omitempty"`
	TickerCO      bool          `json:"tickerCO,omitempty"`
	TickerNO      bool          `json:"tickerNO,omitempty"`
	TickerNO2     bool          `json:"tickerNO2,omitempty"`
	TickerO3      bool          `json:"tickerO3,omitempty"`
	TickerSO2     bool          `json:"tickerSO2,omitempty"`
	TickerNH3     bool          `json:"tickerNH3,omitempty"`
	TickerPM25    bool          `json:"tickerPM25,omitempty"`
	TickerPM10    bool          `json:"tickerPM10,omitempty"`

	// Ticker news feed & weather alert toggles
	TickerAlert        bool `json:"tickerAlert,omitempty"`
	TickerNewsToday    bool `json:"tickerNewsToday,omitempty"`
	TickerNewsPrecip   bool `json:"tickerNewsPrecip,omitempty"`
	TickerNewsTomorrow bool `json:"tickerNewsTomorrow,omitempty"`
	TickerWeatherTips  bool `json:"tickerWeatherTips,omitempty"`

	// Health Profile toggles for the ticker (can select any or none)
	ProfileEveryday    bool `json:"profileEveryday,omitempty"`
	ProfileActive      bool `json:"profileActive,omitempty"`
	ProfileFamily      bool `json:"profileFamily,omitempty"`
	ProfileSensitive   bool `json:"profileSensitive,omitempty"`
	ProfileVentilation bool `json:"profileVentilation,omitempty"`
}

// SelectedProfiles returns all active health profiles chosen for the ticker.
// If none are selected (tickerProfile == "none"), it returns nil.
// For legacy configs without explicit profile flags, it falls back to TickerProfile.
func (f *PollutionFields) SelectedProfiles() []TickerProfile {
	if f == nil {
		return []TickerProfile{TickerProfileEveryday}
	}
	if f.TickerProfile == "none" {
		return nil
	}
	var res []TickerProfile
	if f.ProfileEveryday {
		res = append(res, TickerProfileEveryday)
	}
	if f.ProfileActive {
		res = append(res, TickerProfileActive)
	}
	if f.ProfileFamily {
		res = append(res, TickerProfileFamily)
	}
	if f.ProfileSensitive {
		res = append(res, TickerProfileSensitive)
	}
	if f.ProfileVentilation {
		res = append(res, TickerProfileVentilation)
	}
	if len(res) == 0 {
		res = append(res, NormalizeTickerProfile(f.TickerProfile))
	}
	return res
}

// DefaultPollutionFields returns a PollutionFields with all metrics initially off.
func DefaultPollutionFields() *PollutionFields {
	return &PollutionFields{
		ShowCO:             false,
		ShowNO:             false,
		ShowNO2:            false,
		ShowO3:             false,
		ShowSO2:            false,
		ShowNH3:            false,
		ShowPM25:           false,
		ShowPM10:           false,
		ShowAQI:            false,
		ShowTicker:         false,
		TickerProfile:      TickerProfileEveryday,
		ProfileEveryday:    true,
		ProfileActive:      false,
		ProfileFamily:      false,
		ProfileSensitive:   false,
		ProfileVentilation: false,
		TickerAlert:        true,
		TickerNewsToday:    true,
		TickerNewsPrecip:   true,
		TickerNewsTomorrow: true,
		TickerWeatherTips:  true,
	}
}

// GetPollutionFields returns the config's PollutionFields, or defaults if nil.
func (c *Config) GetPollutionFields() *PollutionFields {
	if c.PollutionFields != nil {
		fields := *c.PollutionFields
		// "none" (no profile selected) and "custom" (explicit profile flags) are
		// meaningful multi-select states; only legacy single values are normalised.
		if fields.TickerProfile != "none" && fields.TickerProfile != "custom" {
			fields.TickerProfile = NormalizeTickerProfile(fields.TickerProfile)
		}
		return &fields
	}
	return DefaultPollutionFields()
}

// CityConfig holds the configuration for a single city.
type CityConfig struct {
	Name      string  `json:"name"`
	Region    string  `json:"region"`
	Latitude  float64 `json:"latitude,omitempty"`
	Longitude float64 `json:"longitude,omitempty"`
	Timezone  string  `json:"timezone"`
}

// APIConfig holds the configuration for a remote weather API.
type APIConfig struct {
	Provider string `json:"provider"` // "openweathermap" | "easyweatherwidget"
	APIKey   string `json:"apiKey"`
}

// DatabaseConfig holds the configuration for a local PostgreSQL database.
type DatabaseConfig struct {
	Host     string `json:"host"`
	Port     int    `json:"port"`
	DBName   string `json:"dbName"`
	Username string `json:"username"`
	Password string `json:"password"`
	Query    string `json:"query"`
}

const (
	// MaxCitiesFree is the maximum number of cities allowed in Free mode (OpenWeatherMap / default).
	MaxCitiesFree = 3
	// MaxCitiesPro is the maximum number of cities allowed in Pro mode (EasyWeatherWidget gateway).
	MaxCitiesPro = 5
)

// APIKeyValue returns the configured API key with surrounding whitespace
// removed, or "" when no API config is present. A whitespace-only key is
// treated the same as a missing key.
func (c *Config) APIKeyValue() string {
	if c == nil || c.APIConfig == nil {
		return ""
	}
	return strings.TrimSpace(c.APIConfig.APIKey)
}

// IsPro returns true if the config uses EasyWeatherWidget Pro with a valid API key.
func (c *Config) IsPro() bool {
	return c.APIConfig != nil && c.APIConfig.Provider == "easyweatherwidget" && c.APIKeyValue() != ""
}

// AllowsHealthView reports whether the Health & Air Quality view mode is
// permitted for this configuration: enabled in Pro mode and Demo mode,
// disabled in Free mode (e.g. OpenWeatherMap API key or local database).
func (c *Config) AllowsHealthView() bool {
	if c == nil {
		return true
	}
	return c.IsPro() || !c.HasLicense()
}

// MaxCities returns the maximum number of cities allowed based on the active tier.
func (c *Config) MaxCities() int {
	if c.IsPro() {
		return MaxCitiesPro
	}
	return MaxCitiesFree
}

// HasLicense returns true if the config has a valid API key or database config.
// When false, only the default cities will work.
func (c *Config) HasLicense() bool {
	hasAPIKey := c.APIKeyValue() != ""
	hasDBConfig := c.DatabaseConfig != nil && strings.TrimSpace(c.DatabaseConfig.Host) != ""
	return hasAPIKey || hasDBConfig
}

// ApplyDemoMode puts an unlicensed config (no API key and no database) into
// demo mode: the city list is reset to the built-in DefaultCities, which can
// be fetched without any API key. It returns true when the config is in demo
// mode. Configs with a license are left untouched.
func (c *Config) ApplyDemoMode() bool {
	if c == nil || c.HasLicense() {
		return false
	}
	c.Cities = DefaultCities()
	if c.APIConfig != nil {
		// Drop whitespace-only keys so every consumer sees an empty key.
		c.APIConfig.APIKey = ""
	}
	return true
}

// ValidationError represents a single validation failure for a config field.
type ValidationError struct {
	Field   string `json:"field"`
	Message string `json:"message"`
}

// Error implements the error interface for ValidationError.
func (v ValidationError) Error() string {
	return v.Field + ": " + v.Message
}

// DefaultCities returns the built-in demo cities (London & New York) that work
// without a paid license key.
func DefaultCities() []CityConfig {
	return []CityConfig{
		{
			Name:      "London",
			Region:    "GB",
			Latitude:  51.5074,
			Longitude: -0.1278,
			Timezone:  "Europe/London",
		},
		{
			Name:      "New York",
			Region:    "US",
			Latitude:  40.7128,
			Longitude: -74.0060,
			Timezone:  "America/New_York",
		},
	}
}

// IsDefaultCity checks whether a city matches one of the built-in default cities.
func IsDefaultCity(city CityConfig) bool {
	for _, dc := range DefaultCities() {
		if dc.Name == city.Name && dc.Region == city.Region {
			return true
		}
	}
	return false
}

// DefaultConfig returns a Config with sensible defaults:
// two default demo cities (London, New York), 120-minute refresh,
// top-left corner, remote_api data source, Health & Air Quality view mode,
// and EasyWeatherWidget as the default provider.
func DefaultConfig() *Config {
	return &Config{
		DataSource:         DataSourceRemoteAPI,
		Cities:             DefaultCities(),
		RefreshInterval:    120,
		CornerPosition:     "top-left",
		Opacity:            100,
		Locale:             "en-GB",
		TemperatureUnit:    TemperatureUnitCelsius,
		WindSpeedUnit:      WindSpeedUnitKmh,
		IconTheme:          IconThemeNew,
		ViewMode:           ViewModeHealth,
		FontSizeCityTime:   14,
		FontSizeTempIcon:   32,
		FontSizeConditions: 11,
		PollutionFields: &PollutionFields{
			ShowAQI:            true,
			ShowCO:             true,
			ShowNO:             true,
			ShowNO2:            true,
			ShowO3:             true,
			ShowSO2:            false,
			ShowNH3:            false,
			ShowPM25:           true,
			ShowPM10:           true,
			ShowTicker:         true,
			TickerProfile:      "custom",
			TickerPM25:         true,
			TickerAlert:        true,
			TickerNewsToday:    true,
			TickerNewsPrecip:   true,
			TickerNewsTomorrow: true,
			TickerWeatherTips:  true,
			ProfileEveryday:    true,
			ProfileSensitive:   true,
		},
		APIConfig: &APIConfig{
			Provider: "easyweatherwidget",
		},
	}
}

// GetFontSizeCityTime returns the city/time font size, falling back to the
// default 14px when the stored value is zero (e.g. older config files).
func (c *Config) GetFontSizeCityTime() int {
	if c.FontSizeCityTime <= 0 {
		return 14
	}
	return c.FontSizeCityTime
}

// GetFontSizeTempIcon returns the temperature font size, defaulting to 32px.
func (c *Config) GetFontSizeTempIcon() int {
	if c.FontSizeTempIcon <= 0 {
		return 32
	}
	return c.FontSizeTempIcon
}

// GetFontSizeConditions returns the conditions font size, defaulting to 10px.
func (c *Config) GetFontSizeConditions() int {
	if c.FontSizeConditions <= 0 {
		return 10
	}
	return c.FontSizeConditions
}

// GetWidgetScale returns the configured widget scale percentage (0 = auto).
func (c *Config) GetWidgetScale() int {
	if c.WidgetScale < 0 {
		return 0
	}
	return c.WidgetScale
}
